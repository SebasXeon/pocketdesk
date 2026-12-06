// SPDX-License-Identifier: AGPL-3.0-or-later

package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/testutil"
)

func status(t *testing.T, app core.App, id string) string {
	t.Helper()
	r, err := app.FindRecordById("jobs", id)
	if err != nil {
		t.Fatal(err)
	}
	return r.GetString("status")
}

func newQueue(app core.App) *jobs.Queue {
	q := jobs.New(app, 1)
	q.SetBackoff(func(int) time.Duration { return 0 })
	return q
}

func TestDoneDropDead(t *testing.T) {
	app := testutil.NewApp(t)
	q := newQueue(app)
	q.Register("ok", func(ctx context.Context, j *jobs.Job) error { return nil })
	q.Register("bad", func(ctx context.Context, j *jobs.Job) error { return jobs.Drop(errors.New("malformed")) })
	q.Register("flaky", func(ctx context.Context, j *jobs.Job) error { return errors.New("db down") })
	q.Register("panics", func(ctx context.Context, j *jobs.Job) error { panic("boom") })

	ok, _ := q.Enqueue(app, "ok", map[string]int{"n": 1}, jobs.Options{})
	bad, _ := q.Enqueue(app, "bad", nil, jobs.Options{})
	flaky, _ := q.Enqueue(app, "flaky", nil, jobs.Options{MaxAttempts: 3})
	panics, _ := q.Enqueue(app, "panics", nil, jobs.Options{MaxAttempts: 1})
	unknown, _ := q.Enqueue(app, "nobody", nil, jobs.Options{})

	if err := q.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{ok: "done", bad: "dropped", flaky: "dead", panics: "dead", unknown: "dropped"} {
		if got := status(t, app, id); got != want {
			t.Errorf("job %s: status %s, want %s", id, got, want)
		}
	}
	r, _ := app.FindRecordById("jobs", flaky)
	if r.GetInt("attempts") != 3 || r.GetString("last_error") != "db down" {
		t.Errorf("flaky: attempts %d, error %q", r.GetInt("attempts"), r.GetString("last_error"))
	}
}

func TestPayloadAndDelay(t *testing.T) {
	app := testutil.NewApp(t)
	q := newQueue(app)
	var got map[string]string
	q.Register("k", func(ctx context.Context, j *jobs.Job) error { return json.Unmarshal(j.Payload, &got) })
	later, _ := q.Enqueue(app, "k", map[string]string{"a": "later"}, jobs.Options{Delay: time.Hour})
	q.Enqueue(app, "k", json.RawMessage(`{"a":"now"}`), jobs.Options{})
	if err := q.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got["a"] != "now" {
		t.Fatalf("payload %v", got)
	}
	if status(t, app, later) != "pending" {
		t.Fatal("delayed job must wait")
	}
}

func TestDedupe(t *testing.T) {
	app := testutil.NewApp(t)
	q := newQueue(app)
	a, _ := q.Enqueue(app, "k", nil, jobs.Options{DedupeKey: "ai:c1"})
	b, _ := q.Enqueue(app, "k", nil, jobs.Options{DedupeKey: "ai:c1"})
	if a != b {
		t.Fatal("a pending job with the same key must be reused")
	}
	q.Register("k", func(ctx context.Context, j *jobs.Job) error { return nil })
	q.Drain(context.Background())
	c, _ := q.Enqueue(app, "k", nil, jobs.Options{DedupeKey: "ai:c1"})
	if c == a {
		t.Fatal("a finished job must not absorb new ones")
	}
}

func TestLaneOrder(t *testing.T) {
	app := testutil.NewApp(t)
	q := jobs.New(app, 4)
	q.SetPoll(10 * time.Millisecond)
	var mu sync.Mutex
	var order []int
	var running atomic.Int32
	q.Register("send", func(ctx context.Context, j *jobs.Job) error {
		if running.Add(1) > 1 {
			t.Error("two jobs of one lane ran at once")
		}
		defer running.Add(-1)
		var n int
		json.Unmarshal(j.Payload, &n)
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		order = append(order, n)
		mu.Unlock()
		return nil
	})
	for i := range 6 {
		q.Enqueue(app, "send", i, jobs.Options{Lane: "conv1"})
		time.Sleep(2 * time.Millisecond) // distinct created timestamps
	}
	q.Start(context.Background())
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n := len(order)
		mu.Unlock()
		if n == 6 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	q.Stop()
	for i, n := range order {
		if i != n {
			t.Fatalf("lane order %v", order)
		}
	}
	if len(order) != 6 {
		t.Fatalf("ran %d of 6", len(order))
	}
}

func TestConcurrentWorkersRunEachJobOnce(t *testing.T) {
	app := testutil.NewApp(t)
	q := jobs.New(app, 4)
	q.SetPoll(10 * time.Millisecond)
	var count sync.Map
	var total atomic.Int32
	q.Register("k", func(ctx context.Context, j *jobs.Job) error {
		if _, dup := count.LoadOrStore(j.ID, true); dup {
			t.Errorf("job %s ran twice", j.ID)
		}
		total.Add(1)
		return nil
	})
	for range 30 {
		q.Enqueue(app, "k", nil, jobs.Options{})
	}
	q.Start(context.Background())
	deadline := time.Now().Add(10 * time.Second)
	for total.Load() < 30 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	q.Stop()
	if total.Load() != 30 {
		t.Fatalf("ran %d of 30", total.Load())
	}
}

func TestReclaimExpiredLock(t *testing.T) {
	app := testutil.NewApp(t)
	q := newQueue(app)
	id, _ := q.Enqueue(app, "k", nil, jobs.Options{})
	// Simulate a worker that died while holding the job.
	r, _ := app.FindRecordById("jobs", id)
	r.Set("status", "running")
	r.Set("locked_until", time.Now().UTC().Add(-time.Minute))
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	q.Register("k", func(ctx context.Context, j *jobs.Job) error { return nil })
	q.Drain(context.Background())
	if status(t, app, id) != "done" {
		t.Fatal("expired job must be reclaimed")
	}
}
