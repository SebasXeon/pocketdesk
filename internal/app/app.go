// SPDX-License-Identifier: AGPL-3.0-or-later

// Package app wires PocketDesk into a PocketBase instance: routes, hooks,
// workers and CLI commands.
package app

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"

	"github.com/SebasXeon/pocketdesk/internal/agents"
	"github.com/SebasXeon/pocketdesk/internal/api"
	"github.com/SebasXeon/pocketdesk/internal/automation"
	"github.com/SebasXeon/pocketdesk/internal/config"
	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/ingest"
	"github.com/SebasXeon/pocketdesk/internal/jobs"
	"github.com/SebasXeon/pocketdesk/internal/knowledge"
	"github.com/SebasXeon/pocketdesk/internal/outbound"
	"github.com/SebasXeon/pocketdesk/internal/webhook"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
	"github.com/SebasXeon/pocketdesk/web"
)

// Services are the shared pieces handed to every PocketDesk package.
type Services struct {
	App    core.App
	Cfg    config.Config
	Cipher *crypto.Cipher
	Queue  *jobs.Queue

	WhatsApp *whatsapp.Client
	Emit     events.Emitter
	Sender   *outbound.Sender
	Agents   *agents.Runner
	API      *api.API
}

// NewServices builds the services for app. It fails without a valid key.
func NewServices(app core.App, cfg config.Config) (*Services, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	c, err := crypto.New(cfg.EncryptionKey)
	if err != nil {
		return nil, err
	}
	return &Services{App: app, Cfg: cfg, Cipher: c, Queue: jobs.New(app, cfg.Workers)}, nil
}

// Register adds PocketDesk's commands, routes and hooks to pb.
func Register(pb *pocketbase.PocketBase) error {
	cfg := config.FromEnv()
	pb.RootCmd.AddCommand(userCommand(pb))

	var svc *Services
	pb.OnServe().BindFunc(func(e *core.ServeEvent) error {
		var err error
		if svc, err = NewServices(e.App, cfg); err != nil {
			return err
		}
		if err := applyServerSettings(e.App, cfg); err != nil {
			return fmt.Errorf("applying server settings: %w", err)
		}
		if err := Setup(svc, e); err != nil {
			return err
		}
		svc.Queue.Start(context.Background())
		return e.Next()
	})
	pb.OnTerminate().BindFunc(func(e *core.TerminateEvent) error {
		if svc != nil {
			svc.Queue.Stop()
		}
		return e.Next()
	})

	pb.OnServe().Bind(&hook.Handler[*core.ServeEvent]{
		Func: func(e *core.ServeEvent) error {
			if ui, ok := web.FS(); ok && !e.Router.HasRoute(http.MethodGet, "/{path...}") {
				e.Router.GET("/{path...}", apis.Static(ui, true))
			}
			return e.Next()
		},
		Priority: 999, // last, so API and webhook routes win
	})
	return nil
}

// Setup registers job handlers, hooks, routes and cron jobs on a serving app.
func Setup(svc *Services, e *core.ServeEvent) error {
	app := svc.App
	app.Cron().MustAdd("pd_jobs_cleanup", "17 3 * * *", func() {
		if err := jobs.Cleanup(app, 7*24*time.Hour); err != nil {
			app.Logger().Error("cleaning up jobs", "error", err)
		}
	})
	e.Router.GET("/api/pd/health", func(re *core.RequestEvent) error {
		return re.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})
	if err := registerFeatures(svc, e); err != nil {
		return fmt.Errorf("setting up features: %w", err)
	}
	return nil
}

// registerFeatures is extended milestone by milestone.
func registerFeatures(svc *Services, e *core.ServeEvent) error {
	wa := whatsapp.New(svc.App.Logger().With("component", "whatsapp"))
	if svc.Cfg.WhatsAppBaseURL != "" {
		wa.SetBaseURL(svc.Cfg.WhatsAppBaseURL)
	}
	svc.WhatsApp = wa
	svc.Emit = events.QueueEmitter(svc.Queue)

	in := ingest.New(svc.App, svc.Cipher, wa, svc.Emit)
	svc.Queue.Register(ingest.JobKind, in.HandleJob)
	(&webhook.Handler{Cipher: svc.Cipher, Queue: svc.Queue}).Register(e.Router)

	out := outbound.New(svc.App, svc.Cipher, wa, svc.Queue, svc.Emit)
	out.Register(svc.Queue)
	svc.Sender = out
	runner := agents.New(svc.App, svc.Cipher, out, svc.Queue, svc.Emit, svc.Cfg.AIToolsAllowPrivate)
	runner.Register(svc.Queue)
	svc.Agents = runner

	kb := knowledge.New(svc.App, svc.Cipher, svc.Queue)
	if err := kb.Register(e); err != nil {
		return err
	}
	runner.Knowledge = kb

	svc.API = &api.API{Cfg: svc.Cfg, Cipher: svc.Cipher, Sender: out, Client: wa, Emit: svc.Emit,
		Hooks: api.Hooks{RunAgent: runner.RunAgent, ApproveTool: runner.Approve, Copilot: runner.Copilot}}
	svc.API.Register(e.Router)
	svc.App.Cron().MustAdd("pd_template_sync", "23 */6 * * *", func() {
		inboxes, err := svc.App.FindAllRecords("inboxes", dbx.HashExp{"enabled": true})
		if err != nil {
			svc.App.Logger().Error("listing inboxes for template sync", "error", err)
			return
		}
		for _, in := range inboxes {
			if err := out.QueueTemplateSync(svc.App, in.Id); err != nil {
				svc.App.Logger().Error("queueing template sync", "inbox", in.Id, "error", err)
			}
		}
	})

	engine := automation.New(svc.App, out, runner, svc.Queue, svc.Emit)
	engine.Register(svc.Queue)
	svc.App.Cron().MustAdd("pd_time_rules", "* * * * *", func() {
		if err := engine.Tick(); err != nil {
			svc.App.Logger().Error("checking time rules", "error", err)
		}
	})
	return nil
}
