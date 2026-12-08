// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/auth/authtest"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
)

// deleteRequest is a request the fake service received.
type deleteRequest struct {
	Method, Path, Authorization string
}

// fakeDeleteService answers the service's delete routes with status and
// records the requests.
func fakeDeleteService(t *testing.T, status int) (*service.Client, func() []deleteRequest) {
	t.Helper()
	var mu sync.Mutex
	var requests []deleteRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, deleteRequest{r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization")})
		mu.Unlock()
		if status != http.StatusOK {
			http.Error(w, "nope", status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		state := "done"
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusAccepted)
			state = "running"
		}
		_ = json.NewEncoder(w).Encode(service.DeleteHostResponse{State: state, Variant: "removeHost", DeletedMessages: 12, DeletedFiles: 3, DeletedHistoryRows: 5, DurationMs: 7})
	}))
	t.Cleanup(srv.Close)
	return service.New(srv.URL), func() []deleteRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]deleteRequest(nil), requests...)
	}
}

var csrfPattern = regexp.MustCompile(`name="csrf_token" value="([^"]+)"`)

// signedInHostsPage signs in and returns the hosts page and the CSRF token.
func signedInHostsPage(t *testing.T, viewer *httptest.Server, basePath string, provider *authtest.Provider, client *http.Client) (int, string, string) {
	t.Helper()
	signInAt(t, client, viewer.URL+basePath, provider, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}, "/hosts")
	resp, body := fetch(t, client, http.MethodGet, viewer.URL+basePath+"/hosts", nil, nil)
	token := ""
	if m := csrfPattern.FindStringSubmatch(body); m != nil {
		token = m[1]
	}
	return resp.StatusCode, body, token
}

func TestDeleteHostHiddenWithoutSignIn(t *testing.T) {
	svc, requests := fakeDeleteService(t, http.StatusOK)
	h := NewHandler(Dependencies{
		Store:        fixtureStore(t),
		Service:      svc,
		ServiceToken: "s3cret",
		Version:      "test",
		Now:          func() time.Time { return fixtureNow },
	})
	_, body := get(t, h, "/hosts")
	if strings.Contains(body, "delete-host-btn") || strings.Contains(body, "delete-host-dialog") || strings.Contains(body, "ACTIONS") {
		t.Error("delete button or dialog shown without sign-in")
	}
	req := httptest.NewRequest(http.MethodPost, "/api/delete-host", strings.NewReader("hostname=nas&variant=deleteMessages"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("POST without sign-in: status %d, want 404", rec.Code)
	}
	if len(requests()) != 0 {
		t.Error("request forwarded to the service without sign-in")
	}
}

func TestDeleteHostHiddenWithoutServiceOrToken(t *testing.T) {
	svc, _ := fakeDeleteService(t, http.StatusOK)
	for name, adjust := range map[string]func(*Dependencies){
		"no token":   func(d *Dependencies) { d.Service = svc },
		"no service": func(d *Dependencies) { d.ServiceToken = "s3cret" },
	} {
		t.Run(name, func(t *testing.T) {
			viewer, provider := authServerWith(t, "", adjust)
			client := browser(t)
			status, body, token := signedInHostsPage(t, viewer, "", provider, client)
			if status != http.StatusOK {
				t.Fatalf("hosts page: status %d", status)
			}
			if strings.Contains(body, "delete-host-btn") || strings.Contains(body, "delete-host-dialog") {
				t.Error("delete button or dialog shown")
			}
			form := url.Values{"csrf_token": {token}, "hostname": {"nas"}, "variant": {"deleteMessages"}}
			if resp, _ := fetch(t, client, http.MethodPost, viewer.URL+"/api/delete-host", form, nil); resp.StatusCode != http.StatusNotFound {
				t.Errorf("POST: status %d, want 404", resp.StatusCode)
			}
		})
	}
}

func TestDeleteHostDialogAndForwarding(t *testing.T) {
	for _, basePath := range []string{"", "/syslog"} {
		t.Run("base path "+basePath, func(t *testing.T) {
			svc, requests := fakeDeleteService(t, http.StatusOK)
			viewer, provider := authServerWith(t, basePath, func(d *Dependencies) {
				d.Service = svc
				d.ServiceToken = "s3cret"
			})
			client := browser(t)
			status, body, token := signedInHostsPage(t, viewer, basePath, provider, client)
			if status != http.StatusOK {
				t.Fatalf("hosts page: status %d", status)
			}
			assertContains(t, body,
				`class="delete-host-btn" data-hostname="nas"`,
				`<dialog id="delete-host-dialog"`,
				`action="`+basePath+`/api/delete-host"`,
				`data-discovery-url="`+basePath+`/api/host-deletions"`,
				`value="deleteMessages"`, `value="removeHost" checked`,
			)
			if token == "" {
				t.Fatal("no CSRF token on the page")
			}
			if strings.Contains(body, "delete-host.js") || strings.Contains(body, "<script>") {
				t.Error("separate or inline script on the hosts page")
			}

			post := func(form url.Values) (*http.Response, deleteHostResult) {
				resp, raw := fetch(t, client, http.MethodPost, viewer.URL+basePath+"/api/delete-host", form, nil)
				var result deleteHostResult
				if err := json.Unmarshal([]byte(raw), &result); err != nil {
					t.Fatalf("answer is not JSON: %q", raw)
				}
				return resp, result
			}

			// Wrong CSRF token: rejected before the service is asked.
			if resp, result := post(url.Values{"csrf_token": {"forged"}, "hostname": {"nas"}, "variant": {"deleteMessages"}}); resp.StatusCode != http.StatusForbidden || result.Error == "" {
				t.Errorf("forged token: status %d, %+v", resp.StatusCode, result)
			}
			// Unknown variant.
			if resp, _ := post(url.Values{"csrf_token": {token}, "hostname": {"nas"}, "variant": {"all"}}); resp.StatusCode != http.StatusBadRequest {
				t.Errorf("unknown variant: status %d", resp.StatusCode)
			}
			if n := len(requests()); n != 0 {
				t.Fatalf("%d requests forwarded before a valid form", n)
			}

			resp, result := post(url.Values{"csrf_token": {token}, "hostname": {"nas"}, "variant": {"deleteMessages"}})
			if resp.StatusCode != http.StatusAccepted || result.State != "running" || result.DeletedMessages != 12 || result.DeletedFiles != 3 || result.Error != "" {
				t.Errorf("delete messages: status %d, %+v", resp.StatusCode, result)
			}
			resp, _ = post(url.Values{"csrf_token": {token}, "hostname": {"tasmota 1/2"}, "variant": {"removeHost"}})
			if resp.StatusCode != http.StatusAccepted {
				t.Errorf("remove host: status %d", resp.StatusCode)
			}
			want := []deleteRequest{
				{http.MethodDelete, "/api/hosts/nas/messages", "Bearer s3cret"},
				{http.MethodDelete, "/api/hosts/tasmota%201%2F2", "Bearer s3cret"},
			}
			got := requests()
			if len(got) != len(want) {
				t.Fatalf("service requests = %+v", got)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("request %d = %+v, want %+v", i, got[i], want[i])
				}
			}
			resp, raw := fetch(t, client, http.MethodGet, viewer.URL+basePath+"/api/host-deletion?hostname=tasmota+1%2F2", nil, nil)
			var progress deleteHostResult
			if err := json.Unmarshal([]byte(raw), &progress); err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusOK || progress.State != "done" || progress.DeletedHistoryRows != 5 {
				t.Fatalf("status proxy: %d %+v", resp.StatusCode, progress)
			}
			got = requests()
			last := got[len(got)-1]
			if last.Method != http.MethodGet || last.Path != "/api/hosts/tasmota%201%2F2/deletion" || last.Authorization != "Bearer "+"s3cret" {
				t.Fatalf("status request: %+v", last)
			}
		})
	}
}

func TestHostDeletionsProxy(t *testing.T) {
	for _, basePath := range []string{"", "/syslog"} {
		t.Run("base path "+basePath, func(t *testing.T) {
			var mu sync.Mutex
			var requests []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization"))
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]service.DeleteHostResponse{
					"nas":   {State: "running", DeletedMessages: 42},
					"other": {State: "failed", Error: "private disk error"},
				})
			}))
			defer srv.Close()
			viewer, provider := authServerWith(t, basePath, func(d *Dependencies) {
				d.Service = service.New(srv.URL)
				d.ServiceToken = "s3cret"
			})
			client := browser(t)
			resp, _ := fetch(t, client, http.MethodGet, viewer.URL+basePath+"/api/host-deletions", nil, nil)
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("without session: %d", resp.StatusCode)
			}
			mu.Lock()
			n := len(requests)
			mu.Unlock()
			if n != 0 {
				t.Fatal("unauthenticated request reached service")
			}
			signedInHostsPage(t, viewer, basePath, provider, client)
			for _, query := range []string{"", "?state=running"} {
				resp, raw := fetch(t, client, http.MethodGet, viewer.URL+basePath+"/api/host-deletions"+query, nil, nil)
				var jobs map[string]deleteHostResult
				if err := json.Unmarshal([]byte(raw), &jobs); err != nil {
					t.Fatal(err)
				}
				if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" || jobs["nas"].DeletedMessages != 42 || jobs["other"].Error != deletionFailedText {
					t.Fatalf("proxy: %d %s", resp.StatusCode, raw)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			want := []string{"GET /api/deletions Bearer " + "s3cret", "GET /api/deletions?state=running Bearer " + "s3cret"}
			if strings.Join(requests, "\n") != strings.Join(want, "\n") {
				t.Fatalf("requests: %v", requests)
			}
		})
	}
}

func TestHostDeletionsProxyServiceError(t *testing.T) {
	svc, _ := fakeDeleteService(t, http.StatusForbidden)
	viewer, provider := authServerWith(t, "", func(d *Dependencies) {
		d.Service = svc
		d.ServiceToken = "s3cret"
	})
	client := browser(t)
	signedInHostsPage(t, viewer, "", provider, client)
	resp, raw := fetch(t, client, http.MethodGet, viewer.URL+"/api/host-deletions?state=running", nil, nil)
	var result deleteHostResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(result.Error, "differs") {
		t.Fatalf("service error: %d %s", resp.StatusCode, raw)
	}
}

func TestDeleteHostServiceErrors(t *testing.T) {
	for status, want := range map[int]string{
		http.StatusNotFound:     "SERVICE_API_TOKEN",
		http.StatusUnauthorized: "differs",
		http.StatusConflict:     "already running",
		http.StatusTeapot:       "418",
	} {
		svc, _ := fakeDeleteService(t, status)
		viewer, provider := authServerWith(t, "", func(d *Dependencies) {
			d.Service = svc
			d.ServiceToken = "s3cret"
		})
		client := browser(t)
		_, _, token := signedInHostsPage(t, viewer, "", provider, client)
		resp, raw := fetch(t, client, http.MethodPost, viewer.URL+"/api/delete-host",
			url.Values{"csrf_token": {token}, "hostname": {"nas"}, "variant": {"removeHost"}}, nil)
		var result deleteHostResult
		_ = json.Unmarshal([]byte(raw), &result)
		wantStatus := http.StatusBadGateway
		if status == http.StatusConflict {
			wantStatus = http.StatusConflict
		}

		if resp.StatusCode != wantStatus || !strings.Contains(result.Error, want) {
			t.Errorf("service %d: status %d, error %q", status, resp.StatusCode, result.Error)
		}
	}
}

func TestHostDeletionStatusResults(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		state  string
	}{
		"failed job":            {http.StatusOK, "failed"},
		"no job":                {http.StatusOK, "none"},
		"deleting disabled":     {http.StatusNotFound, ""},
		"service not available": {http.StatusServiceUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(service.DeleteHostResponse{
					State: tc.state, Variant: "removeHost", DeletedMessages: 5000,
					DeletedHistoryRows: 100, Error: "context canceled",
				})
			}))
			defer srv.Close()
			viewer, provider := authServerWith(t, "", func(d *Dependencies) {
				d.Service = service.New(srv.URL)
				d.ServiceToken = "s3cret"
			})
			client := browser(t)
			signedInHostsPage(t, viewer, "", provider, client)
			resp, raw := fetch(t, client, http.MethodGet, viewer.URL+"/api/host-deletion?hostname=nas", nil, nil)
			if tc.state == "none" {
				if resp.StatusCode != http.StatusNoContent || raw != "" {
					t.Fatalf("no job: %d %q", resp.StatusCode, raw)
				}
				return
			}
			var result deleteHostResult
			if err := json.Unmarshal([]byte(raw), &result); err != nil {
				t.Fatal(err)
			}
			if tc.state == "failed" {
				if resp.StatusCode != http.StatusOK || result.State != "failed" || result.DeletedMessages != 5000 || result.DeletedHistoryRows != 100 {
					t.Fatalf("failed job lost partial result: %d %+v", resp.StatusCode, result)
				}
				if result.Error != deletionFailedText {
					t.Fatalf("service error text passed to the browser: %q", result.Error)
				}
			} else if resp.StatusCode != http.StatusBadGateway || result.Error == "" {
				t.Fatalf("service error: %d %+v", resp.StatusCode, result)
			}
		})
	}
}
