# AGENTS.md

Engineering rules for FlowLens: ownership, critical contracts, and verification. Usage lives in [README.md](README.md) and the [user guide](docs/user-guide.md), specified behavior in `openspec/specs/`, and technical details in `docs/technical/`. Read the specs and technical references for the area being changed.

## Workflow

Stack: Go (version in `go.mod`), MyGo native UI, `nuxt-ui-go` (`nui`), Task, SQLite, `mitmproxy-go`, and `xhttp`. Python hooks use an external CPython 3, with no embedded interpreter or Python cgo.

- For multi-step changes, identify scope and completion checks. Scale planning and verification to the actual risk and affected boundaries; unrelated areas need no checklist.
- Clarify ambiguities that materially affect scope, compatibility, or user-visible behavior when existing code and specs do not resolve them; otherwise follow established behavior.
- Work in the owning modules and reuse existing state and controls. Preserve unrelated edits; avoid incidental formatting, duplicate implementations, and unnecessary abstractions.
- Views run once per mount on the main thread. Bind changing properties to signals or getters, use keyed lists and scoped conditional branches, and publish accepted mutations from their owner. Repainting cannot refresh a plain field read during construction. Keep contexts and element references within the mounted scope, check references before use, and dispose subscriptions and timers with their owner.
- UI-initiated background jobs use `internal/desktop/runtime.Run`. Workers never touch signals or view state. Apply current results on the main thread and reject obsolete owners. Service-internal concurrency stays service-owned.

## Module Ownership

| Owner | Responsibility |
| --- | --- |
| `internal/app` (`main.go` only delegates) | Assembly, database startup, windows/tray, single instance, events, update engines, shutdown |
| `internal/serviceruntime` | Service lifecycle and typed event topics |
| `internal/services/app_service` | App/window APIs, environment info, authoritative update state |
| `internal/services/proxy_service` | Capture, synthetic requests, WebSocket, gRPC calls and reflection, resend, metrics, HBIN, shared HAR/traffic export, managed system proxy |
| `internal/services/history_service` | History reads/deletion/resend and import/export entry points, reusing proxy codecs and writers |
| `internal/services/python_plugin_service` | Plugin registry/revisions/rules, Workers, protocol, SDK, hooks, execution output |
| `internal/services/proto_service` | Proto Library persistence, previews, and publication of definitions and bindings |
| `internal/pkg/{grpcwire,protoschema}` | Native gRPC framing and status, Protobuf compilation, matching, and decoding |
| `internal/services/api_collection_service` | SQLite repository, tree transactions, managed request-body files |
| `internal/services/{rewrite,breakpoint}_service` | Rewrite validation/actions; breakpoint pauses, decisions, body-reader leases, and shutdown draining |
| `internal/services/network_condition_service` | Network profiles, ordered rules, and policy publication. `proxy_service` owns per-listener scheduling and live observations. |
| `internal/pkg/{urlpattern,ruleset}` | Shared anchored URL matching/exact captures; ordered-rule persistence, revisioned mutations, and snapshots |
| `internal/services/{setting,logging,shortcut,mem_stats}_service` | Settings and CA trust, logging, system shortcuts, and memory sampling, respectively |
| `internal/desktop/{store,runtime}` | Shared main-thread interface state; dispatch and cancelable background jobs |
| `internal/desktop/logic` | Pure rules: formatting, headers, cookies, filters, hex, table state |
| `internal/desktop/{widgets,theme,locale}`, `locales/` | Shared controls, appearance, and message catalogs |
| `internal/desktop/shortcuts` | Command catalog, bindings/conflicts, recording, per-window dispatch |
| Other `internal/desktop/*` | One package per surface/window; `shell` owns the main frame, `ruleview` shares rewrite/breakpoint views and quit prompts, `pythonapi` owns API help and copied prompts |
| `_website/` | Optional Astro/TypeScript site, excluded from Go's `./...` and `task verify` |

## High-Risk Contracts

### Networking, History, and Export

Timing, size, HAR, and HBIN semantics are defined in [traffic-metrics-and-har.md](docs/technical/traffic-metrics-and-har.md); keep it in step with the code.

- HTTP, WebSocket, MITM capture, and Resend use `github.com/josexy/xhttp`, including its HTTP/2. Keep standard-library HTTP types out of these paths.
- Only the native gRPC client and explicit server reflection use grpc-go. Keep its types inside the `proxy_service` adapter and reuse the network dialer and explicit proxy selection. The client uses metadata without HTTP wire-order controls, TLS fingerprints, Python hooks, or breakpoints.
- Headers/trailers are ordered `[]HTTPHeaderField`, never maps. Preserve raw order, duplicates, casing, empty values, and truncation; with only normalized fields, mark wire order unavailable.
- `synthetic_request_headers.go` owns request normalization: the URL controls routing, and the proxy service owns pseudo-headers, `Host`, framing, generated content type, and fallback UA. Reject a HeaderOrder the transport cannot represent losslessly.
- `synthetic_transport.go` owns synthetic transport and TLS dialing: no HTTP/2 fingerprints on explicit HTTP/1.1, fingerprints survive redirects, and protocol/proxy/fingerprint settings round-trip through API Collection.
- Metrics come only from transport-boundary events, isolated per retry and capture generation. Unknown values are `-1`; never fabricate completion values. Traffic and certificate timestamps are Unix microseconds.
- [Network Conditions](docs/technical/network-conditions.md) applies independently of recording. Keep simulated waits separate from upstream timings and downstream send results.
- Preserve the documented HBIN read/write compatibility; skip unknown versions without deleting them. For traffic-model changes (including `ProcessInfo`), check affected codecs, history/HAR, and desktop logic/views for consistency.
- Exports reuse the proxy service's `HARFileWriter` and traffic-export writers (streamed, atomic), keep empty and missing bodies distinct, and report skipped counts. Only HAR exports redact, and only with the saved setting on (`HARWriteOptions.Redact`, rules in [traffic-metrics-and-har.md](docs/technical/traffic-metrics-and-har.md#redaction)); with it off, HAR output stays byte-identical. Interface export goes through `internal/desktop/capture/export.go`, which owns source, ordering, capture generation, concurrency guards, and reading the setting before the job starts.
- API Collection transactions and managed body files stay consistent through rollback, orphan cleanup, and startup validation.

### Python Plugins

Scopes, ordering, failure handling, limits, and security are specified in [python-plugins.md](docs/technical/python-plugins.md), with examples in `docs/examples/python-plugins`.

- Hooks run only in HTTP Request Editor, never in MITM capture, resend, or WebSocket Client. Plugins are trusted code; `-I` isolates imports, not execution.
- Workers speak versioned, length-prefixed, bounded JSON. Timeout, cancellation, crash, or corruption terminates and replaces the Worker, including its child process tree on Windows.
- Snapshot matches, revisions, and parameters before send. Requests run global plugins → current script → network and fail closed; responses run in reverse and fail open.
- Edited requests and ordinary responses over 4 MiB use `body_spool`: no file bytes in Worker JSON, no exposed or persisted temp paths, and cleanup after every outcome and Worker exit. SSE hooks change only status and headers.
- Global plugins persist in SQLite plus the managed directory. Current-script enable/bypass switches belong to the tab and default off.
- Output goes only to the request-editor console under its execution ID; no global or workbench log history.

### Process Attribution and Icons

- Lookup is asynchronous, never blocks proxy connections, and covers only direct local connections; mark and skip remote clients.
- Identify processes by PID + `StartToken` with a bounded queue, TTL, capacity, and timeout. Late results revalidate the connection and record.
- Icon cleanup coordinates Manager rotation/shutdown, pending-task cancellation, stale `IconKey` invalidation, disk deletion, and the interface cache; missing files stay recoverable. Views use only `widgets.ProcessIcon`.

### Settings, Certificates, and Lifecycle

- `setting_service` owns settings defaults, validation, serialization, and persistence. Ordinary writes use `UpdatePreservingShortcuts`, which keeps newer shortcut, Python-runtime, and traffic-detail state. Layout/table preferences use `SaveTrafficDetailConfig`/`SaveTrafficTableConfig`, serialized with full saves and published only after persisting. Logs go through `internal/pkg/logger`.
- CA trust is serialized by generation and guarded by the expected certificate fingerprint. Validate the CA, validity, and key pair, then install only the public certificate into the current user's trust store. Status distinguishes unknown, incomplete, and installed. Uninstall only the exact certificate/trust record, even when expired or keyless, and remove existing trust before regenerating. No automatic replacement, historical-CA cleanup, or machine-wide trust.
- The managed system proxy restores the original snapshot on normal shutdown only if its configuration still matches.
- Updates keep one active operation through `app_service` revisions and `store.UpdaterStore`, ignore stale events, cancel/wait on shutdown, install only updates signed with the built-in key, and keep the manual release-page path. Restart uses the quit guards and normal shutdown, even after the update window closes.
- Take the single-instance lock before opening SQLite.
- Call every function `Topic.Subscribe` returns when its listener goes away; subscribers never block.

### Shortcuts

- System shortcuts belong to `shortcut_service` (allowlist, register before persisting, roll back on failure, clean up on shutdown) and change through `ApplyShortcutConfig`.
- In-app commands go through `internal/desktop/shortcuts` and share business functions with buttons and menus; no key handlers in views. `When` checks the real active page/tab; text fields and code editors keep their keys unless a command opts in.
- Show resolved bindings (`primary` is Command on macOS, Ctrl elsewhere). No override means the default; `binding: null` disables the command.

### Interface and Copy

- Prefer `nui` components, theme colors, and `lucide` icons. Select values cannot be empty strings; use a local sentinel.
- Reuse `internal/desktop/logic` for formatting and header editing/copying, and `internal/desktop/theme` plus the settings store for appearance. For visual changes, check affected views in light and dark themes.
- Call `theme.Begin` once per window with the current appearance getter. It applies Windows text scaling once. Use `nui.Theme.Style` or read tokens inside bindings for custom appearance. Keep surviving editors mounted across theme and language changes.
- Page, pane, grid, card, tab, and window-frame borders use `nui.Tokens.Border` from the active Nuxt theme. Controls and selection/focus/error/drop indicators keep semantic colors.
- For tray, title-bar, and visibility changes, check the affected app lifecycle, shell, settings, and localization paths; update only what the change requires.
- Hex viewing stays in `internal/desktop/inspect/hex.go` and `internal/desktop/logic/hexdump.go`: byte-based and bounded for large bodies.
- Add copy to both `locales/{en,zh-Hans}.json` with matching keys and placeholders, then run `task i18n:generate`; accessor arguments follow alphabetical placeholder order. Keep copy short and preserve delete/overwrite/cancel/restart/truncation/order-degradation semantics.

## Verification

Batch related edits and run the smallest relevant checks once when the change is ready, including affected consumers of shared contracts. Run focused tests earlier when needed to reproduce a bug or resolve uncertainty. After a failure or further edits, rerun only the affected checks.

Keep Go test caching enabled unless a fresh run is needed. Reserve full runs (`task verify`, `task test`, or `go test ./...`) for explicit requests or changes that need project-wide coverage. When running `task verify`, skip separate runs of the checks it already includes.

Task uses `CGO_ENABLED=0` and the `mygo_nowebview` tag for ordinary builds and tests. Use the [same flags for direct Go commands](docs/technical/building.md#direct-go-and-mygo-commands). Race checks require cgo and a supported C compiler.

| Scope | `go test` packages |
| --- | --- |
| SQLite/settings/API Collection | `./internal/pkg/database ./internal/services/setting_service ./internal/services/api_collection_service` |
| Shortcuts | `./internal/services/setting_service ./internal/services/shortcut_service ./internal/desktop/shortcuts` |
| Metrics/body/HBIN/HAR/traffic export | `./internal/services/proxy_service ./internal/services/history_service ./internal/desktop/capture ./internal/desktop/logic` |
| Network Conditions | `./internal/services/network_condition_service ./internal/services/proxy_service ./internal/desktop/networkconditions ./internal/desktop/store ./internal/desktop/capture ./internal/desktop/inspect ./internal/app` |
| Native gRPC and Proto Library | `./internal/pkg/grpcwire ./internal/pkg/protoschema ./internal/services/proto_service ./internal/services/proxy_service ./internal/services/history_service ./internal/desktop/protolibrary ./internal/desktop/inspect ./internal/desktop/editor ./internal/desktop/store` |
| Process attribution | `./internal/pkg/process_attribution ./internal/services/proxy_service ./internal/services/history_service ./internal/services/setting_service` |
| Python hooks | `./internal/services/python_plugin_service ./internal/services/proxy_service ./internal/services/setting_service ./internal/desktop/plugins` |
| CA trust/appearance/layout | `./internal/services/setting_service ./internal/desktop/settings ./internal/desktop/theme` |
| Updates/windows/shutdown | `./internal/app ./internal/services/app_service ./internal/desktop/update ./internal/desktop/shell` |
| Request editor | `./internal/desktop/editor ./internal/desktop/store` |
| Rewrite rules | `./internal/pkg/ruleset ./internal/services/rewrite_service ./internal/desktop/rewrite ./internal/desktop/store` |
| HTTP breakpoints | `./internal/pkg/urlpattern ./internal/pkg/ruleset ./internal/services/breakpoint_service ./internal/services/proxy_service ./internal/desktop/breakpoint ./internal/desktop/breakpointwindow ./internal/desktop/store ./internal/app` |
| Shared rule code (`ruleset`, `store.RuleStore`, `ruleview`) | Both rows above |

- Reuse existing tests and fixtures; organize tests by feature and avoid duplicate infrastructure.
- Changes to Worker/SDK/interpreter behavior run the relevant Python 3 integration tests without skips.
- View code changes run `task vet:ui`. Close native testers during cleanup, advance their clock for timers and check untracked reads, static effects and owned writes. For render inspection, set `FLOWLENS_RENDER_DIR` and run `go test <affected-package> -run TestRender -count=1`.
- Website code/build changes run `task website:check website:build`; prerequisites are in the [website guide](_website/README.md). Application checks never need Node.js.
- Documentation-only changes need content, link, and diff checks, not application test suites.

## Docs, Releases, and Completion

- Update documentation whose content is affected. Keep the user guide task-oriented and details in `docs/technical/`. For Python behavior changes, check both plugin guides, examples, README, and `internal/desktop/pythonapi/data`; update the affected descriptions and examples consistently.
- Create an OpenSpec change only for new standalone features, changes to protocol/storage contracts or compatibility guarantees, or major workflow changes across modules. Archive after implementation and verification. Otherwise, edit directly and update existing specs and docs as needed.
- Commits use English Conventional Commits (`<type>(<scope>): <summary>`), one logical change with verified in-scope files. Describe the concrete change; for fixes, explain the problem and resolution in the summary or body.
- The version lives only in `mygo.json`; releases need a matching tag and a `## <version>` section in `CHANGELOG.md`. Follow [Building and Packaging](docs/technical/building.md) for platform metadata and native acceptance requirements.
- When release assets change, keep `_website/src/lib/release.ts`, its tests, and the `check-assets` job consistent.
- Report results, checks run, and unresolved risks; explain unavailable verification rather than claiming it passed.
