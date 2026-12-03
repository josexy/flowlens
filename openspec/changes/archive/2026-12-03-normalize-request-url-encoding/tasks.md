# Tasks

## 1. Initial sends and hook output

- [x] 1.1 Add the query encoder (non-ASCII bytes, spaces, literal `%`) at the post-hook send boundary, parse URLs with fragment support, and verify direct HTTP/1.1/HTTP/2 sends, mixed queries, fragments, empty queries, and hook input/output with `CGO_ENABLED=0 go test ./internal/services/proxy_service -run 'TestEncodeSyntheticQuery|TestSendHTTPRequest.*QueryEncoding|TestValidateHTTPRequestPluginRequestURL' -count=1`.

## 2. Redirects and capture

- [x] 2.1 Encode followed redirect queries before fingerprint header reconstruction and verify redirects/fingerprints plus local MITM capture with `CGO_ENABLED=0 go test ./internal/services/proxy_service -run 'TestSendHTTPRequest.*QueryEncoding|TestSendHTTPRequestRedirectLimit' -count=1`.

## 3. Query rows and validation

- [x] 3.1 Encode spaces in Query rows as `%20`, leave the typed URL unchanged while rows are only displayed, validate only the part of the URL before `#`, and verify with `CGO_ENABLED=0 go test ./internal/desktop/logic ./internal/desktop/editor -count=1`.

## 4. Documentation

- [x] 4.1 Document the rules in the user guide, both Python plugin guides, and the Python API help with its system-prompt golden files, and verify with `CGO_ENABLED=0 go test ./internal/desktop/pythonapi -count=1`.

## 5. Integration verification

- [x] 5.1 Run `task verify` and strict OpenSpec validation; compare every scenario with its test evidence and record platform and limitations. No Worker, interpreter, SDK, or native view changes are involved.

## Verification record

Initial implementation, covering non-ASCII query bytes only: Windows amd64, Go 1.27.4, 2026-12-03, with `CGO_ENABLED=0`. The new wire tests reproduced unencoded Unicode before the fix and passed after it, and `task verify` and strict OpenSpec validation passed.

Final scope, adding spaces, literal `%`, fragments, Query rows, and review fixes: Linux arm64, Go 1.27.4, 2026-12-03, with `CGO_ENABLED=0`.

- `go test ./internal/services/proxy_service ./internal/desktop/logic ./internal/desktop/editor ./internal/desktop/pythonapi -count=1`: passed.
- `task verify`: passed (formatting, golangci-lint with 0 issues, MyGo UI vet, both message catalogs, and `go test ./...`).
- `openspec validate --specs --strict --no-interactive`: passed (19 specs).
- Both requirements in this delta, HTTP request query encoding (12 scenarios) and HTTP request composition (6 scenarios), match `openspec/specs/request-workspace/spec.md` verbatim.

| Scenario | Evidence |
| --- | --- |
| Query rows distinguish spaces from plus signs | `TestQueryRows` serializes `a b+` and ` c +中%20` and decodes them back; `TestQuerySynchronizesWithURL` edits a row, checks `%20`/`%2B`, and sends the same URL |
| Viewing query rows preserves the typed URL | `TestQuerySynchronizesWithURL` opens the Query tab for `x=a b&y=c%2Bd+e#frag` and checks that the URL is unchanged |
| Non-ASCII names and values | `TestSendHTTPRequestQueryEncoding`: Chinese names/values and emoji over automatic, HTTP/1.1, and HTTP/2, with and without fingerprints; server protocol and raw request target asserted |
| Spaces in query names and values | `TestEncodeSyntheticQuery` "spaces" (consecutive, leading, trailing, existing `%20`/`+`); the send test's "space before fragment" case receives `/get?q=a%20` |
| URL fragments are not sent | Send test cases "query fragment", "path fragment", "empty query fragment", and "invalid fragment escape"; `TestQuerySynchronizesWithURL` sends a URL whose fragment holds a literal `%` |
| Encoded hash remains data | The send test's "mixed encoding" case (`/a%2fb%23part`), `TestSendHTTPRequestPluginQueryEncoding` (`hash=a%23b`), and `TestValidateHTTPRequestPluginRequestURL` |
| Literal percent signs in direct URL input | `TestEncodeSyntheticQuery` "malformed escapes" and "unicode and percent"; `TestSendHTTPRequestMITMQueryEncoding` sends `literal=%%%%%%` |
| Incomplete or non-hexadecimal escapes | `TestEncodeSyntheticQuery` "malformed escapes" (`%`, `%A`, `%GG`, `%1G`, `%G1`) |
| Adjacent valid and invalid percent escapes | `TestEncodeSyntheticQuery` "adjacent valid escape"; every case re-encodes its output and expects no change |
| Existing query bytes remain stable | `TestEncodeSyntheticQuery` "valid escapes" and the send test's "mixed encoding" (lowercase escapes, `+`, duplicates, empty segments, bare flags) |
| Missing and empty query | The send test's "path fragment" receives `/get` and "empty query fragment" receives `/get?` |
| Request hooks keep their input and can produce Unicode | `TestSendHTTPRequestPluginQueryEncoding` checks the runner's original URL, pass-through hook input, and an encoded hook-produced Unicode URL; `TestValidateHTTPRequestPluginRequestURL` keeps hook URLs |
| Followed redirects | `TestSendHTTPRequestRedirectQueryEncoding` over automatic, HTTP/1.1, and HTTP/2, plus explicit and automatic HTTP/2 fingerprints; the existing redirect-limit matrix also passes |
| Captured request agrees with the wire | `TestSendHTTPRequestMITMQueryEncoding` sends through the local MITM proxy over HTTP/1.1 and HTTP/2; the upstream target, captured URL, and captured HTTP/2 `:path` agree |

Encoding edits only the sender's parsed URL after hook processing; no desktop draft or saved state is written. No native GUI acceptance or macOS runtime tests were performed; this change adds no native UI or platform-specific code.
