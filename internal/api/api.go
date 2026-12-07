// SPDX-License-Identifier: AGPL-3.0-or-later

// Package api holds the custom /api/pd routes: writes with side effects
// (sending, events) and admin actions on secrets and inboxes. Plain reads
// and admin CRUD go through PocketBase's record API and its rules.
package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/SebasXeon/pocketdesk/internal/agents"
	"github.com/SebasXeon/pocketdesk/internal/config"
	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/inboxes"
	"github.com/SebasXeon/pocketdesk/internal/outbound"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
	"github.com/SebasXeon/pocketdesk/internal/webhook"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
)

// Hooks lets later features react to conversation actions without this
// package importing them.
type Hooks struct {
	// RunAgent starts an AI agent on a conversation by hand.
	RunAgent func(app core.App, agentID, convID, userID string) error
	// ApproveTool resumes a run waiting for approval of a tool call.
	ApproveTool func(app core.App, runID, stepID string, approve bool, userID string) error
	// Copilot drafts, rewrites, translates or summarizes for a human agent.
	Copilot func(ctx context.Context, app core.App, convID string, req agents.CopilotRequest) (string, error)
}

// API serves /api/pd.
type API struct {
	Cfg    config.Config
	Cipher *crypto.Cipher
	Sender *outbound.Sender
	Client *whatsapp.Client
	Emit   events.Emitter
	Hooks  Hooks
}

// Register adds the routes.
func (a *API) Register(r *router.Router[*core.RequestEvent]) {
	g := r.Group("/api/pd")
	g.GET("/config", a.config)

	auth := g.Group("")
	auth.Bind(apis.RequireAuth("users"))
	auth.POST("/conversations/{id}/messages", a.sendMessage)
	auth.POST("/conversations/{id}/template", a.sendTemplate)
	auth.POST("/conversations/{id}/read", a.markRead)
	auth.GET("/conversations/{id}/window", a.window)
	auth.POST("/conversations/{id}/status", a.setStatus)
	auth.POST("/conversations/{id}/assign", a.assign)
	auth.POST("/conversations/{id}/tags", a.setTags)
	auth.POST("/conversations/{id}/ai", a.setAI)
	auth.POST("/conversations/{id}/run-agent", a.runAgent)
	auth.POST("/conversations/{id}/copilot", a.copilot)
	auth.POST("/ai/runs/{id}/steps/{step}/approve", a.approve(true))
	auth.POST("/ai/runs/{id}/steps/{step}/decline", a.approve(false))

	admin := g.Group("")
	admin.Bind(apis.RequireAuth("users"))
	admin.BindFunc(requireAdmin())
	admin.GET("/secrets/{collection}/{id}", a.secretStatus)
	admin.PUT("/secrets/{collection}/{id}", a.setSecrets)
	admin.POST("/inboxes/{id}/test", a.testInbox)
	admin.POST("/inboxes/{id}/subscribe", a.subscribeInbox)
	admin.POST("/inboxes/{id}/templates/sync", a.syncTemplates)
}

func requireAdmin() func(*core.RequestEvent) error {
	return func(re *core.RequestEvent) error {
		if re.Auth == nil || re.Auth.GetString("role") != "admin" {
			return re.ForbiddenError("Admins only.", nil)
		}
		return re.Next()
	}
}

func (a *API) config(re *core.RequestEvent) error {
	return re.JSON(http.StatusOK, map[string]any{
		"public_url": a.Cfg.PublicURL,
		"source_url": a.Cfg.SourceURL,
	})
}

func (a *API) conversation(re *core.RequestEvent) (*core.Record, error) {
	conv, err := re.App.FindRecordById("conversations", re.Request.PathValue("id"))
	if err != nil {
		return nil, re.NotFoundError("Conversation not found.", nil)
	}
	return conv, nil
}

// sendError maps a send failure to an HTTP error.
func sendError(re *core.RequestEvent, err error) error {
	switch {
	case errors.Is(err, outbound.ErrWindowClosed), errors.Is(err, outbound.ErrEmpty),
		errors.Is(err, outbound.ErrTooLong), errors.Is(err, outbound.ErrBlocked):
		return re.BadRequestError(err.Error(), nil)
	}
	if strings.Contains(err.Error(), "template") || strings.Contains(err.Error(), "variable") {
		return re.BadRequestError(err.Error(), nil)
	}
	return err
}

// sendMessage accepts JSON {body, note} or multipart with "body", "note"
// and "attachments" files.
func (a *API) sendMessage(re *core.RequestEvent) error {
	conv, err := a.conversation(re)
	if err != nil {
		return err
	}
	var in struct {
		Body string `json:"body" form:"body"`
		Note bool   `json:"note" form:"note"`
	}
	if err := re.BindBody(&in); err != nil {
		return re.BadRequestError("Invalid body.", err)
	}
	files, _ := re.FindUploadedFiles("attachments")
	msg, err := a.Sender.Send(conv, outbound.Reply{
		Body: in.Body, Note: in.Note, Attachments: files,
		Author: outbound.Author{Type: "user", User: re.Auth.Id},
	})
	if err != nil {
		return sendError(re, err)
	}
	return re.JSON(http.StatusOK, msg)
}

func (a *API) sendTemplate(re *core.RequestEvent) error {
	conv, err := a.conversation(re)
	if err != nil {
		return err
	}
	var in struct {
		TemplateID string            `json:"template_id"`
		Params     map[string]string `json:"params"`
	}
	if err := re.BindBody(&in); err != nil {
		return re.BadRequestError("Invalid body.", err)
	}
	msg, err := a.Sender.Template(conv, in.TemplateID, in.Params, outbound.Author{Type: "user", User: re.Auth.Id})
	if err != nil {
		return sendError(re, err)
	}
	return re.JSON(http.StatusOK, msg)
}

func (a *API) markRead(re *core.RequestEvent) error {
	conv, err := a.conversation(re)
	if err != nil {
		return err
	}
	if err := a.Sender.MarkRead(conv); err != nil {
		return err
	}
	return re.NoContent(http.StatusNoContent)
}

func (a *API) window(re *core.RequestEvent) error {
	conv, err := a.conversation(re)
	if err != nil {
		return err
	}
	exp, err := a.Sender.WindowExpiry(conv)
	if err != nil {
		return err
	}
	out := map[string]any{"open": !exp.IsZero() && time.Now().Before(exp), "expires_at": nil}
	if !exp.IsZero() {
		out["expires_at"] = exp.UTC()
	}
	return re.JSON(http.StatusOK, out)
}

func (a *API) setStatus(re *core.RequestEvent) error {
	conv, err := a.conversation(re)
	if err != nil {
		return err
	}
	var in struct {
		Status string `json:"status"`
	}
	if err := re.BindBody(&in); err != nil || !slices.Contains([]string{"open", "pending", "resolved"}, in.Status) {
		return re.BadRequestError("Status must be open, pending or resolved.", nil)
	}
	return a.update(re, conv, func(c *core.Record) []events.Event {
		old := c.GetString("status")
		if old == in.Status {
			return nil
		}
		c.Set("status", in.Status)
		if in.Status == "resolved" {
			c.Set("resolved_at", time.Now().UTC())
			c.Set("needs_human", false)
		}
		return []events.Event{{Name: events.ConversationStatusChanged, Data: map[string]any{"from": old, "to": in.Status}}}
	})
}

func (a *API) assign(re *core.RequestEvent) error {
	conv, err := a.conversation(re)
	if err != nil {
		return err
	}
	var in struct {
		UserID string `json:"user_id"`
	}
	if err := re.BindBody(&in); err != nil {
		return re.BadRequestError("Invalid body.", err)
	}
	if in.UserID != "" {
		if _, err := re.App.FindRecordById("users", in.UserID); err != nil {
			return re.BadRequestError("Unknown user.", nil)
		}
	}
	return a.update(re, conv, func(c *core.Record) []events.Event {
		if c.GetString("assignee") == in.UserID {
			return nil
		}
		c.Set("assignee", in.UserID)
		return []events.Event{{Name: events.ConversationAssigned, Data: map[string]any{"user_id": in.UserID}}}
	})
}

func (a *API) setTags(re *core.RequestEvent) error {
	conv, err := a.conversation(re)
	if err != nil {
		return err
	}
	var in struct {
		Tags []string `json:"tags"`
	}
	if err := re.BindBody(&in); err != nil {
		return re.BadRequestError("Invalid body.", err)
	}
	tags := CleanTags(in.Tags)
	return a.update(re, conv, func(c *core.Record) []events.Event {
		c.Set("tags", tags)
		return nil
	})
}

// CleanTags trims, lowercases and dedupes tags.
func CleanTags(in []string) []string {
	out := []string{}
	for _, t := range in {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && len(t) <= 50 && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// setAI pauses or resumes the AI on a conversation ("Take over" / "Resume AI").
func (a *API) setAI(re *core.RequestEvent) error {
	conv, err := a.conversation(re)
	if err != nil {
		return err
	}
	var in struct {
		Paused bool `json:"paused"`
	}
	if err := re.BindBody(&in); err != nil {
		return re.BadRequestError("Invalid body.", err)
	}
	return a.update(re, conv, func(c *core.Record) []events.Event {
		c.Set("ai_paused", in.Paused)
		if !in.Paused {
			c.Set("needs_human", false)
		}
		return nil
	})
}

func (a *API) runAgent(re *core.RequestEvent) error {
	conv, err := a.conversation(re)
	if err != nil {
		return err
	}
	var in struct {
		AgentID string `json:"agent_id"`
	}
	if err := re.BindBody(&in); err != nil || in.AgentID == "" {
		return re.BadRequestError("agent_id is required.", nil)
	}
	if a.Hooks.RunAgent == nil {
		return re.BadRequestError("AI agents are not available.", nil)
	}
	if err := a.Hooks.RunAgent(re.App, in.AgentID, conv.Id, re.Auth.Id); err != nil {
		return re.BadRequestError(err.Error(), nil)
	}
	return re.NoContent(http.StatusAccepted)
}

func (a *API) copilot(re *core.RequestEvent) error {
	conv, err := a.conversation(re)
	if err != nil {
		return err
	}
	var in agents.CopilotRequest
	if err := re.BindBody(&in); err != nil {
		return re.BadRequestError("Invalid request.", nil)
	}
	if a.Hooks.Copilot == nil {
		return re.BadRequestError("The AI copilot is not available.", nil)
	}
	text, err := a.Hooks.Copilot(re.Request.Context(), re.App, conv.Id, in)
	switch {
	case errors.Is(err, agents.ErrAIDisabled), errors.Is(err, agents.ErrCopilotModel),
		errors.Is(err, agents.ErrCopilotAction), errors.Is(err, agents.ErrCopilotText):
		return re.BadRequestError(err.Error(), nil)
	case err != nil:
		re.App.Logger().Warn("copilot failed", "conversation", conv.Id, "action", in.Action, "error", err)
		return re.Error(http.StatusBadGateway, "The AI copilot failed: "+err.Error(), nil)
	}
	return re.JSON(http.StatusOK, map[string]string{"text": text})
}

func (a *API) approve(ok bool) func(*core.RequestEvent) error {
	return func(re *core.RequestEvent) error {
		if a.Hooks.ApproveTool == nil {
			return re.BadRequestError("AI agents are not available.", nil)
		}
		if err := a.Hooks.ApproveTool(re.App, re.Request.PathValue("id"), re.Request.PathValue("step"), ok, re.Auth.Id); err != nil {
			return re.BadRequestError(err.Error(), nil)
		}
		return re.NoContent(http.StatusAccepted)
	}
}

// update saves a change to conv and emits its events in one transaction.
func (a *API) update(re *core.RequestEvent, conv *core.Record, change func(*core.Record) []events.Event) error {
	var saved *core.Record
	err := re.App.RunInTransaction(func(tx core.App) error {
		c, err := tx.FindRecordById("conversations", conv.Id)
		if err != nil {
			return err
		}
		evs := change(c)
		if err := tx.Save(c); err != nil {
			return err
		}
		for _, e := range evs {
			e.ConversationID = c.Id
			e.Actor = events.ActorUser
			e.ActorID = re.Auth.Id
			if err := a.Emit(tx, e); err != nil {
				return err
			}
		}
		saved = c
		return nil
	})
	if err != nil {
		return err
	}
	return re.JSON(http.StatusOK, saved)
}

func (a *API) secretRecord(re *core.RequestEvent) (*core.Record, error) {
	col := re.Request.PathValue("collection")
	if _, ok := secrets.Fields[col]; !ok {
		return nil, re.NotFoundError("", nil)
	}
	r, err := re.App.FindRecordById(col, re.Request.PathValue("id"))
	if err != nil {
		return nil, re.NotFoundError("", nil)
	}
	return r, nil
}

func (a *API) secretStatus(re *core.RequestEvent) error {
	r, err := a.secretRecord(re)
	if err != nil {
		return err
	}
	return re.JSON(http.StatusOK, secrets.Status(r))
}

// setSecrets sets secret fields. A field left out keeps its value; an empty
// string clears it.
func (a *API) setSecrets(re *core.RequestEvent) error {
	r, err := a.secretRecord(re)
	if err != nil {
		return err
	}
	var in map[string]string
	if err := re.BindBody(&in); err != nil {
		return re.BadRequestError("Invalid body.", err)
	}
	for field, value := range in {
		if !secrets.IsSecret(r.Collection().Name, field) {
			return re.BadRequestError("Unknown secret field "+field+".", nil)
		}
		if err := secrets.Set(a.Cipher, r, field, strings.TrimSpace(value)); err != nil {
			return err
		}
	}
	if r.Collection().Name == "inboxes" {
		r.Set("auth_error", false)
	}
	if err := re.App.Save(r); err != nil {
		return err
	}
	return re.JSON(http.StatusOK, secrets.Status(r))
}

func (a *API) inboxAccount(re *core.RequestEvent) (*core.Record, whatsapp.Account, error) {
	inbox, err := re.App.FindRecordById("inboxes", re.Request.PathValue("id"))
	if err != nil {
		return nil, whatsapp.Account{}, re.NotFoundError("", nil)
	}
	acc, err := inboxes.Account(a.Cipher, inbox)
	if err != nil {
		return nil, whatsapp.Account{}, re.BadRequestError("The inbox credentials cannot be read; enter them again.", nil)
	}
	if acc.AccessToken == "" {
		return nil, whatsapp.Account{}, re.BadRequestError("Set the access token first.", nil)
	}
	return inbox, acc, nil
}

func (a *API) testInbox(re *core.RequestEvent) error {
	_, acc, err := a.inboxAccount(re)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(re.Request.Context(), 30*time.Second)
	defer cancel()
	if err := a.Client.ValidateCredentials(ctx, acc); err != nil {
		return re.BadRequestError("Meta rejected the credentials: "+err.Error(), nil)
	}
	return re.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) subscribeInbox(re *core.RequestEvent) error {
	inbox, acc, err := a.inboxAccount(re)
	if err != nil {
		return err
	}
	if a.Cfg.PublicURL == "" {
		return re.BadRequestError("Set PD_PUBLIC_URL to the public HTTPS address of this server first.", nil)
	}
	verify, err := secrets.Get(a.Cipher, inbox, "verify_token")
	if err != nil || verify == "" {
		return re.BadRequestError("Set the verify token first.", nil)
	}
	ctx, cancel := context.WithTimeout(re.Request.Context(), 30*time.Second)
	defer cancel()
	if err := a.Client.SubscribeWebhook(ctx, acc, a.Cfg.PublicURL+webhook.Path(inbox.Id), verify); err != nil {
		return re.BadRequestError("Meta refused the subscription: "+err.Error(), nil)
	}
	return re.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) syncTemplates(re *core.RequestEvent) error {
	if _, _, err := a.inboxAccount(re); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(re.Request.Context(), 60*time.Second)
	defer cancel()
	n, err := a.Sender.SyncTemplates(ctx, re.Request.PathValue("id"))
	if err != nil {
		return re.BadRequestError("Syncing templates failed: "+err.Error(), nil)
	}
	return re.JSON(http.StatusOK, map[string]int{"templates": n})
}
