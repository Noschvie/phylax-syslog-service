// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web serves the pages of the Phylax Syslog Viewer.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/a-h/templ"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/auth"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/devices"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/live"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/mqtt"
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
	Store   *store.Store
	Service *service.Client
	// ServiceToken is the shared secret of the service's delete routes
	// (SERVICE_API_TOKEN); empty disables deleting hosts.
	ServiceToken string
	Location     *time.Location
	// Live distributes new messages to the live view; its Run loop is started by the caller.
	Live *live.Broker
	// Auth signs users in with Keycloak; nil or disabled means no sign-in
	// (a notice in the top bar says so).
	Auth *auth.Service
	// Devices adds device names (MQTT_BROKER) to the hostnames of messages;
	// nil hides the device column.
	Devices *devices.Directory
	// MQTT returns the state of the broker connection for the service page;
	// nil without MQTT_BROKER.
	MQTT func() mqtt.State
	// HostQuietAfter marks hosts without messages for this long as quiet.
	HostQuietAfter time.Duration
	// BasePath is the normalised BASE_PATH ("/syslog", or "" at the root).
	BasePath string
	Version  string
	Logger   *slog.Logger
	// Now returns the current time; tests set a fixed clock.
	Now func() time.Time
}

type handler struct {
	Dependencies
	// assetVersion is appended to the URLs of static files (assetURL).
	assetVersion    string
	settingsMu      sync.Mutex
	settings        service.Settings
	settingsExpires time.Time
	settingsLoading bool
}

const settingsTTL = 5 * time.Minute
const settingsTimeout = 500 * time.Millisecond

// retentionSettings starts a refresh without delaying the overview and
// returns the last known settings meanwhile, so the figures do not vanish
// for the duration of every refresh. Failed refreshes are cached too (as no
// settings), so an unavailable service is not queried on every page load.
func (h *handler) retentionSettings() service.Settings {
	if !h.Service.Configured() {
		return service.Settings{}
	}
	h.settingsMu.Lock()
	defer h.settingsMu.Unlock()
	if !h.settingsLoading && !time.Now().Before(h.settingsExpires) {
		h.settingsLoading = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), settingsTimeout)
			defer cancel()
			settings, err := h.Service.Settings(ctx)
			if err != nil {
				h.Logger.Warn("service settings request failed", "error", err)
			}
			h.settingsMu.Lock()
			h.settings = settings
			h.settingsExpires = time.Now().Add(settingsTTL)
			h.settingsLoading = false
			h.settingsMu.Unlock()
		}()
	}
	return h.settings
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
	if deps.HostQuietAfter <= 0 {
		deps.HostQuietAfter = 24 * time.Hour
	}
	h := &handler{Dependencies: deps, assetVersion: assetVersion(deps.Version, deps.Now())}

	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}

	// Pages and the live stream require a session with the client role when
	// sign-in is enabled; static files, the health check and the sign-in
	// routes do not.
	pages := http.NewServeMux()
	pages.HandleFunc("GET /messages", h.messages)
	pages.HandleFunc("GET /messages/{id}", h.detail)
	pages.HandleFunc("GET /hosts", h.hosts)
	pages.HandleFunc("POST /api/delete-host", h.deleteHost)
	pages.HandleFunc("GET /api/host-deletion", h.hostDeletion)
	pages.HandleFunc("GET /api/host-deletions", h.hostDeletions)
	pages.HandleFunc("GET /live", h.live)
	pages.HandleFunc("GET /live/stream", h.liveStream)
	pages.HandleFunc("GET /service", h.service)
	pages.HandleFunc("GET /service/status", h.serviceStatus)
	pages.HandleFunc("GET /{$}", h.overview)
	pages.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Not found", http.StatusNotFound)
	})

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServerFS(static))))
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /auth/login", h.login)
	mux.HandleFunc("GET /auth/callback", h.callback)
	mux.HandleFunc("POST /auth/logout", h.logout)
	mux.Handle("/", h.requireSession(pages))

	formAction := "'self'"
	if h.authEnabled() {
		// The logout form redirects to Keycloak; browsers apply form-action
		// to redirects after a form submission.
		formAction += " " + h.Auth.ProviderOrigin()
	}
	root := mount(h.BasePath, mux, http.HandlerFunc(h.healthz))
	return securityHeaders(withDevices(h.Devices, withBasePath(h.BasePath, root)), formAction)
}

func (h *handler) meta(r *http.Request, title, nav string) PageMeta {
	now := h.Now().In(h.Location)
	zone := now.Format("MST")
	meta := PageMeta{
		Title:        title,
		Nav:          nav,
		Version:      h.Version,
		AssetVersion: h.assetVersion,
		TimeZone:     h.Location.String() + " (" + zone + ")",
		ZoneAbbr:     zone,
		AuthEnabled:  h.authEnabled(),
	}
	if session := sessionFrom(r); session != nil {
		meta.Username = session.Username
		meta.CSRFToken = session.CSRFToken
		meta.Authorized = session.Authorized
		meta.Role = "no access"
		if session.Authorized && h.Auth != nil {
			meta.Role = h.Auth.RequiredRole()
		}
	}
	return meta
}

func (h *handler) overview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()

	now := h.Now()
	settings := h.retentionSettings()
	view := OverviewView{location: h.Location, Updated: now, DBRetentionDays: settings.DBRetentionDays, DailyDays: dailyDays}
	if settings.StatsRetentionDays != nil && *settings.StatsRetentionDays > 0 && *settings.StatsRetentionDays < dailyDays {
		view.DailyDays = *settings.StatsRetentionDays
	}
	overview, err := h.Store.Overview(ctx, now)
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
	if view.Unavailable == "" {
		days, err := h.Store.DailyCounts(ctx, now, h.Location, view.DailyDays)
		if err != nil {
			h.Logger.Error("daily counts query failed", "error", err)
			view.DailyError = "The messages per day could not be loaded."
		}
		view.Daily = newDailyChart(days, view.Overview.Oldest)
	}

	view.Service = h.serviceState(ctx)

	h.render(w, r, OverviewPage(h.meta(r, "Overview", "overview"), view))
}

// serviceState asks the syslog service for its health report.
func (h *handler) serviceState(ctx context.Context) ServiceState {
	var health service.Health
	var err error
	if h.Service.Configured() {
		health, err = h.Service.Health(ctx)
	}
	return newServiceState(h.Service.Configured(), health, err)
}

// mqttState is the connection to the MQTT broker, empty without MQTT_BROKER.
func (h *handler) mqttState() MQTTState {
	if h.MQTT == nil {
		return MQTTState{}
	}
	return newMQTTState(h.MQTT(), h.Devices.Len(), h.Now(), h.Location)
}

// service is the page with the status and the health checks of the syslog
// service and the state of the MQTT broker.
func (h *handler) service(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	h.render(w, r, ServicePage(h.meta(r, "Service", "service"), ServiceView{Service: h.serviceState(ctx), MQTT: h.mqttState()}))
}

// serviceStatus is the live part of the status bar (service and database),
// an htmx fragment that refreshes itself.
func (h *handler) serviceStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	view := StatusBarView{Service: h.serviceState(ctx)}
	totals, err := h.Store.Totals(ctx)
	switch {
	case store.IsUnavailable(err):
		view.DatabaseError = err.Error()
	case err != nil:
		h.Logger.Error("status bar query failed", "error", err)
		view.DatabaseError = err.Error()
	default:
		view.Database = totals
	}
	h.render(w, r, statusBarLive(view))
}

func (h *handler) messages(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()

	form, filter, cursor := parseMessagesQuery(r.URL.Query(), h.Location)
	view := MessagesView{Form: form, location: h.Location}

	hosts, err := h.Store.Hostnames(ctx)
	if store.IsUnavailable(err) {
		view.Unavailable = err.Error()
		h.render(w, r, MessagesPage(h.meta(r, "Messages", "messages"), view))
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
	h.render(w, r, MessagesPage(h.meta(r, "Messages", "messages"), view))
}

func (h *handler) detail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.notFound(w, r, "There is no message with this number.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()

	view := DetailView{location: h.Location}
	meta := h.meta(r, "Message", "messages")
	message, err := h.Store.Message(ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.notFound(w, r, fmt.Sprintf("Message #%d does not exist, or retention has deleted it.", id))
		return
	case store.IsUnavailable(err):
		view.Unavailable = err.Error()
	case err != nil:
		h.Logger.Error("message query failed", "id", id, "error", err)
		view.Unavailable = "The message could not be loaded: " + err.Error()
	default:
		view.Message = message
		meta.Title = fmt.Sprintf("Message #%d", id)
		view.JSON, view.HasJSON = formatJSON(message.Text)
		view.Context, err = h.Store.MessageContext(ctx, message, contextSize)
		if err != nil {
			h.Logger.Error("context query failed", "id", id, "error", err)
		}
		h.neighbours(ctx, r.URL.Query(), &view)
		view.Similar, err = h.Store.SimilarCount(ctx, message.Hostname, message.Tag, h.Now().Add(-similarWindow))
		if err != nil {
			h.Logger.Error("similar query failed", "id", id, "error", err)
			view.Similar = -1
		}
	}
	// Messages / #id; the first crumb leads back to the list as the person
	// left it (S-7, L-4).
	back := "/messages"
	if view.ListQuery != "" {
		back = view.ListLink()
	}
	meta.Crumbs = []Crumb{{Label: "Messages", Href: back}, {Label: fmt.Sprintf("#%d", id)}}
	h.render(w, r, DetailPage(meta, view))
}

// neighbours sets the older and newer message of the detail page. Opened
// from the list (filter in the query string), they are the neighbours within
// that filter, found with the keyset query of the list (by id). Otherwise
// they are the neighbours of the same host, taken from the context (by
// reception time), like the context table.
func (h *handler) neighbours(ctx context.Context, query url.Values, view *DetailView) {
	if !hasListFilter(query) {
		if n := len(view.Context.Before); n > 0 {
			view.OlderID = view.Context.Before[n-1].ID
		}
		if len(view.Context.After) > 0 {
			view.NewerID = view.Context.After[0].ID
		}
		return
	}
	form, filter, _ := parseMessagesQuery(query, h.Location)
	view.ListQuery = form.values().Encode()
	now := h.Now()
	for _, step := range []struct {
		cursor store.Cursor
		id     *int64
	}{
		{store.Cursor{Before: view.Message.ID}, &view.OlderID},
		{store.Cursor{After: view.Message.ID}, &view.NewerID},
	} {
		page, err := h.Store.Messages(ctx, filter, step.cursor, 1, now)
		if err != nil {
			// The search text is user input and may contain anything; it is not logged.
			h.Logger.Error("neighbour query failed", "id", view.Message.ID, "error", err)
			continue
		}
		if len(page.Messages) > 0 {
			*step.id = page.Messages[0].ID
		}
	}
}

func (h *handler) notFound(w http.ResponseWriter, r *http.Request, text string) {
	h.renderStatus(w, r, http.StatusNotFound, NotFoundPage(h.meta(r, "Not found", ""), text))
}

func (h *handler) hosts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	hosts, err := h.Store.Hosts(ctx)
	now := h.Now()
	view := newHostsView(hosts, now, h.HostQuietAfter, h.Location)
	switch {
	case store.IsUnavailable(err):
		view.Unavailable = err.Error()
	case err != nil:
		h.Logger.Error("host query failed", "error", err)
		view.Error = "The hosts could not be loaded."
	default:
		// Without the tags the list still works: hosts without tag labels.
		tags, err := h.Store.HostTags(ctx)
		if err != nil {
			h.Logger.Error("host tag query failed", "error", err)
		}
		view.withTags(tags, now)
	}
	view.CanDelete = h.canDeleteHosts()
	h.render(w, r, HostsPage(h.meta(r, "Hosts", "hosts"), view))
}

// canDeleteHosts reports whether the hosts page offers deleting a host: only
// with sign-in (the request needs a session and its CSRF token), a configured
// service and the shared secret of its delete routes.
func (h *handler) canDeleteHosts() bool {
	return h.authEnabled() && h.Service.Configured() && h.ServiceToken != ""
}

// deleteHostResult is the JSON answer of POST /api/delete-host.
type deleteHostResult = service.DeleteHostResponse

// deleteHost handles POST /api/delete-host (form: csrf_token, hostname,
// variant deleteMessages|removeHost): it checks the session's CSRF token and
// forwards the request to the service. Without sign-in, service or token the
// route does not exist (404), like the button on the hosts page.
func (h *handler) deleteHost(w http.ResponseWriter, r *http.Request) {
	if !h.canDeleteHosts() {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	session := sessionFrom(r)
	if session == nil || !session.Authorized {
		writeDeleteResult(w, http.StatusUnauthorized, deleteHostResult{Error: "Sign in again to delete hosts."})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		writeDeleteResult(w, http.StatusBadRequest, deleteHostResult{Error: "Invalid request."})
		return
	}
	if r.PostForm.Get("csrf_token") != session.CSRFToken {
		writeDeleteResult(w, http.StatusForbidden, deleteHostResult{Error: "The page has expired; reload it and try again."})
		return
	}
	hostname := r.PostForm.Get("hostname")
	if hostname == "" {
		writeDeleteResult(w, http.StatusBadRequest, deleteHostResult{Error: "No host given."})
		return
	}
	removeHost := false
	switch r.PostForm.Get("variant") {
	case "deleteMessages":
	case "removeHost":
		removeHost = true
	default:
		writeDeleteResult(w, http.StatusBadRequest, deleteHostResult{Error: "Choose what to delete."})
		return
	}

	resp, err := h.Service.DeleteHostMessages(r.Context(), hostname, h.ServiceToken, removeHost)
	if err != nil {
		h.Logger.Error("host deletion failed", "hostname", hostname, "removeHost", removeHost,
			"user", session.Username, "error", err)
		status := http.StatusBadGateway
		var serviceStatus *service.StatusError
		if errors.As(err, &serviceStatus) && serviceStatus.Code == http.StatusConflict {
			status = http.StatusConflict
		}
		writeDeleteResult(w, status, deleteHostResult{Error: deleteErrorText(err)})
		return
	}
	h.Logger.Info("host deletion started", "hostname", hostname, "removeHost", removeHost, "user", session.Username)
	writeDeleteResult(w, http.StatusAccepted, resp)
}

func (h *handler) hostDeletion(w http.ResponseWriter, r *http.Request) {
	if !h.canDeleteHosts() {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	session := sessionFrom(r)
	if session == nil || !session.Authorized {
		writeDeleteResult(w, http.StatusUnauthorized, deleteHostResult{Error: "Sign in again to view deletions."})
		return
	}
	hostname := r.URL.Query().Get("hostname")
	if hostname == "" {
		writeDeleteResult(w, http.StatusBadRequest, deleteHostResult{Error: "No host given."})
		return
	}
	resp, err := h.Service.HostDeletion(r.Context(), hostname, h.ServiceToken)
	if err != nil {
		h.Logger.Error("host deletion status failed", "hostname", hostname, "error", err)
		writeDeleteResult(w, http.StatusBadGateway, deleteHostResult{Error: deleteErrorText(err)})
		return
	}
	switch resp.State {
	case "none":
		// No deletion of this host since the service started.
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	case "failed":
		// The service's error text (database or file errors, "context
		// canceled") stays in its log, like the other errors of this dialog.
		resp.Error = deletionFailedText
	}
	writeDeleteResult(w, http.StatusOK, resp)
}

func (h *handler) hostDeletions(w http.ResponseWriter, r *http.Request) {
	if !h.canDeleteHosts() {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	session := sessionFrom(r)
	if session == nil || !session.Authorized {
		writeDeleteResult(w, http.StatusUnauthorized, deleteHostResult{Error: "Sign in again to view deletions."})
		return
	}
	jobs, err := h.Service.HostDeletions(r.Context(), h.ServiceToken, r.URL.Query().Get("state"))
	if err != nil {
		h.Logger.Error("host deletion statuses failed", "error", err)
		writeDeleteResult(w, http.StatusBadGateway, deleteHostResult{Error: deleteErrorText(err)})
		return
	}
	for host, job := range jobs {
		if job.State == "failed" {
			job.Error = deletionFailedText
			jobs[host] = job
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(jobs)
}

// deletionFailedText is shown for a deletion job that ended with an error.
const deletionFailedText = "The deletion stopped before it finished (database or file error, or a service restart); see the service log."

// deleteErrorText is the message shown in the dialog for a failed deletion;
// details stay in the log.
func deleteErrorText(err error) string {
	var status *service.StatusError
	if errors.As(err, &status) {
		switch status.Code {
		case http.StatusNotFound:
			return "The service does not know this host, or deleting is disabled there (SERVICE_API_TOKEN)."
		case http.StatusUnauthorized, http.StatusForbidden:
			return "The service rejected the request: SERVICE_API_TOKEN differs between viewer and service."
		case http.StatusConflict:
			return "A deletion of this host is already running."
		}
		return fmt.Sprintf("The service answered %d.", status.Code)
	}
	return "The service could not be reached."
}

func writeDeleteResult(w http.ResponseWriter, status int, result deleteHostResult) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}

func (h *handler) live(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	form, _, _, _ := parseLiveQuery(r.URL.Query())
	view := LiveView{Form: form, MaxRows: liveMaxRows}
	hosts, err := h.Store.Hostnames(ctx)
	switch {
	case store.IsUnavailable(err):
		view.Unavailable = err.Error()
	case err != nil:
		h.Logger.Error("host query failed", "error", err)
	}
	view.Hosts = hosts
	h.render(w, r, LivePage(h.meta(r, "Live", "live"), view))
}

// liveStream sends new messages matching the filter as server-sent events.
// Each event carries one rendered table row and the message id; after a
// reconnect the browser sends the last id (Last-Event-ID) and the stream
// continues from there. The first connection starts with the matching
// messages among the latest liveBackfill messages.
func (h *handler) liveStream(w http.ResponseWriter, r *http.Request) {
	if h.Live == nil {
		http.Error(w, "live view not available", http.StatusServiceUnavailable)
		return
	}
	_, host, severity, text := parseLiveQuery(r.URL.Query())
	filter := live.NewFilter(host, severity, text)

	// Subscribe before reading the backlog: every message is then either in
	// the backlog or in the subscription (duplicates are skipped by id).
	sub, err := h.Live.Subscribe()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	defer h.Live.Unsubscribe(sub)

	// The server's write timeout does not apply to this long-lived response.
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		h.Logger.Warn("cannot clear write deadline", "error", err)
	}
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Accel-Buffering", "no") // nginx: do not buffer the stream
	w.WriteHeader(http.StatusOK)

	ctx := r.Context()
	stream := &eventStream{w: w, rc: rc, ctx: ctx, location: h.Location}
	if err := stream.retry(liveRetry); err != nil {
		return
	}

	// The browser sends Last-Event-ID when it reconnects by itself; a stream
	// the page opens again (back/forward cache, wake-up, Reconnect) passes the
	// last id it received as ?after= (R-2 to R-4).
	lastID := r.Header.Get("Last-Event-ID")
	if lastID == "" {
		lastID = r.URL.Query().Get("after")
	}
	last, backlogErr := h.backlog(ctx, stream, filter, lastID)
	if backlogErr != nil {
		if ctx.Err() == nil {
			h.Logger.Warn("live backlog failed", "error", backlogErr)
		}
		// Not fatal: new messages still arrive through the subscription.
	}
	if err := stream.flush(); err != nil {
		return
	}

	heartbeat := time.NewTicker(liveHeartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if err := stream.comment("ping"); err != nil {
				return
			}
		case batch, ok := <-sub.C:
			if !ok {
				return // broker stopped or the browser fell behind: it reconnects
			}
			for _, message := range batch {
				if message.ID <= last {
					continue
				}
				last = message.ID
				if !filter.Match(message) {
					continue
				}
				if err := stream.message(message); err != nil {
					return
				}
			}
			if err := stream.flush(); err != nil {
				return
			}
		}
	}
}

const (
	// liveBackfill is how far back the first connection of a live view looks.
	liveBackfill = 200
	// liveRetry is the reconnect delay the browser is told (milliseconds).
	liveRetry = 3000
	// liveHeartbeat keeps proxies from closing an idle stream.
	liveHeartbeat = 15 * time.Second
)

// backlog sends the matching messages after lastEventID, or among the latest
// liveBackfill messages on a first connection or after a longer gap. It returns the highest id read.
func (h *handler) backlog(ctx context.Context, stream *eventStream, filter live.Filter, lastEventID string) (int64, error) {
	queryCtx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	latest, err := h.Store.LatestID(queryCtx)
	if err != nil {
		return 0, err
	}
	// Without a last id, or after a gap longer than the backfill (a tablet
	// that slept for hours), the stream starts with the latest messages: the
	// page keeps only data-live-max rows anyway.
	after, err := strconv.ParseInt(lastEventID, 10, 64)
	// An id above the latest (database replaced) starts there too.
	if err != nil || after < 0 || after < latest-liveBackfill || after > latest {
		after = max(latest-liveBackfill, 0)
	}
	last := after
	for range liveBackfill/liveBackfillBatch + 1 {
		messages, err := h.Store.MessagesAfter(queryCtx, last, liveBackfillBatch)
		if err != nil {
			return last, err
		}
		for _, message := range messages {
			last = message.ID
			if filter.Match(message) {
				if err := stream.message(message); err != nil {
					return last, err
				}
			}
		}
		if len(messages) < liveBackfillBatch {
			break
		}
	}
	return last, nil
}

const liveBackfillBatch = 250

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
func securityHeaders(next http.Handler, formAction string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; "+
				"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action "+formAction)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// cacheStatic lets browsers cache static files. URLs with the asset version
// (assetURL) change with every release, so they are cached for a year; other
// URLs, e.g. the fonts referenced by app.css, for an hour.
func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		next.ServeHTTP(w, r)
	})
}

// assetVersion is the release version for release builds (they start with
// the date, e.g. "2026.12.02.1"). Development builds ("dev", "development",
// a branch name) change without a new version, so they use the start time
// instead: every restart loads the static files again.
func assetVersion(version string, start time.Time) string {
	if version != "" && version[0] >= '0' && version[0] <= '9' {
		return version
	}
	return strconv.FormatInt(start.Unix(), 36)
}
