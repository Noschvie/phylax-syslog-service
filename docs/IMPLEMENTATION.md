# Host Deletion Feature Implementation

## Overview
This document describes the implementation of the host deletion feature for the Phylax Syslog Service and Viewer. This feature allows users to delete messages and/or host entries through the web UI, with proper authorization, CSRF protection, and confirmation dialogs.

## Architecture

### Service (Go)
The service provides two DELETE API endpoints for authenticated requests:
- `DELETE /api/hosts/{host}/messages` - Delete messages and log files for a host
- `DELETE /api/hosts/{host}` - Delete messages, log files, and host entry
- `GET /api/hosts/{host}/deletion` - Read the latest deletion job (same authorization); `state: "none"` if none exists (404 only for an unknown route or without token)
- `GET /api/deletions` - Retained jobs keyed by hostname; `state=running` filters to running jobs

DELETE returns **202 Accepted** immediately. A background job owned by the service,
not the HTTP request, performs the deletion; disconnects and proxy timeouts do not
cancel it. A second DELETE of either variant for the same running host returns
**409 Conflict**. The latest result per host stays in memory until another job
for that host or a restart. Shutdown cancels and joins jobs before closing writers.

**Authorization**: Both routes require `SERVICE_API_TOKEN` (Bearer token in Authorization header). Without the token configured, the endpoints return 404.

**Key Implementation Files**:
- `../service/internal/config/config.go` - Added `ServiceAPIToken` configuration
- `../service/internal/httpapi/server.go` - Added delete endpoint handlers and routing
- `../service/internal/database/writer.go` - Added `DeleteHostMessages()` for database cleanup
- `../service/internal/writer/file_writer.go` - Added `DeleteHostFiles()` for log file cleanup
- `../service/cmd/phylax-syslog-service/main.go` - Pass fileWriter and dbWriter to HTTP server

**Database Deletion**:
- Uses batched deletion (5,000 rows per batch) to avoid blocking ingest
- Optionally deletes the host entry from the `hosts` table
- Triggers automatically clean up `message_stats_hourly` via DELETE triggers
- `message_stats_history` is kept for *Delete messages*; *Remove host* deletes the host's rows in batches, the last ones in one transaction with the `hosts` entry
- Runs `PRAGMA incremental_vacuum` after successful deletion
- Counts committed batches in `DBRowsDeleted`, including on failure or shutdown;
  a delete trigger updates `hosts.message_count` atomically for both host deletion
  and database retention

**File Deletion**:
- Closes and flushes the HostLogger before deletion
- Deletes current log file and all rotated/compressed files matching patterns:
  - `{hostname}.log`
  - `{hostname}.{date}.log`
  - `{hostname}.{date}.{n}.log`
  - `.zip` archives of the above
- Uses glob pattern matching with safety checks against path traversal
- Prevents deletion of files outside `SYSLOG_LOG_DIR`

**Response**: DELETE returns the initial `running` status; GET returns `running`,
`done` or `failed`, with committed-batch progress. Example completed job:
```json
{
  "state": "done",
  "variant": "removeHost",
  "startedAt": "2026-12-08T10:00:00Z",
  "deletedMessages": 1000,
  "deletedFiles": 5,
  "deletedHistoryRows": 120,
  "durationMs": 234
}
```

Failed jobs additionally include `error` and retain all counts already deleted.
A *Remove host* job of a host that sent new messages during the deletion ends
with `"hostEntryKept": true`: the entry stays for these messages, with
`first_seen` set to the oldest of them.
Every job logs `Host deletion started` (info) and then either `Deleted host messages`
(info) or `Host deletion failed` (error), with duration and counts. In between it
logs `Host deletion progress` (info) at most every 30 seconds.

### Viewer (Go)
The viewer forwards delete requests to the service with proper authorization and CSRF protection.

**Authorization Flow**:
1. Deleting is offered only with sign-in (`OIDC_ISSUER_URL`), a configured service (`SYSLOG_SERVICE_URL`) and `SERVICE_API_TOKEN` in the viewer; otherwise the button and dialog are not rendered and `POST /api/delete-host` answers 404 (#132)
2. User must be signed in with the `syslog-viewer` client role
3. POST request includes CSRF token from session
4. Viewer validates session and CSRF token
5. Viewer forwards request to service with `SERVICE_API_TOKEN`; the hostname is path-escaped

The POST answer is 202 with the initial job status. `GET /api/host-deletion?hostname=…`
proxies status with the session's authorization (204 for the service's
`state: "none"`). For a failed job it replaces the service's `error` with a fixed
text; the details stay in the service log. `GET /api/host-deletions` proxies
the hostname-keyed collection with the same session requirement and error
redaction. The hosts page requests `?state=running` once per discovery and
polls the individual status only for running jobs on the page. These routes use
the service client's short timeout; there is no long-running viewer request.
Service errors are answered with 502 and a short explanation (404: unknown host
or token missing in the service, 401/403: tokens differ); conflicts remain 409
with "A deletion of this host is already running."

**Key Implementation Files**:
- `../viewer/internal/service/client.go` - Added `DeleteHostMessages()` method
- `../viewer/internal/web/web.go` - Added `deleteHost()` handler route
- `../viewer/internal/web/views.go` - Handler methods for form processing

**Endpoint**: `POST /api/delete-host`
**Parameters**:
- `csrf_token` - Session CSRF token
- `hostname` - Hostname to delete
- `variant` - `deleteMessages` or `removeHost`

### UI (TypeScript/HTML)

**Hosts Table**:
- Added delete button (trash icon) in each host row
- Button has minimum 44px touch target for accessibility
- Uses SVG icon for consistent styling

**Delete Dialog**:
- Modal confirmation dialog with:
  - Display of hostname, device name, message count, and timestamps
  - Radio choice between "Delete messages" and "Remove host completely" (preselected)
  - Warning about irreversible action and disk file deletion
  - Delete button
  
**Accessibility**:
- Focus trap in dialog
- Escape key closes dialog
- Warning text linked via `aria-describedby`
- Proper ARIA labels on all controls

**JavaScript Handler** (in `../viewer/internal/web/static/app.js`, #132):
- One delegated click handler on `document`, so the buttons work after the boosted navigation of the sidebar (`hx-boost`) and after the list was swapped
- Fills the server-rendered dialog from the button's `data-*` attributes and opens it
- Preselects *Remove host completely*; no hostname confirmation field (#132 follow-up)
- Sends the form via fetch (form `action` already contains `BASE_PATH`)
- Shows `Deleting… n messages` and polls every 1.5 seconds until done or failed
- On 409 (the same host is already being deleted, e.g. from another tab) follows
  that job instead of showing an error
- Closing the dialog does not stop the job; the host cell shows a second line
  `deleting… n messages` (not the actions column, which is only as wide as the
  delete button), including after a page reload, and the dialog can be reopened
  to view progress; the host cell sorts by its `data-sort` hostname, so the line
  does not change the order
- Shows a toast with the deleted messages, files and history rows; with
  `hostEntryKept` it adds that the host sent new messages and stays in the list
- Reloads the hosts page content via htmx instead of a full page reload
- Shows errors inside the dialog
- Refreshes the list on failure as well, preserving the partial result in the
  dialog until it is closed

**Styling** (`../viewer/internal/web/static/app.css`):
- Dialog styled with design system tokens
- Delete button with hover states
- Warning box with accent color
- Form controls properly spaced and sized
- Responsive layout

**Template Updates**:
- `../viewer/internal/web/hosts.templ` - Delete button column and the dialog, only when `HostsView.CanDelete`
- `../viewer/internal/web/delete_host.templ` - Dialog component (form action via `appURL`, CSRF token from the page meta, no inline script)

## Configuration

### Environment Variables
- `SERVICE_API_TOKEN` - Shared secret for delete endpoints (empty = disabled)
- `SYSLOG_LOG_DIR` - Directory containing log files (used for path safety)

### No New Roles
Every user with the `syslog-viewer` client role can delete hosts. Access control is not based on additional roles.

## Testing Strategy

### Service Tests
File: `../service/internal/httpapi/delete_test.go`

Tests cover:
- Missing/wrong bearer token (401, 403)
- DELETE disabled when token not configured (404)
- Response structure validation
- Both endpoint variants (messages-only and full delete)

Additional test cases needed (manual or separate file):
- Batched deletion while messages arrive
- File deletion and HostLogger recreation
- Path traversal attempts
- Concurrent requests (409 handling)

### Viewer Tests
File: `../viewer/internal/service/client_test.go` (if exists, or create)

Tests cover:
- Service client error handling
- Response unmarshaling
- Token forwarding in Authorization header

Browser/End-to-End Tests (Playwright):
- Delete flow on desktop and tablet portrait
- Confirm button disabled/enabled states
- Form submission and reload
- Error handling and recovery

## Security Considerations

1. **Token-Based Authentication**: Service uses bearer token, not API keys in URL
2. **CSRF Protection**: Viewer validates CSRF token before forwarding
3. **Path Traversal Prevention**: 
   - Hostname sanitization via `SanitizeName()`
   - Glob pattern matching with prefix checks
   - Only files in `SYSLOG_LOG_DIR` are touched
4. **Same-Origin Check**: Form submission via POST with token
5. **Role-Based Access**: Viewer checks session authorization
6. **Input Validation**: Hostname confirmed in UI before processing

## Logging

**Service**: Logs `Host deletion started` (info), `Host deletion progress` (info, at most every 30 s while the job runs), then `Deleted host messages` (info) or `Host deletion failed` (error), with:
- `hostname`
- `variant` (`deleteMessages` or `removeHost`)
- `deleted` (messages), `deletedFiles`, `deletedHistoryRows`
- `durationMs`
- `state` and `error` on completion

**Viewer**: Logs job starts with username; final counts are logged by the service.

## Future Enhancements

Out of scope for this implementation:
1. Blocking/ignoring hosts (use firewall instead)
2. Bulk deletion of multiple hosts
3. Time-range or severity-based filtering
4. Undo functionality

Possible improvements:
1. Rate limiting on delete endpoints
2. Soft deletes with recovery window
3. Audit trail with change history
4. Webhooks for external systems

## Deployment Notes

1. Set `SERVICE_API_TOKEN` in `.env` (e.g. `openssl rand -hex 32`); `docker-compose.yml` and `docker-compose_dev.yml` pass it to both containers
2. Set `HEALTH_HOST=0.0.0.0` so the viewer reaches the service, and enable sign-in in the viewer
3. Consider rotating token periodically
4. Monitor delete operation durations via metrics
5. Test delete flow in staging before production deployment
