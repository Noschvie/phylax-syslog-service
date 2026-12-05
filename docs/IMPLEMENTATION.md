# Host Deletion Feature Implementation

## Overview
This document describes the implementation of the host deletion feature for the Phylax Syslog Service and Viewer. This feature allows users to delete messages and/or host entries through the web UI, with proper authorization, CSRF protection, and confirmation dialogs.

## Architecture

### Service (Go)
The service provides two DELETE API endpoints for authenticated requests:
- `DELETE /api/hosts/{host}/messages` - Delete messages and log files for a host
- `DELETE /api/hosts/{host}` - Delete messages, log files, and host entry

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

**File Deletion**:
- Closes and flushes the HostLogger before deletion
- Deletes current log file and all rotated/compressed files matching patterns:
  - `{hostname}.log`
  - `{hostname}.{date}.log`
  - `{hostname}.{date}.{n}.log`
  - `.zip` archives of the above
- Uses glob pattern matching with safety checks against path traversal
- Prevents deletion of files outside `SYSLOG_LOG_DIR`

**Response**: Returns JSON with:
```json
{
  "deletedMessages": 1000,
  "deletedFiles": 5,
  "deletedHistoryRows": 120,
  "durationMs": 234
}
```

### Viewer (Go)
The viewer forwards delete requests to the service with proper authorization and CSRF protection.

**Authorization Flow**:
1. Deleting is offered only with sign-in (`OIDC_ISSUER_URL`), a configured service (`SYSLOG_SERVICE_URL`) and `SERVICE_API_TOKEN` in the viewer; otherwise the button and dialog are not rendered and `POST /api/delete-host` answers 404 (#132)
2. User must be signed in with the `syslog-viewer` client role
3. POST request includes CSRF token from session
4. Viewer validates session and CSRF token
5. Viewer forwards request to service with `SERVICE_API_TOKEN`; the hostname is path-escaped

The answer is JSON (`deletedMessages`, `deletedFiles`, `deletedHistoryRows`, `durationMs`, or `error` with a message for the dialog). Service errors are answered with 502 and a short explanation (404: unknown host or token missing in the service, 401/403: tokens differ, 409: deletion already running).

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
  - Radio choice between "Delete messages" and "Remove host completely"
  - Warning about irreversible action and disk file deletion
  - Hostname confirmation input field
  - Delete button (disabled until hostname matches exactly)
  
**Accessibility**:
- Focus trap in dialog
- Escape key closes dialog
- Warning text linked via `aria-describedby`
- Delete button disabled until confirmation text matches
- Proper ARIA labels on all controls

**JavaScript Handler** (in `../viewer/internal/web/static/app.js`, #132):
- One delegated click handler on `document`, so the buttons work after the boosted navigation of the sidebar (`hx-boost`) and after the list was swapped
- Fills the server-rendered dialog from the button's `data-*` attributes and opens it
- Enables the Delete button only when the typed hostname matches
- Sends the form via fetch (form `action` already contains `BASE_PATH`)
- Shows a toast with the deleted messages, files and history rows
- Reloads the hosts page content via htmx instead of a full page reload
- Shows errors inside the dialog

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

**Service**: Logs one line per delete operation with:
- `hostname`
- `variant` (deleteMessages or deleteHostEntry)
- `deleted` count (messages and files)
- `durationMs`
- `user` (passed by viewer, stored in audit log - requires SERVICE_LOG_FILE)

**Viewer**: Logs delete operations with username and results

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
