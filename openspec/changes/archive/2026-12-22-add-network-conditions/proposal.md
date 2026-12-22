# Proposal

## Why

Developers need to reproduce slow uploads, delayed responses, and competing downloads without losing the original upstream measurements.

## What Changes

- Open **Network Conditions** from the capture toolbar. Offer quick presets, By Rules, and Off in its context menu.
- Apply 3G, Slow 4G, 4G, or custom settings globally or by the first matching rule. Match the original method and URL.
- Delay live HTTP/1.1 and HTTP/2 exchanges and share upload and download limits across ready streams. Simulation continues while recording is paused. Off releases existing waits.
- Keep upstream, simulation, and downstream observations separate in live memory. Preserve the usual timeline, sizes, history, and exports.

## Capabilities

### New Capabilities

- `network-conditions` defines profiles, matching, scheduling, and cancellation.

### Modified Capabilities

- `traffic-capture` adds toolbar controls, status, and live observations.
- `desktop-shell` owns the single configuration window and draft guards.
- `traffic-inspection` keeps the standard Overview layout in both inspectors.

## Impact

Add two SQLite tables and a policy service. The proxy owns the scheduler. HTTP/2 upload isolation needs an opt-in receive window setting in the adjacent `mitmproxy-go` checkout. Use a [local workspace](../../../../docs/technical/building.md#local-go-workspace) without publishing a dependency.

Packet loss, retransmission, opaque tunnels, WebSocket, native gRPC, and direct client connections are outside scope. See the [design](design.md), [tasks](tasks.md), and [acceptance results](acceptance.md).
