# Proposal

## Why

The HTTP Request Editor sent typed query text unencoded. Chinese and other non-ASCII names and values reached HTTP/1.1 and HTTP/2 servers as literal UTF-8 bytes, and spaces or a `%` without two hex digits could make servers lose part of a value. `url.ParseRequestURI` also treated a `#` fragment as path or query data, so HTTP/1.1 and HTTP/2 request targets disagreed. The Query table encoded spaces as `+`, which servers that do not decode form encoding read as a literal plus sign. Encode at the send boundary instead of changing capture display.

## What Changes

- Percent-encode non-ASCII UTF-8 query bytes, spaces as `%20`, and `%` without two following hex digits as `%25` before building the outgoing request and its generated headers.
- Keep every other query byte: valid escapes and their casing, order, duplicates, empty segments and values, bare flags, plus signs, and separators. Encoding an encoded query changes nothing.
- Parse editor and hook URLs with fragment support and omit the fragment from the request target, even when its text is not valid percent-encoding.
- Apply the same rules to followed redirects, including HTTP/2 fingerprint requests.
- Encode after request hooks, keeping hook matching, hook inputs, editor drafts, and saved URLs unchanged.
- Query rows encode spaces as `%20` and literal `+` as `%2B` when they rebuild or copy the URL; displaying rows leaves the typed URL unchanged. The URL-encoded body keeps form encoding.
- Add wire-level regression tests and document the rules.

### Non-goals

Path or hostname encoding beyond omitting fragments, encoding other ASCII bytes (such as `"`, `<`, `>`, `{`, or `}`), WebSocket, resend, or live-proxy behavior, capture rendering, Python SDK or Worker behavior, or saved formats.

### Completion criteria

HTTP/1.1 and HTTP/2 servers and MITM capture see the encoded query without a fragment for direct sends, hook output, and followed redirects. Valid escapes and other ASCII bytes remain byte-exact. Query rows produce `%20` and `%2B`. Relevant tests, `task verify`, and strict OpenSpec validation pass.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `request-workspace`: add the HTTP request query encoding requirement, and add query-row encoding scenarios to HTTP request composition.

## Impact

`internal/services/proxy_service` owns URL parsing, query encoding, redirect handling, and their tests. `internal/desktop/logic` owns the Query row serializer and URL validation, covered by the logic and editor tests. `docs/user-guide.md`, both Python plugin guides, and the Python API help document the rules. The implementation uses the existing Go/xhttp pipeline on Windows, macOS, and Linux, with no native API changes. No persistence, file ownership, HBIN/HAR, view state, windows, events, shortcuts, locales, process attribution, or Python execution contract changes are needed.
