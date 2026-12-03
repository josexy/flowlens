# Design

## Context

See proposal.md for the observed HTTP/1.1 and HTTP/2 failure. `url.ParseRequestURI` and `URL.String` keep `RawQuery` verbatim. The request editor's row serializer encodes edited query rows, but typing a URL bypasses that serializer. `SendHTTPRequest` already revalidates hook output before building authoritative route headers; its redirect callback rebuilds HTTP/2 fingerprint headers when needed.

## Goals / Non-Goals

Encode non-ASCII query bytes once at every HTTP Request Editor network boundary, with byte-exact preservation of existing ASCII query text. Do not parse the query as a map, rewrite editor or collection state, or extend the fix to live capture, resend, WebSocket, path normalization, or ASCII validation.

## Decisions

- Put a small linear query encoder alongside request normalization in `synthetic_request_headers.go`. Copy ASCII bytes and encode each non-ASCII UTF-8 byte using uppercase hex. Return ASCII-only strings unchanged. Parsing and reserializing query rows or `url.Values` is unsuitable because it can change ordering, duplicate fields, blank segments, escape casing, or bare flags.
- Apply it to the parsed URL after all request hooks and their validation, then rebuild the local URL string before generated headers. Existing hook matching and input snapshots retain their original query text; the sender's HTTP/1 target and HTTP/2 pseudo-header use the same encoded URL.
- Apply it in `CheckRedirect` after checking the redirect limit and before rebuilding fingerprint headers. The callback only edits the new request's URL, leaving Location response fields and redirect limits unchanged.
- Keep capture passive. The captured URL becomes encoded because the actual request is encoded; no view-side decoding or cosmetic rewrite is added.

The work stays in `proxy_service` and its existing tests. Normalization is synchronous within the existing background send operation and adds no workers, view state, cancellation handlers, files, or subscriptions. No data models, storage, codecs, migration, window layout, focus, shortcut, or locale changes are needed.

## Risks / Trade-offs

- Double encoding or query normalization could break signatures → preserve all ASCII bytes, including `%`, and test mixed encoded and Unicode queries on the wire.
- Redirect fingerprint blocks could retain a stale target → normalize before the existing rebuild and test explicit/automatic HTTP/2 fingerprints.
- Hook selection could change → normalize only after hooks and verify the runner's original URL and hook input remain unchanged.
- Existing ASCII validation behavior remains outside scope; this fix does not reinterpret malformed query escapes.

## Migration Plan

No migration is needed. Existing saved URLs receive the fix on their next send without being rewritten. Rollback reverts the sender and redirect changes. Acceptance uses local servers and a local MITM proxy on Windows; native dialogs and visual layouts are unaffected.
