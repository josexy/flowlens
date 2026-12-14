# Design

## Context

Each native RPC is one HTTP/2 exchange. The request and response can grow concurrently, and a nonzero final RPC status can follow useful replies. The inspector needs access to individual messages even when a definition is missing or a stream exceeds memory limits.

## Goals / Non-Goals

Keep HTTP timing, byte counts, ordered fields, capture identity, and the HBIN format intact. Support typed Protobuf calls and offline inspection. gRPC-Web, payload-based type guessing, automatic network discovery, and replay of a whole stream are outside the scope.

## Decisions

### Recognize the request before reading a body

`internal/pkg/grpcwire` recognizes HTTP/2 `POST` with parsed media type `application/grpc` or `application/grpc+<subtype>`. Unsupported subtypes still expose framing and status. Only the Protobuf codec enables typed decoding.

`proxy_service` checks the original request before reserving a breakpoint slot. Native calls bypass both phases, including catch-all rules. Ordinary HTTP rewrite and recording admission still apply. Pausing recording lets admitted calls finish and excludes new ones.

The status column combines HTTP and RPC codes. Read a single valid `grpc-status` from trailers or a trailers-only response. Distinguish pending, unknown, and transport errors. Status sorting and HTTP filters use the HTTP code. The history summary scanner extracts the result without retaining trailers or loading a body.

### Store one definition per set

`internal/pkg/protoschema` compiles selected source files against explicit roots and standard imports. It rejects escaping paths, conflicting imports, cycles, and duplicate symbols. The input limits are 1,024 files, 32 MiB, and 64 levels of dependencies. Private type resolution keeps `Any` lookups local.

`proto_service` owns the preview, generation check, SQLite commit, and immutable matching catalog. A preview expires after 15 minutes. A failed or stale write leaves the published set unchanged. A confirmed refresh replaces the definition under its stable ID. An active invocation keeps the schema it acquired at start.

Reflection runs only from a client action. It uses the selected endpoint, route, TLS settings, and enabled metadata. Try v1 first and retry with v1alpha only on `UNIMPLEMENTED`. Resolve dependencies across replies, bound the cumulative response size, and require confirmation. The library stores the endpoint and definition without authorization values.

### Resolve one method for both directions

Normalize the scheme, authority, and effective port. Match the case-sensitive method path, then service, then endpoint default. An applicable binding prevents fallback even if its set lacks the method. Only an unbound, enabled set opted into automatic matching can supply a fallback. Ties remain unresolved.

On open, prefer a usable live capture reference. Saved calls use the current catalog. A successful library edit can update an open call without changing the captured bytes, saved draft, or stream position. Both directions use the same method and their respective input and output types.

### Keep message access bounded

Observe each direction independently across arbitrary reads. A five-byte prefix and its full declared payload form one message, including a zero-length payload. Preserve incomplete bytes separately from completed rows. Compressed messages use their direction’s `grpc-encoding`. Only flagged gzip frames are decompressed. Preview limits apply both before and after decompression.

| Source | Message access and lifetime |
| --- | --- |
| Live capture | One unfinished page per direction. A session journal queues up to 4 MiB of completed pages with 256 entries each. Spilling retains the page locations and match. Index failure leaves forwarding and body capture intact. |
| Saved history | `history_service` opens the selected record by its HIDX offsets. Rebuild temporary pages with bounded, cancelable reads and release them with the snapshot. A late seek may decompress earlier zstd data. |
| Client | A per-call log stores application payloads and spills to `grpc-client-cache/`. The client labels locally accepted sends separately from received replies. Original frames and wire ordering come from capture. |

Positions start at one in each direction. No message timestamps or combined sequence are inferred. Progress counters serve event delivery only. See [gRPC history and paging](../../../../docs/technical/traffic-metrics-and-har.md#grpc-history-and-message-paging) for cache and export limits.

### Separate invocation from interception

The grpc-go adapter in `proxy_service` uses the existing dialer and explicit proxy selection, including loopback targets. Required proxy or TLS failures stop the operation. HTTP fingerprints, header ordering, Python hooks, and breakpoint controls stay outside the client.

Validate ProtoJSON against the declared input. Accept repeated metadata and Base64 `-bin` values. Unary and server-streaming methods send one input on Invoke. Starting a client or bidirectional stream sends nothing. Serialize Send and End sending while continuing to receive responses. Cancellation, deadlines, and early server termination release pending sends and preserve complete replies.

### Edit the draft during a call

`WorkspaceStore.InvokeGRPC` snapshots the draft in `Current` for the tab's single active invocation. The editor keeps the draft controls and pane navigation available. If the endpoint, definition, or method changes, it shows the original destination. Send and its shortcut submit the current ProtoJSON using the stream's acquired input type. End sending and Cancel still control that stream.

Service discovery uses a separate `runtime.Run` job with its own cancel button and error notification. The main thread checks the tab and draft revision before opening a preview. Editing the draft or leaving the tab cancels discovery alone. Closing the tab releases both operations.

On a repeat unary call, the editor closes the previous reader immediately and can keep the previous result visible for up to 180 ms. Its actions stay disabled. Switching panes during this interval cannot reopen the retired reader.

### Keep view state with its owner

`desktop/inspect` shares the call snapshot and method across panes. Each pane owns its preview, page, selection, and follow position. A single non-streaming message can show ProtoJSON inline. Streams remain lists even with one row. Details expose Fields, ProtoJSON, and Hex. Export the original frame even when decoding fails. Confirm loss of unknown fields before creating a draft.

`desktop/editor` and `desktop/store` identify each operation before starting it. UI jobs use `runtime.Run`. Publish on the main thread only if the tab, operation, capture generation, frame, and schema digest still apply. Reconcile dropped progress from snapshots. Release subscriptions on unmount and cancel jobs on replacement. Shutdown stops admission, cancels operations, waits for workers, and releases readers and temporary files.

Use the shared MyGo/nui controls, themed borders, code font, and localized English and Simplified Chinese labels. Preserve keyboard focus and independent list positions. New gRPC Request has no default binding. Send uses the active tab’s command handler.

## Migration and recovery

- The SQLite startup transaction extends the collection node kinds while retaining IDs, parentage, order, HTTP and WebSocket payloads, triggers, and managed files. A failed migration rolls back for retry.
- For an active capture, take both committed byte counts under the call lock and limit readers to those prefixes. Later data marks the next save dirty. Reuse the existing pair commit, rollback, and recovery paths. HBIN v1–v3 remain readable and writes stay at v3.

## Risks / Trade-offs

Reconstructing a large saved stream takes time. Replacing a definition can change how old bytes decode. The original bodies remain available. Saved drafts can contain disabled metadata rows, authorization values, and proxy credentials. HAR redaction leaves binary Protobuf payloads intact. Back up the profile before downgrading because older builds cannot open gRPC collection entries.
