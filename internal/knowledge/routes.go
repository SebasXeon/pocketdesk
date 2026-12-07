// SPDX-License-Identifier: AGPL-3.0-or-later

package knowledge

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Service) registerRoutes(e *core.ServeEvent) {
	g := e.Router.Group("/api/pd/knowledge")
	g.Bind(apis.RequireAuth("users"))
	g.BindFunc(func(re *core.RequestEvent) error {
		if re.Auth == nil || re.Auth.GetString("role") != "admin" {
			return re.ForbiddenError("Admins only.", nil)
		}
		return re.Next()
	})
	g.GET("/status", s.statusRoute)
	g.POST("/search", s.searchRoute)
	g.POST("/reindex", s.reindexRoute)
	g.POST("/test", s.testRoute)
}

func (s *Service) statusRoute(re *core.RequestEvent) error {
	st, err := s.Status(re.App)
	if err != nil {
		return re.InternalServerError("", err)
	}
	return re.JSON(http.StatusOK, st)
}

func (s *Service) searchRoute(re *core.RequestEvent) error {
	var body struct {
		Query string `json:"query"`
		Agent string `json:"agent"`
		Limit int    `json:"limit"`
	}
	if err := re.BindBody(&body); err != nil {
		return re.BadRequestError("Invalid body.", err)
	}
	if strings.TrimSpace(body.Query) == "" {
		return re.BadRequestError("Type a question to search for.", nil)
	}
	if body.Limit <= 0 || body.Limit > 20 {
		body.Limit = 5
	}
	ctx, cancel := context.WithTimeout(re.Request.Context(), 30*time.Second)
	defer cancel()
	res, err := s.Search(ctx, re.App, body.Query, body.Agent, body.Limit)
	if err != nil {
		return re.InternalServerError("", err)
	}
	return re.JSON(http.StatusOK, res)
}

func (s *Service) reindexRoute(re *core.RequestEvent) error {
	if err := s.ReindexAll(re.App); err != nil {
		return re.InternalServerError("", err)
	}
	return re.NoContent(http.StatusNoContent)
}

// testRoute embeds a sample sentence with the saved settings.
func (s *Service) testRoute(re *core.RequestEvent) error {
	cfg, err := s.config(re.App)
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {
			return re.BadRequestError("Choose an embedding provider and model, and save, first.", nil)
		}
		return re.BadRequestError(err.Error(), nil)
	}
	ctx, cancel := context.WithTimeout(re.Request.Context(), 30*time.Second)
	defer cancel()
	start := time.Now()
	vecs, err := cfg.Embedder.Embed(ctx, []string{"How long does shipping take?"})
	if err != nil {
		return re.BadRequestError("The embeddings API failed: "+err.Error(), nil)
	}
	return re.JSON(http.StatusOK, map[string]any{
		"model": cfg.Label, "dimensions": len(vecs[0]), "ms": time.Since(start).Milliseconds(),
	})
}
