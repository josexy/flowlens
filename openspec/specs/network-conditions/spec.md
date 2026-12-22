# network-conditions Specification

## Purpose

Reproduce slow or variable mobile connections for live HTTP traffic while preserving message integrity and sharing limited capacity across concurrent requests.

## Requirements

### Requirement: Network profiles
FlowLens SHALL offer Global and By Rules modes with the same 3G, Slow 4G, 4G and Custom profiles. Each profile SHALL specify independent download and upload ceilings, added latency and jitter. Rates use decimal units and time uses milliseconds. New installations SHALL start with simulation off.

#### Scenario: Choose a preset
- **WHEN** a user selects a built-in profile
- **THEN** the form shows the following values before application

| Profile | Download | Upload | Added latency | Jitter |
| --- | ---: | ---: | ---: | ---: |
| 3G | 500 Kbps | 500 Kbps | 400 ms | ±50 ms |
| Slow 4G | 1.6 Mbps | 750 Kbps | 150 ms | ±30 ms |
| 4G | 9 Mbps | 1.5 Mbps | 60 ms | ±10 ms |

#### Scenario: Edit the rate in either unit
- **WHEN** the user edits a preset or configures only one limited direction
- **THEN** the profile becomes Custom, 1 Mbps equals 1,000 Kbps, and each direction accepts Unlimited or a positive rate in whole Kbps after conversion
- **AND** zero latency and zero jitter allow pure bandwidth shaping, while two unlimited directions allow delay-only simulation

#### Scenario: Invalid input
- **WHEN** a rate is zero, negative, non-finite or unrepresentable, or latency or jitter is negative, fractional, overflows the supported time range or jitter exceeds latency
- **THEN** the invalid field is identified, the draft is retained and the applied configuration is unchanged

### Requirement: Applied configuration and rule editing
The Network Conditions window SHALL provide a master switch and separate Global and By Rules tabs. Users SHALL be able to apply or revert settings and create, search, reorder, enable, disable, edit and delete named rules. Saved changes SHALL be atomic, revision checked and visible to all open controls. Applied settings, mode, switches and ordering SHALL survive reopening and restart.

#### Scenario: Preview a mode change
- **WHEN** the user switches tabs, changes a preset or edits a rule
- **THEN** forwarding keeps the last applied configuration until Apply succeeds
- **AND** Apply commits the selected mode and edits together without closing the window, and Revert restores the current saved values

#### Scenario: Manage the rule list
- **WHEN** the user creates a rule or edits it by double-clicking or keyboard activation
- **THEN** an editor in the same window offers a name, HTTP method, URL pattern and profile, with new rules disabled and set to ALL by default
- **AND** Apply trims surrounding whitespace from URL patterns and retains the draft with a field error if a pattern is blank
- **AND** the unfiltered list supports drag reordering, deletion requires confirmation, and editing preserves the saved global profile

#### Scenario: Stale or failed change
- **WHEN** another control has committed a newer revision or a save fails
- **THEN** the user sees the error, the draft remains recoverable, and the attempted write cannot overwrite the last successful revision or silently re-enable simulation

#### Scenario: Unsupported saved rule or load failure
- **WHEN** one saved rule cannot be interpreted
- **THEN** it stays visible with a reason, cannot match and survives unrelated edits
- **WHEN** the saved configuration cannot be loaded
- **THEN** the error is visible and proxy startup and conflicting writes wait for a valid configuration or report failure without applying a partial one

### Requirement: Eligible proxy traffic
Simulation SHALL affect only live HTTP/1.1 and HTTP/2 exchanges parsed by the proxy, including intercepted HTTPS and streaming HTTP responses. Eligibility SHALL be independent of recording and of which client originated the exchange.

#### Scenario: Editor and Resend routing
- **WHEN** an HTTP Request Editor or Resend operation reaches the running proxy as an eligible exchange
- **THEN** that proxy passage is eligible once, and direct sends and browsing or exporting history incur no simulation

#### Scenario: Unsupported traffic
- **WHEN** a catch-all rule is enabled
- **THEN** CONNECT itself, opaque passthrough, raw TCP, WebSocket upgrades and frames, and native gRPC bypass simulation
- **AND** an eligible HTTP exchange decrypted inside a tunnel is evaluated in its own right

#### Scenario: Recording changes during a transfer
- **WHEN** recording is paused, resumed, cleared or restarted
- **THEN** existing transfers retain their policy and new eligible exchanges use the current policy
- **AND** requests admitted while recording is paused produce no capture entry, metrics or cached body

### Requirement: One policy per exchange
Global mode SHALL apply one profile to all eligible exchanges. By Rules mode SHALL select the first enabled available match in saved order using the original client method and URL, with the same method choices and anchored wildcard syntax as Breakpoints. Unmatched requests SHALL pass through without shaping. Applying a configuration SHALL affect subsequent requests, including on reused connections.

#### Scenario: Specific rule and fallback
- **WHEN** a POST matches a specific rule followed by ALL with pattern `*`
- **THEN** only the first profile applies in both directions and the catch-all covers other eligible requests
- **AND** disabling the specific rule allows subsequent matching requests to reach the fallback

#### Scenario: Mixed path encoding
- **WHEN** a request path contains both literal characters requiring escaping and existing percent escapes
- **THEN** rule selection escapes the literals while preserving the existing escapes, their case, and the original query string
- **AND** selection leaves the request URL unchanged

#### Scenario: Changes during a transfer
- **WHEN** Rewrite redirects a request, a breakpoint edits it, the transport retries it, or the saved rule is edited, moved or deleted
- **THEN** the existing exchange retains its original selection and sampled latency until completion or master disable
- **AND** a new exchange uses the latest applied mode, values and order

### Requirement: Latency and jitter
FlowLens SHALL sample one uniformly distributed whole-millisecond offset from minus jitter through plus jitter per matched exchange. It SHALL split the resulting added latency between forwarding the request and returning the final response headers, after the respective rewrite and breakpoint decisions. The request takes the lower half rounded down and the response takes the remainder.

#### Scenario: Deterministic latency and empty response
- **WHEN** a request has 401 ms latency and zero jitter and receives a 204 response
- **THEN** 200 ms is scheduled before upstream invocation and 201 ms before returning response headers, with no body charge

#### Scenario: Streaming and retries
- **WHEN** a request has 400 ms latency with 50 ms jitter, retries upstream and then receives an event stream
- **THEN** the combined scheduled delay is between 350 and 450 ms, applied once across the exchange without repeating per retry, event or body chunk
- **AND** a failed or aborted phase incurs no later delay for a phase it never reaches

### Requirement: Directional bandwidth sharing
Each limited direction SHALL share one budget across all ready exchanges in the same scope, globally or by matching rule identity, across connections and HTTP/2 streams. Upload and download SHALL be independent. Idle flows SHALL surrender unused capacity. Shaping SHALL charge only final encoded entity bytes after edits and exclude headers, trailers, transport framing and decoded inspection copies.

#### Scenario: Competing transfers
- **WHEN** 1, 2, 4, 8 or 16 equally ready long transfers compete for a fixed limit on an otherwise faster loopback path
- **THEN** aggregate steady-state throughput stays within 5% of the configured rate in each tested direction
- **AND** for two or more transfers the Jain fairness index of bytes transferred during the same steady-state interval is at least 0.95

#### Scenario: Short request and inactive sibling
- **WHEN** a short transfer joins continuous downloads or a sibling stops providing or consuming data
- **THEN** the new ready flow receives service within one fair rotation, available flows reuse spare capacity and a stalled flow cannot hold the scheduler or starve another ready flow

#### Scenario: Mixed scopes on a shared connection
- **WHEN** a shaped stream, an unmatched request and a stream matching a different rule share an HTTP/2 connection
- **THEN** each shaped stream consumes only its own rule's budget, the unmatched request incurs no simulation wait, and each ready sibling can progress while others wait or are canceled

#### Scenario: Streaming integrity
- **WHEN** a compressed upload, a replayed body, an unknown-length download, SSE or NDJSON is limited
- **THEN** each transmitted attempt is paced incrementally with bounded buffering and preserves encoded bytes, ordered fields, framing, trailers, flush behavior and end-of-stream semantics
- **AND** empty and absent bodies stay distinct, and a partial read or failure cannot appear as a completed payload

### Requirement: Release and cancellation
Switching the master off SHALL promptly release pending delay and bandwidth waits and bypass further simulation on those exchanges without canceling their network operations. Client cancellation, timeout, proxy stop and application shutdown SHALL interrupt affected waits and retire associated resources without blocking other streams.

#### Scenario: Off then on
- **WHEN** the user turns off simulation during a delay or a queued upload and immediately enables it again
- **THEN** the old exchange continues unrestricted, new exchanges use the new selection, and no waiting breakpoint is resolved by that action

#### Scenario: Cancel or stop
- **WHEN** a waiting HTTP/2 stream is canceled or times out
- **THEN** its queued work is removed, its siblings remain usable and no success is fabricated
- **WHEN** the proxy stops, restarts or the application quits
- **THEN** pending waits end, timers and workers are released, and no previous listener can spend a new listener's budget
