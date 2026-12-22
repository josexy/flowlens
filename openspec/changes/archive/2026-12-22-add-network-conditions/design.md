# Design

## Context

A connection can carry requests with different rules, including unshaped streams. An exchange can also be forwarded while recording is paused. Apply the policy in the [HTTP interceptor](../../../../internal/services/proxy_service/proxy_service.go), independently of the capture record.

## Goals / Non-Goals

Share bandwidth fairly across ready exchanges, preserve streaming and cancellation, and retain real transport observations. The model covers encoded HTTP bodies and added latency. It excludes DNS, TCP, TLS, radio behavior, packet loss, and target end-to-end RTT.

## Decisions

### Publish one policy per committed revision

[Network Conditions](../../../../internal/services/network_condition_service) reuses the ordered [ruleset](../../../../internal/pkg/ruleset) and [URL matcher](../../../../internal/pkg/urlpattern). Saving both tabs in one transaction prevents a mode switch from selecting a partially saved profile. Each profile stores its preset key and effective numeric values. Validate exact decimal rate conversion and the combined latency and jitter range before saving. See the [preset table](specs/network-conditions/spec.md#scenario-choose-a-preset).

The service publishes a compiled snapshot and its release signal together. Enabled revisions share a signal. Committing Off closes it permanently for existing exchanges. Re-enabling creates a new signal. A stale or failed save leaves the active policy intact. Proxy startup waits for readiness and reports load errors.

### Match once per request or HTTP/2 stream

```text
Original method and URL → profile and jitter sample
Request Rewrite → request breakpoint → delay → paced upload → upstream
Response Rewrite → response breakpoint → delay → paced download → client
```

Delays occur after edits and breakpoint decisions, including for HEAD and 204. Wrap only the final encoded readers. Preserve absent and empty bodies, declared lengths, trailers, and streaming flushes. A replay through `GetBody` uses the same selection and pays for its bytes again. Reading an editable prefix consumes no budget.

Only parsed HTTP/1.1 and HTTP/2 requests at proxy ingress qualify. This includes decrypted HTTPS and explicitly proxied editor traffic. CONNECT itself, opaque tunnels, raw TCP, WebSocket, native gRPC, and direct sends bypass selection.

### Share bandwidth without blocking siblings

A per-request limit multiplies available capacity. A shared clock alone allows a fast reader to monopolize it. Each listener therefore combines a clock per rule or global scope and direction with a queue of ready readers. Charge each grant at its exchange’s original rate, even after an edit. See [charging and scheduling](../../../../docs/technical/network-conditions.md#charging-and-scheduling).

The queue holds no lock over I/O. The head waits on a timer and other readers wait for their turn. A canceled grant spends no credit. Off releases simulation waits only. Listener shutdown cancels forwarding and waits for admitted exchanges to finish.

A stalled upload exhausted the default 1 MiB HTTP/2 connection window even with shaping off. Set the [client-facing receive windows](../../../../docs/technical/network-conditions.md#http2-flow-control) at connection creation because a reused connection may later carry limited traffic. Upstream credit remains under peer control.

### Preserve measurement ownership

Record upstream events before Rewrite or Breakpoints can select downstream timing. A response accepts one terminal send observer, so the callback supplies both the live observation and any authoritative downstream result. Keep capture ownership through outstanding uploads and send callbacks. Reset superseded attempt endpoints and counts on retry.

Publish immutable snapshots through [live events](../../../../internal/services/proxy_service/live_events.go) with existing size, revision, and generation checks. A pinned viewer can retain its entry after table eviction. Keep Timeline directly above Size. See [measurement and retention rules](../../../../docs/technical/traffic-metrics-and-har.md#network-conditions-observation-boundaries).

### Separate applied state from window drafts

A shared [desktop store](../../../../internal/desktop/store/network_conditions.go) serializes writes and updates the toolbar after commit. The single nonmodal editor owns a detached draft. Its switch and the gauge menu act on saved state. A competing change preserves the draft and requires review or Revert. Close, quit, and update restart wait for pending writes and resolve unsaved changes before continuing.

## Risks / Trade-offs

- Timer precision and buffering can conceal starvation. Compare actual endpoint bytes and per-flow progress with deterministic scheduler tests.
- An early response, reset, or cancellation can race a pending upload. Verify listener shutdown, queue cleanup, and terminal capture states independently.
- A proxy write cannot prove client receipt. Preserve unknown values and avoid adding waits to overlapping transport intervals.

## Migration Plan

[Database setup](../../../../internal/pkg/database/schema.go) creates the switch and revision in `network_condition_state` and stores the mode and global profile in the reserved first row (`@global`) of `network_condition_rules`. Initialize new configurations once, disabled with 3G selected. Older builds can ignore both tables. Preserve unavailable user rules and reject invalid control data. HBIN stays at v3 with v1–v3 reads.
