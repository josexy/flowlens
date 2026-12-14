# Proposal

## Why

An HTTP 200 response can carry a failed RPC. Developers need the final RPC status, a way to decode individual messages in both directions, and a client that can invoke the same method without generated code.

## What Changes

- Recognize native gRPC over HTTP/2 in Capture and History. Keep the original HTTP entry, report both statuses, and let users inspect or export a single frame.
- Share one Proto Library between inspection and the client. Import local `.proto` sources or explicitly request server reflection. Match captured methods by endpoint and scope.
- Support unary, server-streaming, client-streaming, and bidirectional calls. Open a captured input as a draft, save it in API Collections, and reopen it without contacting the server.
- Let users prepare the next request and discover services while a call runs. Show the active destination when the draft changes and keep stream actions tied to the original call.
- Preserve the HBIN pair and existing HTTP export semantics. Reconstruct each direction on demand. Saved calls use the current library.

## Capabilities

### New Capabilities

- `proto-library` — Manage offline definitions, endpoint bindings, explicit discovery, and automatic matching.

### Modified Capabilities

- `traffic-capture` — Classify native RPCs, track complete frames, and report the RPC result alongside HTTP.
- `traffic-history` — Save bounded snapshots and rebuild message pages from portable bodies.
- `traffic-inspection` — Show typed previews, directional lists, message details, and original bytes.
- `breakpoints` — Exclude native RPCs from both pause phases.
- `request-workspace` — Invoke typed RPCs, edit drafts during calls, and open a captured request message as a draft.
- `api-collections` — Persist gRPC drafts alongside HTTP and WebSocket requests.
- `keyboard-shortcuts` — Offer an unbound command for opening a gRPC tab.
- `service-event-delivery` — Isolate operations, reconcile dropped updates, and release work on shutdown.

## Impact

The proxy keeps xhttp for interception and uses grpc-go for typed calls and reflection. Protobuf compilation and decoding run locally. SQLite stores definitions, bindings, and drafts. The [design](design.md) covers migration, compatibility, and data handling.

Acceptance requires all four method shapes over cleartext HTTP/2 and TLS, accurate results for failed calls, byte-preserving history and export, and cleanup during cancellation or shutdown. See [verification](verification.md).
