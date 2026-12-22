# Network Conditions acceptance

Windows amd64, Go 1.27.4, [local workspace](../../../../docs/technical/building.md#local-go-workspace) with `mitmproxy-go` based on `ca39bd2` and the unpublished receive window option. The `xhttp` dependency is unchanged.

The desktop build and `task verify` passed with 54 tested packages and no lint findings. The policy, proxy, and desktop store packages passed the race detector. The adjacent `mitmproxy-go` checkout passed its own suite with `GOWORK=off`.

## Transport and metrics

- **Upload isolation.** With the default 1 MiB connection window, a stalled upload held a sibling’s two-byte body until reset, even with simulation off. Increasing the origin window alone did not help. With 16 MiB per connection and 64 KiB per stream, both proxy and origin received both bytes before reset.
- **Download isolation.** Six exchanges shared one verified HTTP/2 connection. While one stream held 65,536 bytes, another completed 6,291,456 bytes. Short, independent, and bypassed requests completed. Reset left the connection usable and the queue empty.
- **Timing.** `TestConditionsTransportBoundaries` covered eight TLS cases across HTTP/1.1 and HTTP/2. The upstream events and single downstream result remained independent through pre-read and cancellation. In a native 21-byte probe, the ordinary response ended at the upstream timestamp, 16:23:24.515491. The downstream send ended at 16:23:24.516084.
- **Retention.** Retry, paused and rewritten responses, partial streams, stale generations, pinned entries, spill, HBIN, and HAR tests checked [measurement ownership](../../../../docs/technical/traffic-metrics-and-har.md#network-conditions-observation-boundaries).

## Loopback throughput

All 20 [loopback cases](../../../../docs/technical/network-conditions.md#reproducing-fairness) passed with a 250,000 B/s limit. Every unshaped control exceeded 244 MB/s. The last column groups equal endpoint byte counts by the number of flows that achieved them. Every flow made progress.

| Direction | Connections | Flows | B/s | Absolute error | Jain | Bytes × flows |
| --- | --- | ---: | ---: | ---: | ---: | --- |
| Download | Shared | 1 | 249,994 | 0.002% | 1.00000 | 2,500,000 × 1 |
| Download | Shared | 2 | 249,995 | 0.002% | 1.00000 | 1,250,000 × 2 |
| Download | Shared | 4 | 250,239 | 0.095% | 1.00000 | 625,000 × 3, 627,500 × 1 |
| Download | Shared | 8 | 250,238 | 0.095% | 0.99999 | 312,500 × 7, 315,000 × 1 |
| Download | Shared | 16 | 249,992 | 0.003% | 0.99994 | 155,000 × 8, 157,500 × 8 |
| Download | Separate | 1 | 249,991 | 0.004% | 1.00000 | 2,500,000 × 1 |
| Download | Separate | 2 | 249,986 | 0.005% | 1.00000 | 1,250,000 × 2 |
| Download | Separate | 4 | 250,246 | 0.098% | 1.00000 | 625,000 × 3, 627,500 × 1 |
| Download | Separate | 8 | 249,979 | 0.008% | 1.00000 | 312,500 × 8 |
| Download | Separate | 16 | 249,990 | 0.004% | 0.99994 | 155,000 × 8, 157,500 × 8 |
| Upload | Shared | 1 | 249,996 | 0.002% | 1.00000 | 2,500,000 × 1 |
| Upload | Shared | 2 | 249,989 | 0.004% | 1.00000 | 1,250,000 × 2 |
| Upload | Shared | 4 | 250,236 | 0.095% | 1.00000 | 625,000 × 3, 627,500 × 1 |
| Upload | Shared | 8 | 249,988 | 0.005% | 1.00000 | 312,500 × 8 |
| Upload | Shared | 16 | 249,990 | 0.004% | 0.99994 | 155,000 × 8, 157,500 × 8 |
| Upload | Separate | 1 | 250,235 | 0.094% | 1.00000 | 2,502,500 × 1 |
| Upload | Separate | 2 | 248,496 | 0.602% | 1.00000 | 1,242,500 × 2 |
| Upload | Separate | 4 | 249,985 | 0.006% | 1.00000 | 625,000 × 4 |
| Upload | Separate | 8 | 249,999 | 0.000% | 1.00000 | 312,500 × 8 |
| Upload | Separate | 16 | 246,243 | 1.503% | 0.99994 | 152,500 × 7, 155,000 × 9 |

Virtual-clock tests cover first service within one rotation, cancellation without a debit, idle redistribution, and shared capacity across profile edits.

## Desktop and lifecycle

- Native Windows checks used isolated application data and left the system proxy off. The gauge restored a minimized editor with its draft intact. A saved 3G rule survived reopening. Off during a 6 MiB download released the wait and all 6,291,456 bytes arrived.
- Cancel preserved the draft and both windows. Apply on the next quit completed shutdown. Restart guards ran in tests without installing an update.
- English and Simplified Chinese renders covered light and dark themes, narrow and normal layouts, invalid input, and pending writes. Both inspectors kept Size immediately below Timeline and the original HTTP total when simulation updates arrived.

Native acceptance covers Windows only. The receive windows protect client-facing streams. An upstream peer can still limit progress.
