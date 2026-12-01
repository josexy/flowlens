## ADDED Requirements

### Requirement: Periodic update checks
When enabled, FlowLens SHALL check for releases in the background in production and development builds. It SHALL wait 15 seconds at startup when no successful check is recorded or one is overdue, otherwise wait the remaining interval. Each scheduled attempt SHALL be followed by a full interval before retrying, including after failure.

#### Scenario: Recent successful check
- **WHEN** the last successful check was less than one interval ago
- **THEN** the next check waits the remaining interval

#### Scenario: Never checked or overdue
- **WHEN** automatic checks are enabled at startup with no recorded success or an overdue check
- **THEN** the first check waits the startup delay

#### Scenario: Live configuration
- **WHEN** the user enables automatic checks or changes the interval
- **THEN** the next check timing is recalculated without restart

#### Scenario: Disable or shut down
- **WHEN** automatic checks are disabled
- **THEN** pending timers stop and any silent check is canceled unless promoted to a manual check
- **AND** shutdown stops the scheduler and cancels and waits for active operations

### Requirement: Silent check outcomes
Background checks SHALL keep the visible phase while running, expose no cancel action, and never download or install. Errors SHALL be logged without changing visible state or the last successful check time. Successful manual and background checks SHALL record their completion time in Unix seconds.

#### Scenario: Background release discovery
- **WHEN** a background check finds a newer release
- **THEN** the shared state becomes available with that release

#### Scenario: Silent up-to-date result
- **WHEN** a background check finds no newer release
- **THEN** idle stays idle and any previous available release is cleared without an error

#### Scenario: Silent failure
- **WHEN** a background check fails or is canceled
- **THEN** the existing visible state and any available release are preserved and no successful timestamp is recorded

### Requirement: Background operation coordination
Background checks SHALL skip while shutting down, during another operation, during installation, or while an installed update awaits restart, including after a failed restart. A manual check during a silent check SHALL promote that operation without starting another. Starting an installation during a silent check SHALL cancel the silent check and proceed with installation.

#### Scenario: Promote a check
- **WHEN** the user checks while a silent check is running
- **THEN** checking and cancellation become visible immediately and completion reports available, up to date, or error normally

#### Scenario: Install during a silent check
- **WHEN** the user starts installing an available release while a silent check is running
- **THEN** the silent check is canceled and installation starts normally

#### Scenario: Installed update retained
- **WHEN** a background check is due while an update awaits restart
- **THEN** no check starts and the installed update state is retained
