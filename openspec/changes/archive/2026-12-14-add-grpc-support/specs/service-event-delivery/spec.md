# Spec Delta

## ADDED Requirements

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
