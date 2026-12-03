# Tasks

## 1. Initial sends and hook output

- [x] 1.1 Add the non-ASCII query encoder at the post-hook send boundary, document it in the user guide, and verify direct HTTP/1.1/HTTP/2, mixed ASCII/Unicode queries, empty queries, and hook input/output with `CGO_ENABLED=0 go test ./internal/services/proxy_service -run 'TestSendHTTPRequest.*QueryEncoding' -count=1`.

## 2. Redirects and capture

- [x] 2.1 Normalize followed redirect queries before fingerprint header reconstruction, document redirect behavior, and verify redirects/fingerprints plus local MITM capture with `CGO_ENABLED=0 go test ./internal/services/proxy_service -run 'TestSendHTTPRequest.*QueryEncoding|TestSendHTTPRequestRedirectLimit' -count=1`.

## 3. Integration verification

- [x] 3.1 Run `task verify` and `openspec validate normalize-request-url-encoding --strict --no-interactive`; compare every scenario with its test evidence and record platform and limitations. No Worker, interpreter, SDK, or native view changes are involved.

## Verification record

Windows amd64, Go 1.27.4, 2026-12-03; ordinary checks use `CGO_ENABLED=0`.

- The new wire tests reproduced unencoded Unicode before the fix and pass after it.
- `go test ./internal/services/proxy_service -run 'TestSendHTTPRequest.*QueryEncoding|TestSendHTTPRequestRedirectLimit' -count=1`: passed.
- `task verify`: passed (formatting, golangci-lint with 0 issues, MyGo UI vet, both message catalogs, and `go test ./...`).
- `openspec validate normalize-request-url-encoding --strict --no-interactive`: passed.
- `openspec validate --specs --strict --no-interactive`: passed after syncing request-workspace (19 specs); the added requirement and all six scenarios match the delta exactly.

| Scenario | Evidence |
| --- | --- |
| Non-ASCII names and values | `TestSendHTTPRequestQueryEncoding`: Chinese names/values and emoji, automatic protocol selection plus explicit HTTP/1.1 and HTTP/2; server protocol and raw request target asserted |
| Existing query bytes remain stable | The same test covers mixed Unicode and `%2f`/lowercase escapes, duplicate parameters, empty segments and values, bare flags, plus signs, and an ASCII-only query |
| Missing and empty query | The same test sends both `/get` and `/get?` and checks the distinct received targets |
| Request hooks | `TestSendHTTPRequestPluginQueryEncoding`: unchanged hook input/matching URL, pass-through input and a hook-produced Unicode URL, encoded network output |
| Followed redirects | `TestSendHTTPRequestRedirectQueryEncoding`: automatic/HTTP1/HTTP2 plus explicit and automatic HTTP/2 fingerprints; existing redirect-limit matrix also passes |
| MITM capture | `TestSendHTTPRequestMITMQueryEncoding`: live local HTTPS sends through the MITM proxy over HTTP/1.1 and HTTP/2; upstream target, captured URL, and captured HTTP/2 `:path` agree |

Normalization edits only the sender's parsed URL after hook processing; no desktop draft or saved state is written. No native GUI acceptance or macOS/Linux runtime tests were performed; this change adds no native UI or platform-specific code.

## Workflow follow-up

- Synchronize the request-workspace delta and archive the completed change as required by AGENTS.md.
- Run `openspec validate --specs --strict --no-interactive` after synchronization.
