# Network Conditions

See the [User Guide](../user-guide.md#network-conditions) for setup. The proxy selects a profile once per live HTTP/1.1 request or HTTP/2 stream, using the original method and URL before Rewrite and Breakpoints. Pausing recording or clearing the table leaves forwarding unchanged.

Rule matching escapes literal path bytes that require encoding and preserves existing escapes, their case, and the raw query. For example, `/中/a%2Fb` matches as `/%E4%B8%AD/a%2Fb`. This conversion only affects the URL used to select the profile.

## Charging and scheduling

| Stage | What the proxy charges |
| --- | --- |
| Request | After edits and breakpoint decisions, wait before calling upstream. Pace the final encoded request body, including each replay. |
| Response | After edits and breakpoint decisions, wait before handing the response to the writer, including HEAD and 204. Pace the final encoded response body. |
| Excluded | Headers, trailers, framing, TLS, decoded copies, and pre-reads for editing. A 10 KiB gzip body costs 10,240 bytes even if it expands to 80 KiB. |

One jitter sample adjusts latency for the entire exchange. With 400 ms latency and a +1 ms sample, the request waits 200 ms and the response 201 ms. [Actual waits](traffic-metrics-and-har.md#network-conditions-observation-boundaries) can differ because of cancellation or timer precision.

Each listener shares a clock per direction and scope (global or rule ID). A turn allows 10 ms of traffic, capped at 32 KiB. At 500 Kbps that is 625 bytes. A short read can resume its turn at the front until another flow spends credit. After that, or after a full turn, it rejoins at the tail. Only the queue head runs a timer. Stalled I/O holds no grant.

A profile edit preserves the clock. At 500 Kbps, 625 bytes cost 10 ms. At 1 Mbps, 1,250 bytes cost another 10 ms on the same clock. The scheduler carries fractional nanoseconds, caps idle credit at 10 ms, and charges only successful grants.

## HTTP/2 flow control

One stalled upload can consume the default 1 MiB connection window and block sibling DATA frames. FlowLens sets `WithHTTP2ReceiveWindows(16<<20, 64<<10)` on the client-facing TLS and h2c server. The 16 MiB connection window covers all 250 default xhttp streams at 64 KiB each. The setting applies even with simulation off because a connection can outlive a profile change. The upstream peer controls its own windows.

## Reproducing fairness

Use a quiet machine and run without the race detector. Set `GOWORK=off` to test the pinned proxy revision if a [local workspace](building.md#local-go-workspace) is active.

```powershell
$env:CGO_ENABLED = "0"
$env:FLOWLENS_CONDITION_BENCH = "1"
go test -tags=mygo_nowebview ./internal/services/proxy_service -run '^TestConditionLoopbackFairness$' -count=1 -timeout=7m -v
```

Run this command in a dedicated shell or clear `$env:FLOWLENS_CONDITION_BENCH` afterward to keep ordinary tests fast. The test compares 1, 2, 4, 8, and 16 transfers over one verified HTTP/2 connection and over separate connections, in each direction. After an unshaped control and 2 s warmup, it samples endpoint byte deltas `x` for 10 s. The aggregate rate must stay within 5% of 250,000 B/s. Jain’s index `(Σx)² / (n × Σx²)` must be at least 0.95. Regular tests cover stalled siblings, stream resets, and redistribution.

## Publication and recovery

SQLite stores the switch and revision in `network_condition_state`. The reserved first row (`@global`) in `network_condition_rules` holds the mode and global profile. New databases start with 3G selected and simulation disabled. Invalid control data blocks proxy startup. Unsupported rules remain visible and inactive.

Both tabs commit together. Failed or stale writes preserve the previous policy. **Off** releases existing waits even if immediately re-enabled. It leaves network I/O and breakpoint decisions alone.

On stop, the proxy cancels new admissions and pending waits, closes the server and listener, then waits for shaped transfers to finish. Closing the listener lets the serving loop clean up hijacked HTTP/1.1 connections, including blocked writes.
