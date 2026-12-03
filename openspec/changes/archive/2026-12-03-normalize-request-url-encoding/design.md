# Design

## Context

See proposal.md for the observed failures. `url.ParseRequestURI` and `URL.String` keep `RawQuery` verbatim, and `ParseRequestURI` assumes the fragment was already stripped, so a typed `#` became path or query data. The Query table's row serializer encoded rows the way `URLSearchParams` does, with spaces as `+`, and typing a URL bypassed it. `SendHTTPRequest` already revalidates hook output before building authoritative route headers; its redirect callback rebuilds HTTP/2 fingerprint headers when needed.

## Goals / Non-Goals

Encode the query once at every HTTP Request Editor network boundary, changing only non-ASCII bytes, spaces, and literal `%` signs, and never send a fragment. Make Query rows distinguish spaces from plus signs. Do not parse the query as a map, rewrite editor or collection state, or extend the fix to live capture, resend, WebSocket, path encoding, or other ASCII bytes.

## Decisions

- `encodeSyntheticQuery` in `synthetic_request_headers.go` scans bytes once. It encodes bytes above `0x7F`, spaces, and `%` not followed by two hex digits with uppercase hex, copies every other byte, and returns the input unchanged when nothing needs encoding. Its output encodes to itself. Parsing and reserializing rows or `url.Values` is unsuitable because it can change ordering, duplicate fields, blank segments, escape casing, or bare flags.
- `normalizeSyntheticMethodAndURL` uses `url.Parse`, so a fragment stays in `URL.Fragment` for hook inputs and `RequestURI` omits it from HTTP/1.1 targets and HTTP/2 `:path`. When only the fragment is not valid percent-encoding, the part before it is parsed and the fragment is kept as text, because it is never sent. `logic.ValidateRequestURL` likewise validates only the part before `#`.
- Encoding applies to the parsed URL after all request hooks and their validation, then the local URL string is rebuilt before generated headers. Hook matching, hook inputs, and `response.request` keep the hooks' URL text; the HTTP/1 target and HTTP/2 pseudo-header use the same encoded URL.
- `CheckRedirect` encodes the next request's query after checking the redirect limit and before rebuilding fingerprint headers. It edits only the new request's URL, leaving Location response fields and redirect limits unchanged.
- The Query row serializer (`encodeQueryComponent`, formerly `encodeFormComponent`) keeps the same unescaped set but encodes spaces as `%20`. Displaying rows parses the URL without writing it back; only row edits rebuild it. The URL-encoded body serializer is separate and unchanged.
- Capture stays passive. The captured URL becomes encoded because the actual request is encoded; no view-side decoding or cosmetic rewrite is added.

The work stays in `proxy_service`, `internal/desktop/logic`, and their existing tests. Encoding runs synchronously within the existing background send operation and adds no workers, view state, cancellation handlers, files, or subscriptions. No data models, storage, codecs, migration, window layout, focus, shortcut, or locale changes are needed.

## Risks / Trade-offs

- Double encoding or query normalization could break signatures → copy valid escapes and other ASCII bytes unchanged, keep the encoding idempotent, and test mixed queries on the wire.
- `%` followed by two hex digits is indistinguishable from an escape and is sent unchanged; the literal text needs `%25` or a Query row.
- ASCII bytes such as `"`, `<`, `>`, `{`, and `}` are still sent as typed, and some servers reject them.
- Redirect fingerprint blocks could retain a stale target → encode before the existing rebuild and test explicit and automatic HTTP/2 fingerprints.
- Hook selection could change → encode only after hooks and verify that the runner's original URL and hook input remain unchanged.
- A row edit re-encodes every enabled row, so a `+` that meant a space becomes `%20` and a literal `+` becomes `%2B`.

## Migration Plan

No migration is needed. Existing saved URLs receive the fix on their next send without being rewritten. Rollback reverts the sender, redirect, URL parsing and validation, and Query row serializer changes. Acceptance uses local servers and a local MITM proxy; native dialogs and visual layouts are unaffected.
