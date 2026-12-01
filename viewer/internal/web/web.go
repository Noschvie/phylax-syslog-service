// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web serves the pages of the Phylax Syslog Viewer.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

//go:generate go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate

//go:embed static/*
var staticFiles embed.FS

// queryTimeout limits every database query of a request.
const queryTimeout = 5 * time.Second

// Dependencies of the handler.
type Dependencies struct {
	Store    *store.Store
	Service  *service.Client
	Location *time.Location
	Version  string
	Logger   *slog.Logger
	// Now returns the current time; tests set a fixed clock.
	Now func() time.Time
}

type handler struct {
	Dependencies
}

// NewHandler returns the HTTP handler with all routes and security headers.
func NewHandler(deps Dependencies) http.Handler {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.Location == nil {
		deps.Location = time.UTC
	}
	h := &handler{deps}

	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServerFS(static))))
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /messages", h.messages)
	mux.HandleFunc("GET /{$}", h.overview)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Not found", http.StatusNotFound)
	})
	return securityHeaders(mux)
}

func (h *handler) meta(title, nav string) PageMeta {
	now := h.Now().In(h.Location)
	zone := now.Format("MST")
	return PageMeta{
		Title:    title,
		Nav:      nav,
		Version:  h.Version,
		TimeZone: h.Location.String() + " (" + zone + ")",
		ZoneAbbr: zone,
	}
}

func (h *handler) overview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()

	view := OverviewView{location: h.Location}
	overview, err := h.Store.Overview(ctx, h.Now())
	switch {
	case store.IsUnavailable(err):
		view.Unavailable = err.Error()
	case err != nil:
		h.Logger.Error("overview query failed", "error", err)
		view.Unavailable = "The overview could not be loaded: " + err.Error()
	default:
		view.Overview = overview
	}
	view.Chart = newChart(view.Overview.Hourly, h.Location)

	var health service.Health
	var healthErr error
	if h.Service.Configured() {
		health, healthErr = h.Service.Health(ctx)
	}
	view.Service = newServiceState(h.Service.Configured(), health, healthErr)

	h.render(w, r, OverviewPage(h.meta("Overview", "overview"), view))
}

func (h *handler) messages(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()

	form, filter, cursor := parseMessagesQuery(r.URL.Query())
	view := MessagesView{Form: form, location: h.Location}

	hosts, err := h.Store.Hostnames(ctx)
	if store.IsUnavailable(err) {
		view.Unavailable = err.Error()
		h.render(w, r, MessagesPage(h.meta("Messages", "messages"), view))
		return
	}
	if err != nil {
		h.Logger.Error("host query failed", "error", err)
	}
	view.Hosts = hosts

	page, err := h.Store.Messages(ctx, filter, cursor, pageSize, h.Now())
	if err != nil {
		// The search text is user input and may contain anything; it is not logged.
		h.Logger.Error("message query failed", "error", err)
		view.Error = "The messages could not be loaded. Narrow the time range or the search and try again."
	}
	view.Page = page
	h.render(w, r, MessagesPage(h.meta("Messages", "messages"), view))
}

// healthz is the liveness check of the viewer container: 200 when the
// database can be read and has a supported schema.
func (h *handler) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	status, code, message := "ok", http.StatusOK, ""
	if err := h.Store.Check(ctx); err != nil {
		status, code, message = "fail", http.StatusServiceUnavailable, err.Error()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"status": status, "version": h.Version, "message": message})
}

func (h *handler) render(w http.ResponseWriter, r *http.Request, component templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := component.Render(r.Context(), w); err != nil {
		h.Logger.Error("render failed", "path", r.URL.Path, "error", err)
	}
}

// securityHeaders sets a strict Content Security Policy (no inline scripts or
// styles; htmx indicator styles are disabled in the htmx-config meta tag) and
// the usual hardening headers.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; "+
				"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		next.ServeHTTP(w, r)
	})
}
