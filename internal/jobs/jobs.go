// SPDX-License-Identifier: AGPL-3.0-or-later

// Package jobs is a durable job queue on the "jobs" collection. It replaces
// LibreDesk's Redis Streams queue and in-memory worker queues: work survives
// restarts and is never dropped because a queue is full.
//
// A worker claims one job at a time with an atomic UPDATE … RETURNING. A
// handler's result decides what happens next: nil marks the job done,
// Drop(err) marks it dropped for good (malformed input), any other error
// retries with backoff until max_attempts, then marks it dead. A job whose
// worker died is reclaimed once its lock expires. Jobs that share a lane run
// one at a time, in order.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

const (
	collection         = "jobs"
	defaultMaxAttempts = 10
	defaultLock        = 10 * time.Minute
)

// Job is a claimed job.
type Job struct {
	ID          string
	Kind        string
	Payload     json.RawMessage
	Attempts    int
	MaxAttempts int
}

// Handler runs one job.
type Handler func(ctx context.Context, job *Job) error

type dropError struct{ err error }

func (d dropError) Error() string { return d.err.Error() }
func (d dropError) Unwrap() error { return d.err }

// Drop wraps err so the job is dropped permanently instead of retried.
func Drop(err error) error {
	if err == nil {
		err = errors.New("dropped")
	}
	return dropError{err}
}

// IsDrop reports whether err asks for the job to be dropped.
func IsDrop(err error) bool {
	var d dropError
	return errors.As(err, &d)
}

// Options for Enqueue.
type Options struct {
	// DedupeKey makes Enqueue a no-op while a pending job with the same key exists.
	DedupeKey string
	// Lane serializes jobs: one job per lane runs at a time.
	Lane        string
	Delay       time.Duration
	MaxAttempts int
}

// Queue dispatches jobs to handlers by kind.
type Queue struct {
	app      core.App
	log      *slog.Logger
	workers  int
	poll     time.Duration
	lock     time.Duration
	backoff  func(attempt int) time.Duration
	handlers map[string]Handler

	wake   chan struct{}
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New returns a queue with n workers.
func New(app core.App, workers int) *Queue {
	if workers < 1 {
		workers = 1
	}
	return &Queue{
		app:      app,
		log:      app.Logger().With("component", "jobs"),
		workers:  workers,
		poll:     time.Second,
		lock:     defaultLock,
		backoff:  Backoff,
		handlers: map[string]Handler{},
		wake:     make(chan struct{}, 1),
	}
}

// SetPoll sets how often idle workers look for due jobs.
func (q *Queue) SetPoll(d time.Duration) { q.poll = d }

// SetBackoff replaces the retry delay function (tests use zero delay).
func (q *Queue) SetBackoff(f func(attempt int) time.Duration) { q.backoff = f }

// Backoff is the default retry delay: 2s, 4s, 8s … capped at 10 minutes.
func Backoff(attempt int) time.Duration {
	if attempt > 9 {
		attempt = 9
	}
	d := time.Duration(1<<attempt) * time.Second
	return min(d, 10*time.Minute)
}

// Register sets the handler for kind. Call before Start.
func (q *Queue) Register(kind string, h Handler) { q.handlers[kind] = h }

// Enqueue adds a job. app may be a transaction, so the job commits with the
// caller's writes. With a DedupeKey and an existing pending job, it returns
// that job's id.
func (q *Queue) Enqueue(app core.App, kind string, payload any, opts Options) (string, error) {
	id, err := Enqueue(app, kind, payload, opts)
	if err == nil {
		q.Notify()
	}
	return id, err
}

// Enqueue adds a job without waking a queue; see Queue.Enqueue.
func Enqueue(app core.App, kind string, payload any, opts Options) (string, error) {
	col, err := app.FindCachedCollectionByNameOrId(collection)
	if err != nil {
		return "", err
	}
	var raw json.RawMessage
	switch p := payload.(type) {
	case json.RawMessage:
		raw = p
	case []byte:
		raw = p
	default:
		if raw, err = json.Marshal(payload); err != nil {
			return "", fmt.Errorf("encoding job payload: %w", err)
		}
	}
	if opts.DedupeKey != "" {
		var existing struct{ ID string }
		err := app.DB().NewQuery("SELECT id FROM jobs WHERE dedupe_key = {:k} AND status = 'pending' LIMIT 1").
			Bind(dbx.Params{"k": opts.DedupeKey}).One(&existing)
		if err == nil && existing.ID != "" {
			return existing.ID, nil
		}
	}
	maxAttempts := opts.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}
	r := core.NewRecord(col)
	r.Set("kind", kind)
	r.Set("payload", raw)
	r.Set("status", "pending")
	r.Set("max_attempts", maxAttempts)
	r.Set("run_after", time.Now().UTC().Add(opts.Delay))
	r.Set("dedupe_key", opts.DedupeKey)
	r.Set("lane", opts.Lane)
	if err := app.SaveNoValidate(r); err != nil {
		return "", fmt.Errorf("enqueueing %s job: %w", kind, err)
	}
	return r.Id, nil
}

// Notify wakes an idle worker.
func (q *Queue) Notify() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Start runs the workers until Stop.
func (q *Queue) Start(ctx context.Context) {
	ctx, q.cancel = context.WithCancel(ctx)
	for range q.workers {
		q.wg.Add(1)
		go func() {
			defer q.wg.Done()
			q.work(ctx)
		}()
	}
}

// Stop stops the workers and waits for running jobs to finish.
func (q *Queue) Stop() {
	if q.cancel != nil {
		q.cancel()
	}
	q.wg.Wait()
}

func (q *Queue) work(ctx context.Context) {
	t := time.NewTicker(q.poll)
	defer t.Stop()
	for {
		for ctx.Err() == nil {
			ran, err := q.RunOne(ctx)
			if err != nil {
				q.log.Error("claiming job", "error", err)
				break
			}
			if !ran {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-q.wake:
		case <-t.C:
		}
	}
}

// RunOne claims and runs one due job. It reports false when none was due.
func (q *Queue) RunOne(ctx context.Context) (bool, error) {
	job, err := q.claim()
	if err != nil || job == nil {
		return false, err
	}
	q.finish(job, q.run(ctx, job))
	return true, nil
}

// Drain runs due jobs until none is left; for tests and the simulator.
func (q *Queue) Drain(ctx context.Context) error {
	for {
		ran, err := q.RunOne(ctx)
		if err != nil || !ran {
			return err
		}
	}
}

func (q *Queue) claim() (*Job, error) {
	now := types.NowDateTime().String()
	lockUntil := now
	if dt, err := types.ParseDateTime(time.Now().UTC().Add(q.lock)); err == nil {
		lockUntil = dt.String()
	}
	var row struct {
		ID          string `db:"id"`
		Kind        string `db:"kind"`
		Payload     string `db:"payload"`
		Attempts    int    `db:"attempts"`
		MaxAttempts int    `db:"max_attempts"`
	}
	err := q.app.NonconcurrentDB().NewQuery(`
		UPDATE jobs SET status = 'running', attempts = attempts + 1, locked_until = {:lock}, updated = {:now}
		WHERE id = (
			SELECT j.id FROM jobs j
			WHERE ((j.status = 'pending' AND j.run_after <= {:now})
			    OR (j.status = 'running' AND j.locked_until < {:now}))
			  AND (j.lane = '' OR NOT EXISTS (
			      SELECT 1 FROM jobs o WHERE o.lane = j.lane AND o.id != j.id
			        AND o.status = 'running' AND o.locked_until >= {:now}))
			  AND (j.lane = '' OR NOT EXISTS (
			      SELECT 1 FROM jobs e WHERE e.lane = j.lane AND e.status = 'pending'
			        AND (e.created < j.created OR (e.created = j.created AND e.id < j.id))))
			ORDER BY j.run_after, j.created
			LIMIT 1
		)
		RETURNING id, kind, payload, attempts, max_attempts`).
		Bind(dbx.Params{"now": now, "lock": lockUntil}).One(&row)
	if err != nil {
		if isNoRows(err) {
			return nil, nil
		}
		return nil, err
	}
	return &Job{ID: row.ID, Kind: row.Kind, Payload: json.RawMessage(row.Payload), Attempts: row.Attempts, MaxAttempts: row.MaxAttempts}, nil
}

func (q *Queue) run(ctx context.Context, job *Job) (err error) {
	h, ok := q.handlers[job.Kind]
	if !ok {
		return Drop(fmt.Errorf("no handler for job kind %q", job.Kind))
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return h(ctx, job)
}

func (q *Queue) finish(job *Job, err error) {
	params := dbx.Params{"id": job.ID, "now": types.NowDateTime().String()}
	var sql string
	switch {
	case err == nil:
		sql = `UPDATE jobs SET status = 'done', last_error = '', updated = {:now} WHERE id = {:id}`
	case IsDrop(err):
		q.log.Warn("job dropped", "kind", job.Kind, "id", job.ID, "error", err)
		params["err"] = truncate(err.Error())
		sql = `UPDATE jobs SET status = 'dropped', last_error = {:err}, updated = {:now} WHERE id = {:id}`
	case job.Attempts >= job.MaxAttempts:
		q.log.Error("job dead after retries", "kind", job.Kind, "id", job.ID, "attempts", job.Attempts, "error", err)
		params["err"] = truncate(err.Error())
		sql = `UPDATE jobs SET status = 'dead', last_error = {:err}, updated = {:now} WHERE id = {:id}`
	default:
		q.log.Warn("job failed, will retry", "kind", job.Kind, "id", job.ID, "attempt", job.Attempts, "error", err)
		params["err"] = truncate(err.Error())
		next, _ := types.ParseDateTime(time.Now().UTC().Add(q.backoff(job.Attempts)))
		params["next"] = next.String()
		sql = `UPDATE jobs SET status = 'pending', last_error = {:err}, run_after = {:next}, updated = {:now} WHERE id = {:id}`
	}
	if _, uerr := q.app.NonconcurrentDB().NewQuery(sql).Bind(params).Execute(); uerr != nil {
		q.log.Error("updating job status", "id", job.ID, "error", uerr)
	}
}

// Cleanup deletes finished jobs older than age.
func Cleanup(app core.App, age time.Duration) error {
	cutoff, _ := types.ParseDateTime(time.Now().UTC().Add(-age))
	_, err := app.NonconcurrentDB().NewQuery(
		`DELETE FROM jobs WHERE status IN ('done', 'dropped') AND updated < {:cutoff}`).
		Bind(dbx.Params{"cutoff": cutoff.String()}).Execute()
	return err
}

func truncate(s string) string {
	if len(s) > 4000 {
		return s[:4000]
	}
	return s
}

func isNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
