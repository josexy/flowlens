# Proposal

## Why

The HTTP Request Editor sends literal UTF-8 query bytes when a URL contains Chinese or other non-ASCII parameter names or values. Local HTTP/1.1 and HTTP/2 servers receive those bytes unchanged; capture accurately shows the same unencoded query. Encode these characters at the send boundary instead of changing capture display.

## What Changes

- Percent-encode non-ASCII UTF-8 query bytes before constructing the outgoing request and its generated headers.
- Apply the same conversion to followed redirects, including HTTP/2 fingerprint requests.
- Preserve ASCII query text exactly: existing escapes and their casing, order, duplicates, empty segments and values, bare flags, plus signs, and separators.
- Normalize after request hooks, keeping hook matching, hook inputs, editor drafts, and saved URLs unchanged.
- Add local wire-level regression tests and document the sending behavior.

### Non-goals

Changing path or hostname normalization, ASCII URL validation, WebSocket/resend/live-proxy behavior, capture rendering, Python SDK or Worker behavior, or saved formats.

### Completion criteria

HTTP/1.1 and HTTP/2 servers and MITM capture see percent-encoded query text for direct sends and followed redirects. Hook-produced Unicode is encoded before network I/O. Existing ASCII queries remain byte-exact. Relevant tests, `task verify`, and strict OpenSpec validation pass.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `request-workspace`: define non-ASCII query encoding at the HTTP Request Editor's send boundary.

## Impact

`internal/services/proxy_service` owns normalization, redirect handling, and tests; `docs/user-guide.md` documents it. The implementation uses the existing Go/xhttp pipeline on Windows, macOS, and Linux, with no native API changes. No persistence, file ownership, HBIN/HAR, view state, windows, events, shortcuts, locales, process attribution, or Python execution contract changes are needed.
