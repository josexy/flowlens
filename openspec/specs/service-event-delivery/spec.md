# service-event-delivery Specification

## Purpose
Defines how backend services operate independently of the interface and how their live events reach it in order, within bounded memory, and without making windows unresponsive.

## Requirements

### Requirement: Headless backend operation
Backend services SHALL be constructible and testable without a desktop session or a graphical toolkit.

#### Scenario: Backend tests on a headless machine
- **WHEN** the backend test suite runs on a Linux machine with no display and with cgo disabled
- **THEN** services start, run, and shut down in tests without opening a window

### Requirement: Ordered live events
Live traffic events SHALL reach the interface in the order they were published.

#### Scenario: Entry followed by its patches
- **WHEN** a traffic entry and later patches to it are published in one flush interval
- **THEN** the interface applies the entry before its patches and in publication order

#### Scenario: Repeated measurements in one pending batch
- **WHEN** a newer timing update for the same request covers every earlier timing section and preserves the timing source and rule state
- **THEN** the pending batch keeps only the newer timing update at its publication position before applying event and byte limits, without counting a drop
- **AND** unrelated requests retain their relative order
- **AND** a flush, capture reset, or intervening non-timing event for that request ends the group

### Requirement: Bounded high-frequency events
Pending high-frequency events SHALL be bounded, with events beyond the bound dropped and counted per event kind.

#### Scenario: Burst exceeds the bound
- **WHEN** traffic events are published faster than the interface consumes them and the pending limit is reached
- **THEN** further high-frequency events that require additional capacity are dropped, the drop count is reported, and process memory stays within the limit

#### Scenario: Large payloads reach the byte limit first
- **WHEN** pending live body chunks reach the 4 MiB pending byte limit before the 512-event limit
- **THEN** further high-frequency events are dropped and counted for their kind, while a single event larger than the byte limit is dropped rather than delivered

#### Scenario: Recovering after drops
- **WHEN** the interface receives a report of dropped traffic events
- **THEN** it reconciles its list against a backend snapshot and converges on the backend's entries

#### Scenario: Slow interface
- **WHEN** the interface has not finished applying the previous batch of events
- **THEN** no further batch is handed to it, and events published meanwhile stay within the pending limit or are dropped and counted

#### Scenario: Prolonged interface stall
- **WHEN** the interface leaves a batch unapplied for more than two seconds while capture continues
- **THEN** elapsed time does not allow another batch into the interface queue, and both the pending event count and pending byte limits still apply

#### Scenario: Shutdown with an unapplied batch
- **WHEN** event delivery stops while the interface still holds an unapplied batch
- **THEN** shutdown returns without waiting for that batch, releases pending payloads, and does not enqueue another batch behind it

### Requirement: Lossless lifecycle events
Events that complete or reset a stream SHALL NOT be dropped by the high-frequency bound.

#### Scenario: Stream end during a burst
- **WHEN** the pending limit is reached and a request stream's end event is published
- **THEN** the end event is delivered after the stream's earlier delivered events

### Requirement: Responsive windows during backend work
Service calls that can block SHALL run off the UI thread so that windows keep responding to input.

#### Scenario: Loading a large body
- **WHEN** the user opens a traffic entry whose body takes seconds to load
- **THEN** the window keeps redrawing and accepting input and shows a loading state until the body arrives

### Requirement: Stale results are discarded
A result for an operation that has been superseded SHALL NOT replace newer state.

#### Scenario: Selection changes during a load
- **WHEN** the user selects entry A and then entry B before A's detail has loaded
- **THEN** B's detail is shown even if A's result arrives later

#### Scenario: Window closes during a load
- **WHEN** a window closes while a backend result is pending for it
- **THEN** the result is discarded without error

### Requirement: Consistent state across windows
A change made in one window or by a backend service SHALL be reflected in every open window without a restart.

#### Scenario: Settings saved
- **WHEN** the user saves settings in the Settings window
- **THEN** the main window uses the saved values

#### Scenario: Local data cleared
- **WHEN** storage cleanup clears local data
- **THEN** every open window drops the cleared entries and cached icons

### Requirement: Clean event shutdown
Event delivery SHALL stop during shutdown without blocking or delivering to closed windows.

#### Scenario: Events during shutdown
- **WHEN** services publish events after shutdown has begun
- **THEN** publishing returns without blocking and no closed window is updated

### Requirement: Operation-scoped request streams
Events of an HTTP Request Editor stream or a WebSocket Client session SHALL reach only the send or connection that started them, in publication order. Events of an operation that was stopped, replaced, or whose tab closed SHALL be discarded.

#### Scenario: Data before the send returns
- **WHEN** a streaming response publishes chunks before the call that started the send has returned to the interface
- **THEN** the chunks appear in the tab that started the send, in order, and none are lost

#### Scenario: Concurrent streams in two tabs
- **WHEN** two editor tabs stream responses at the same time
- **THEN** each tab shows only its own response body, and the end of one stream does not end the other

#### Scenario: Stopped stream
- **WHEN** the user stops a stream while its chunks are still pending delivery
- **THEN** the body keeps what was shown when Stop took effect, later chunks of that stream are discarded, and the tab is no longer streaming

#### Scenario: Sending again after Stop
- **WHEN** the user stops a stream and sends again from the same tab before the stopped stream's remaining events have been delivered
- **THEN** those events are discarded, and the tab shows only the new response

#### Scenario: Tab closed during a stream or session
- **WHEN** the user closes a tab while its stream or WebSocket session is active
- **THEN** the stream or session is disconnected, its later events are discarded without error, and no other tab changes

#### Scenario: WebSocket messages before the connection returns
- **WHEN** a WebSocket Client session receives messages before the connect call has returned to the interface
- **THEN** the session shows as connected and lists those messages in order

#### Scenario: WebSocket session closed by the server
- **WHEN** the server closes a WebSocket Client session
- **THEN** the tab shows the session as closed, further sends are refused, and late events of that session are discarded

### Requirement: Batched plugin console output
Python plugin output SHALL reach the request editor console in ordered batches applied in one interface update per 16 ms flush interval, not one update per output line, and SHALL NOT be dropped before it reaches the console.

#### Scenario: Burst of plugin output
- **WHEN** a plugin writes several thousand lines within one send
- **THEN** the console receives every line in order, subject only to its existing entry limit, and the window applies them in batches rather than redrawing once per line

#### Scenario: Output for another send
- **WHEN** plugin output arrives for an execution that no open tab is running
- **THEN** the output is discarded without changing any console

#### Scenario: Output during shutdown
- **WHEN** plugin output is still pending as event delivery stops
- **THEN** shutdown does not wait for it and no closed window is updated

### Requirement: Operation-scoped gRPC progress
Each client operation and captured RPC SHALL track its progress sequence and terminal state independently. Display updates SHALL be batched and bounded. Delayed, duplicated or dropped display notifications SHALL be recoverable from the active operation or recorded snapshot. Final and reset events SHALL survive display queue pressure. Closing a viewer SHALL release its subscription without stopping capture.

#### Scenario: Display delivery falls behind
- **WHEN** the display queue exceeds its pending event or byte budget during a sustained stream
- **THEN** the display reconciles from the latest known sequence with no duplicate or misordered messages
- **AND** delivery does not affect message order within either direction, and the final result remains visible even if no more messages arrive

#### Scenario: Start another invocation on the same tab
- **WHEN** an earlier call has been canceled and a new call starts before all previous notifications arrive
- **THEN** late replies and terminal results cannot alter the new call or reopen the old one
- **AND** messages arriving before the new start action returns are attributed to the new operation

#### Scenario: Close the inspector
- **WHEN** a user leaves an active RPC to view a different entry and later returns
- **THEN** the old view stops accumulating payloads and the new inspection obtains the current recorded state including the intervening messages

#### Scenario: Quit with in-flight work
- **WHEN** the application quits during discovery, message decoding or simultaneous streaming calls
- **THEN** cancelable work terminates, blocked sends and readers are released, and no worker waits for a closed window to consume its result
