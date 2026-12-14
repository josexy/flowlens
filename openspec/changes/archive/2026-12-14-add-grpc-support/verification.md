# Verification

## Scope

The implementation checks ran on Windows amd64 with Go 1.27.4, local HTTP/2 servers, and headless MyGo testers. Ordinary Go commands used `CGO_ENABLED=0` and `GOFLAGS=-tags=mygo_nowebview`. Race checks used `CGO_ENABLED=1` with MinGW-w64 GCC.

## Evidence

| Area | Result |
| --- | --- |
| Proto Library | Offline imports resolved transitive dependencies without `protoc`. Root escapes, conflicting definitions, and failed replacements left the previous library intact. Reopening local and reflected definitions preserved their IDs and endpoint bindings. Sets with missing source metadata stayed out of automatic matching. An explicit binding to one of these sets prevented fallback to another definition. |
| Capture and breakpoints | Native RPCs bypassed both phases, including catch-all rules. Tests covered split frames, gzip and malformed payloads, pause and reset, independent positions, compact status scans, and HTTP sorting. Fuzzing exercised `FuzzFrameBoundaries`. |
| History | Concurrent saves excluded later bytes and retained partial frames. Both HBIN files matched the ordinary v3 writer. Spill, pair rollback, missing data, canceled reads, and reader cleanup were exercised. |
| Inspection | Tests covered separate request and response positions, rematching after import or binding changes, editing warnings, keyboard access, preview reuse, and original bytes after decode failure. |
| Client and reflection | Local calls exercised all method shapes, TLS verification, HTTP CONNECT, SOCKS5, metadata, gzip, deadlines, early termination, and cancellation. Discovery covered v1, v1alpha fallback, split dependencies, denial, and a superseded endpoint. |
| Editing during calls | `TestRenderGRPCInvokeTransition` and `TestGRPCSlowUnaryCancel` covered immediate navigation, stale results, duplicate prevention, and edits to metadata, TLS, and proxy settings. `TestRenderGRPCEditDuringStream` sent by shortcut on the original stream, then invoked a different method at a second endpoint. Both calls returned the expected message type. |
| Independent discovery | `TestRenderGRPCDiscoveryDuringCall` covered failure, cancellation, draft edits, and leaving the tab during discovery. The stream still exchanged a message and finished successfully. |
| Collections and shortcuts | Tests covered migration rollback and retry, save, copy, move, reopen, relink, and delete. The New gRPC Request command defaulted to unbound and the tab menu showed a configured shortcut. |
| Delivery and shutdown | Terminal progress survived both event and byte limits. Late events were ignored after replacement. Shutdown overlapped a save, stalled discovery, and an open bidirectional call. |

## Loopback calls

`TestGRPCThroughFlowLens` routed through the MITM listener over both h2c and TLS. It compared captured frames with application payloads and kept the acquired definition during refresh. A separate fixture omitted `grpc-status` on both transports and the capture reported an unknown result.

| Method | Requests | Replies | Final result |
| --- | ---: | ---: | --- |
| Echo | 1 | 1 | OK |
| Echo (denied) | 1 | 0 | PERMISSION_DENIED |
| Watch | 1 | 2 | INTERNAL with `x-end` trailing metadata |
| Upload | 2 | 1 | OK |
| Talk | 2 | 2 | OK |

## Commands and limits

- `task verify`, `go mod tidy -diff`, and `git diff --check` passed.
- `go test -count=1 ./...` passed with `FLOWLENS_GRPC_STRESS=1` and `FLOWLENS_SOAK=1`. The gRPC fixture recorded 500,000 empty messages per direction plus an 18 MiB final response. The final frame exported from each history pair matched the expected SHA-256.
- `go test -race -p=1 -tags mygo_nowebview ./internal/pkg/grpcwire ./internal/services/proxy_service ./internal/services/history_service ./internal/desktop/inspect ./internal/desktop/editor -run 'GRPC|Frame' -count=1 -timeout 180s` passed during implementation.
- With `FLOWLENS_RENDER_DIR` set, `go test -tags mygo_nowebview ./internal/desktop/inspect ./internal/desktop/editor ./internal/desktop/protolibrary -run TestRender -count=1` passed. Render checks covered English and Simplified Chinese, light and dark themes, narrow layouts, focused lists, and failed saves.
- For the editable client, `task i18n:generate i18n:check vet:ui`, `go test ./internal/desktop/store ./internal/desktop/editor -run GRPC -count=1`, and `go test -race ./internal/desktop/editor ./internal/desktop/store -run GRPC -count=1` passed. With `FLOWLENS_RENDER_DIR` set, `go test ./internal/desktop/editor -run TestRenderGRPC -count=1` showed enabled controls, the active destination, and separate cancel actions in both themes. The full `go test ./...` suite passed.

The Windows source escape fixture used a junction. File selection was simulated. Native OS pickers and live macOS and Linux windows were outside the verified scope. Large saved calls require a scan of both bodies on open.

## Specification coverage

The consolidated delta covers one new capability and eight existing capabilities. It carries 21 added and seven modified requirements. Existing scenarios in modified requirements are included in full. The introductions of `api-collections`, `request-workspace`, and `traffic-inspection` were also updated directly in their main specs. OpenSpec preserves existing introductions when applying a delta.

In an isolated copy of the base specs at `4414918`, `openspec validate add-grpc-support --strict --no-interactive` and `openspec archive add-grpc-support --yes --json` passed. The resulting requirements matched the working tree in text, order, and scenarios, including 81 new scenarios. `openspec validate --specs --strict --no-interactive` passed all 20 specs.
