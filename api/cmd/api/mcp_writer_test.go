package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mcpserver"
)

func TestMCPTaskWriterReplay(t *testing.T) {
	r := chi.NewRouter()
	r.Post("/tasks/{id}/move", func(w http.ResponseWriter, r *http.Request) {
		c, ok := httpx.FromContext(r.Context())
		if !ok || c.Email != "ops@x" {
			httpx.Error(w, http.StatusUnauthorized, "no_claims", "claims lost", nil)
			return
		}
		if id := chi.URLParam(r, "id"); id != "T1" {
			httpx.Error(w, http.StatusUnprocessableEntity, "illegal_transition", "cannot move "+id, nil)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"id": "T1", "status": "closed"})
	})
	a := mcpTaskWriter{routes: r}

	// The outer /mcp request leaves its own chi route context behind; the
	// replay must route on its own path regardless.
	outer := chi.NewRouteContext()
	outer.RoutePath = "/mcp"
	ctx := context.WithValue(context.Background(), chi.RouteCtxKey, outer)
	claims := &httpx.Claims{Email: "ops@x"}

	task, err := a.Do(ctx, claims, http.MethodPost, "/tasks/T1/move", map[string]any{"status": "closed"})
	if err != nil || task.ID != "T1" || task.Status != "closed" {
		t.Fatalf("task = %+v, err = %v", task, err)
	}

	_, err = a.Do(ctx, claims, http.MethodPost, "/tasks/T2/move", map[string]any{})
	var we *mcpserver.WriteError
	if !errors.As(err, &we) || we.Status != 422 || we.Code != "illegal_transition" || we.Message != "cannot move T2" {
		t.Fatalf("err = %#v", err)
	}
}

// A refusal's details reach the MCP layer (start_timer_work_task names the
// task the clock already runs on from them), and the running-timer read
// tells 204 from a clock.
func TestMCPTaskWriterDetailsAndRunningTimer(t *testing.T) {
	running := false
	r := chi.NewRouter()
	r.Post("/tasks/{id}/time/start", func(w http.ResponseWriter, r *http.Request) {
		httpx.Error(w, http.StatusConflict, "timer_running", "you already have a running timer",
			map[string]string{"taskId": "T2", "title": "other"})
	})
	r.Get("/tasks/time/running", func(w http.ResponseWriter, r *http.Request) {
		if !running {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"taskId": "T2", "title": "other", "startedAt": "2026-12-08T07:00:00Z"})
	})
	a := mcpTaskWriter{routes: r}
	claims := &httpx.Claims{Email: "ops@x"}

	_, err := a.Do(context.Background(), claims, http.MethodPost, "/tasks/T1/time/start", map[string]any{})
	var we *mcpserver.WriteError
	if !errors.As(err, &we) || we.Code != "timer_running" || string(we.Details) != `{"taskId":"T2","title":"other"}` {
		t.Fatalf("err = %#v", err)
	}

	rt, err := a.RunningTimer(context.Background(), claims)
	if err != nil || rt != nil {
		t.Fatalf("idle: %+v %v", rt, err)
	}
	running = true
	rt, err = a.RunningTimer(context.Background(), claims)
	if err != nil || rt == nil || rt.TaskID != "T2" || rt.Title != "other" || rt.StartedAt.Hour() != 7 {
		t.Fatalf("running: %+v %v", rt, err)
	}
}

func TestMCPFileStoreReplay(t *testing.T) {
	r := chi.NewRouter()
	r.Post("/files", func(w http.ResponseWriter, r *http.Request) {
		c, ok := httpx.FromContext(r.Context())
		if !ok || c.Email != "ops@x" {
			httpx.Error(w, http.StatusUnauthorized, "no_claims", "claims lost", nil)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid_form", err.Error(), nil)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "missing_file", err.Error(), nil)
			return
		}
		defer file.Close()
		content, _ := io.ReadAll(file)
		if string(content) == "refuse" {
			httpx.Error(w, http.StatusUnsupportedMediaType, "unsupported_mime", "file type not allowed", nil)
			return
		}
		httpx.JSON(w, http.StatusCreated, map[string]any{
			"id": "f1", "name": header.Filename, "mimeType": "text/plain", "sizeBytes": len(content),
			"scope": r.FormValue("scope"), "scopeRef": r.FormValue("scopeRef"), "uploadedBy": c.Email,
		})
	})
	r.Get("/files", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, http.StatusOK, []map[string]any{{"id": "f1", "name": r.URL.Query().Get("scope") + ":" + r.URL.Query().Get("scopeRef")}})
	})
	s := mcpFileStore{routes: r}

	outer := chi.NewRouteContext()
	outer.RoutePath = "/mcp"
	ctx := context.WithValue(context.Background(), chi.RouteCtxKey, outer)
	claims := &httpx.Claims{Email: "ops@x"}

	f, err := s.Attach(ctx, claims, "project", "pj1", `ТЗ "нове" (B2B).txt`, []byte("текст"))
	if err != nil || f.ID != "f1" || f.Name != `ТЗ "нове" (B2B).txt` || f.SizeBytes != 10 || f.UploadedBy != "ops@x" {
		t.Fatalf("file = %+v, err = %v", f, err)
	}

	_, err = s.Attach(ctx, claims, "task", "T1", "a.bin", []byte("refuse"))
	var we *mcpserver.WriteError
	if !errors.As(err, &we) || we.Status != 415 || we.Code != "unsupported_mime" {
		t.Fatalf("err = %#v", err)
	}

	fs, err := s.List(ctx, claims, "project", "pj 1")
	if err != nil || len(fs) != 1 || fs[0].Name != "project:pj 1" {
		t.Fatalf("list = %+v, err = %v", fs, err)
	}
}
