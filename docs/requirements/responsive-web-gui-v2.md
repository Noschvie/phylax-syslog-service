# Syslog Service – Responsive Web GUI Requirements

**Version:** 2.0  
**Status:** Proposed  
**Scope:** Desktop and iPad UI/UX Optimization  
**Reference:** TasmoFleet UI/UX Principles

---

# 1. Objective

Optimize the existing Syslog Service Web GUI for desktop and iPad devices.

Use established UI/UX principles from the TasmoFleet project as a reference for consistency, usability and maintainability.

The objective is to provide a modern, responsive and touch-friendly interface without changing existing backend functionality.

This is an incremental UI improvement, not a complete redesign.

Existing APIs, logging behavior, data structures and backend interfaces must remain unchanged.

# 2. Design Principles

Adopt the following principles inspired by TasmoFleet:

- Consistent visual language across all pages.
- Reusable UI components.
- Clear visual hierarchy.
- Consistent status indicators and badges.
- Light and dark theme support.
- Responsive layouts.
- Touch-friendly interactions.
- Accessible color contrast.
- Clear feedback for user actions.
- Separation of UI and backend responsibilities.
- Avoid unnecessary frontend complexity.

# 3. Target Devices and Viewports

Support the following reference viewports:

| Device | Reference Viewport |
|---|---|
| Desktop | 1920 × 1080 |
| Laptop | 1366 × 768 |
| iPad Landscape | 1180 × 820 |
| iPad Portrait | 820 × 1180 |

Use responsive breakpoints based on available viewport width, not device detection.

The interface must also work at intermediate resolutions.

# 4. Desktop Layout

Optimize the desktop interface for efficient operation and high information density.

Requirements:

- Efficient use of available screen space.
- Structured and consistent navigation.
- Multi-column layouts where appropriate.
- Persistent access to important filters and controls.
- Log viewer receives maximum available space.
- Clear distinction between navigation, status information and application content.
- Avoid unnecessary scrolling.
- Support keyboard and mouse interactions.

# 5. iPad Layout

Provide a dedicated tablet-optimized layout.

Requirements:

- Support portrait and landscape orientation.
- Touch-friendly navigation.
- Minimum recommended touch target: 44 × 44 CSS pixels.
- No hover-dependent interactions.
- Adapt tables and log entries to available width.
- Use expandable log details where appropriate.
- Avoid horizontal scrolling wherever possible.
- Ensure readable typography and sufficient spacing.
- Support native touch scrolling.
- Prevent accidental activation of destructive actions.

The iPad interface must not simply be a scaled-down desktop interface.

# 6. Navigation and Page Structure

Adopt consistent navigation principles from TasmoFleet.

Requirements:

- Consistent navigation across all pages.
- Clear distinction between primary and secondary actions.
- Responsive navigation suitable for tablet operation.
- Keep important system information accessible.
- Preserve navigation state when switching between views.
- Clearly indicate the currently selected page.
- Avoid unnecessarily deep navigation structures.

# 7. Log Viewer

The log viewer is the primary application component.

General requirements:

- Clear distinction between:
  - Timestamp
  - Hostname
  - Application / Process
  - Severity
  - Message
- Consistent severity indicators.
- Efficient text search and filtering.
- Filtering by severity, hostname and application.
- Expandable details for long messages.
- Monospace formatting for log messages.
- Efficient handling of large log volumes.
- Preserve active filters during live updates.
- Configurable auto-scroll behavior.
- Pause and resume live updates.
- Clear indication of current live/pause state.

## 7.1 Desktop Presentation

- Dense table-oriented presentation.
- Configurable column widths where appropriate.
- Efficient access to filters.
- Maximum available space for log messages.
- Support sorting where meaningful.

## 7.2 iPad Presentation

- Optimized log rows or expandable cards.
- Important information remains visible.
- Full message details accessible with touch.
- Avoid excessive information density.
- Keep filtering accessible without permanently consuming valuable screen space.

# 8. Real-time Updates

Retain the existing real-time architecture.

If Server-Sent Events (SSE) are already implemented, continue using them.

Requirements:

- Automatic arrival of new log entries.
- No full page reload.
- Preserve current filter settings.
- Preserve scroll position.
- Automatic reconnection after connection loss.
- Visible connection status.
- Recover gracefully after iPad sleep or browser suspension.
- Avoid duplicate log entries after reconnection.
- Allow users to pause and resume live updates.
- Clearly distinguish live data from paused data.

Do not reload the complete log table for every new event.

# 9. Visual Components and Consistency

Create or reuse consistent UI components for:

- Severity badges.
- Connection status indicators.
- Filter controls.
- Search fields.
- Action buttons.
- Confirmation dialogs.
- Notifications and error messages.
- Empty states.
- Loading states.

## 9.1 Syslog Severity Indicators

Use consistent visual indicators for all standard Syslog severity levels:

| Severity | Level |
|---|---:|
| Emergency | 0 |
| Alert | 1 |
| Critical | 2 |
| Error | 3 |
| Warning | 4 |
| Notice | 5 |
| Informational | 6 |
| Debug | 7 |

Severity colors must remain consistent throughout the application.

Color must never be the only way to communicate severity.
Always include a readable text label or equivalent indicator.

# 10. Themes and Accessibility

Adopt consistent theme principles.

Requirements:

- Support light and dark themes.
- Consistent typography and spacing.
- WCAG 2.1 AA contrast as the target.
- Minimum 4.5:1 contrast for normal text.
- Visible keyboard focus.
- Touch-friendly controls.
- No hover-only information.
- Do not use reduced opacity in a way that makes important text unreadable.
- Respect system theme preferences where appropriate.
- Persist the user's selected theme.

# 11. Reverse Proxy Compatibility

The application must support deployment behind a reverse proxy such as Nginx Proxy Manager (NPM).

Requirements:

- Configurable application Base Path.
- No hardcoded absolute application URLs.
- Correct URL generation for CSS, JavaScript and images.
- Correct API endpoint resolution.
- Correct SSE endpoint resolution.
- Support deployment under a subpath.
- Correct handling of forwarded HTTPS information.

Example deployment:

https://server.example.com/syslog/

All application resources and endpoints must work correctly under this prefix.

# 12. Performance and Scalability

Requirements:

- Efficient rendering of large log datasets.
- Avoid unnecessary DOM updates.
- Use pagination or virtual scrolling where appropriate.
- Avoid excessive browser memory consumption.
- Do not reload the complete log table for every new event.
- Keep desktop and iPad scrolling smooth.
- Avoid unnecessary frontend dependencies.
- Handle bursts of incoming log messages efficiently.

# 13. Technical Constraints

- Preserve the existing frontend technology stack.
- Preserve existing backend interfaces and API contracts.
- Do not introduce a new frontend framework without technical justification.
- Reuse existing components where possible.
- Keep UI and backend responsibilities separated.
- Avoid unnecessary dependencies.
- Do not change the logging protocol or UDP ingestion logic.
- Do not introduce changes to the database schema as part of this UI optimization.

## 13.1 Frontend Architecture

Prefer a maintainable structure with clearly separated responsibilities.

Where appropriate, organize styles into reusable modules:

- colors.css – Colors and severity colors.
- components.css – Buttons, badges, tables and dialogs.
- layout.css – Navigation and page layouts.
- themes.css – Light and dark themes.
- responsive.css – Breakpoints and tablet adaptations.

These are architectural recommendations, not mandatory file names. Adapt them to the existing project structure.

## 13.2 TasmoFleet Technology Reference

Use the following TasmoFleet principles where compatible with the existing Syslog implementation:

- Server-rendered HTML where appropriate.
- HTMX for lightweight dynamic interactions.
- SSE for real-time updates.
- Reusable templates and UI components.
- Separation of handlers and service interfaces.
- Configurable Base Path support.

Do not migrate the Syslog frontend to another technology merely to achieve visual consistency.

# 14. Testing

Use Playwright for browser-based validation where available.

Test the following reference viewports:

- Desktop: 1920 × 1080
- Laptop: 1366 × 768
- iPad Landscape: 1180 × 820
- iPad Portrait: 820 × 1180

Test scenarios:

- Navigation.
- Filtering and searching.
- Live log updates.
- Pause and resume.
- Connection loss and reconnection.
- Large log volumes.
- Long log messages.
- Theme switching.
- Touch interactions.
- Keyboard navigation.
- Reverse proxy Base Path.
- Browser suspension and resume on iPad.

Generate screenshots for all reference viewports and review the results for layout problems.

Verify that no existing functionality is broken.

# 15. Implementation Workflow

## Phase 1 – Analysis

- Inspect the existing frontend architecture.
- Identify all pages and UI components.
- Evaluate existing responsive behavior.
- Identify problems affecting desktop usability.
- Identify problems affecting iPad usability.
- Compare the existing implementation with the TasmoFleet design principles.
- Identify reusable components.

Deliverable: UI analysis and improvement proposal.

## Phase 2 – Design

- Propose desktop and iPad layouts.
- Define reusable UI components.
- Define responsive breakpoints.
- Define navigation behavior.
- Define log viewer adaptations.
- Define theme and severity color handling.

Present screenshots or mockups before implementation.

Deliverable: Approved responsive UI concept.

## Phase 3 – Implementation

- Implement shared UI improvements.
- Optimize desktop layout.
- Optimize iPad layout.
- Implement or improve responsive navigation.
- Improve log viewer usability.
- Improve accessibility and themes.
- Preserve existing functionality.

Deliverable: Implemented responsive Web GUI.

## Phase 4 – Validation

- Run automated browser tests.
- Generate screenshots for all reference viewports.
- Fix layout and interaction problems.
- Verify backend compatibility.
- Verify reverse proxy compatibility.
- Check browser console for new errors.

Deliverable: Tested and documented implementation.

# 16. Acceptance Criteria

The implementation is complete when:

- Desktop and iPad layouts are fully usable.
- Both iPad orientations work correctly.
- No essential content is clipped.
- No unnecessary horizontal scrolling exists.
- All controls are touch-friendly.
- Live updates work reliably.
- Connection recovery works correctly.
- Filters remain functional during live updates.
- Themes are consistent.
- Severity indicators are clearly distinguishable.
- Reverse proxy Base Path works.
- Existing functionality remains intact.
- No new browser console errors are introduced.
- Playwright validation has been completed.

# 17. AI Implementation Instructions

Before changing any code:

1. Analyze the existing implementation.
2. Identify the current frontend framework and architecture.
3. Identify existing reusable components.
4. Identify existing real-time communication mechanisms.
5. Identify current reverse proxy and Base Path handling.
6. Compare the implementation with these requirements.

Do not assume that TasmoFleet's technology stack is identical to the Syslog Service.

Do not introduce unnecessary architectural changes.

Present the analysis and proposed implementation strategy before making significant modifications.

After approval, implement the improvements incrementally.

Keep changes focused on the Web GUI.

Preserve all existing backend functionality, APIs, database structures and logging behavior.

The final result must be production-ready.
