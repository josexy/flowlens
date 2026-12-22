# Spec Delta

## ADDED Requirements

### Requirement: Network Conditions toolbar entry
The capture toolbar SHALL place a Network Conditions gauge immediately after Breakpoints. Primary activation SHALL open or focus its dedicated window and preserve the current tab, sidebar, selection and recording state. A pointer or keyboard context menu SHALL offer Off, 3G, Slow 4G, 4G, By Rules and access to full configuration.

#### Scenario: Open from the toolbar
- **WHEN** the user clicks or keyboard-activates the gauge while simulation is on or off
- **THEN** the configuration window opens or comes forward without toggling simulation or switching pages, and no new primary sidebar section is needed

#### Scenario: Select a quick profile
- **WHEN** the user opens the menu by right-click, Menu or Shift+F10 and chooses a global preset
- **THEN** one successful action selects that preset, switches to Global and enables simulation without changing saved rules
- **AND** By Rules selects and enables the saved rule configuration, and Off disables simulation while retaining the saved configuration

#### Scenario: No available rules
- **WHEN** no saved rule is both enabled and available
- **THEN** the menu indicates that By Rules has no active rules and provides access to the configuration window without falling back to Global

#### Scenario: Action cannot commit
- **WHEN** configuration is loading, unavailable or being saved
- **THEN** quick changes cannot issue conflicting writes and the user can see the reason
- **AND** a failed action reports the error and keeps the previous authoritative selection in every open window

### Requirement: Visible simulation state
The toolbar SHALL reflect the applied configuration even before the configuration window has been opened. While enabled it SHALL highlight the gauge and show a compact warning label beside the proxy status identifying the global profile or the number of enabled available rules. The status SHALL distinguish an enabled configuration on a stopped proxy from an active proxy.

#### Scenario: Pause recording or switch tabs
- **WHEN** simulation is active and the user pauses recording or views a history or editor tab
- **THEN** the toolbar still indicates the applied proxy policy without implying it affects saved records or direct sends
- **AND** disabling simulation clears the warning and active styling without changing proxy or recording state

#### Scenario: Accessible state at narrow widths
- **WHEN** the user hovers or focuses the control in either language or theme
- **THEN** the accessible name and tooltip identify the feature and state, including global rates, latency and jitter or the enabled rule count
- **AND** the compact status and proxy controls remain usable without relying on color alone or obscuring recording actions

### Requirement: Independent transport and simulation observations
A recorded shaped exchange SHALL retain its observed upstream request start, write end, first response byte and body end separately from its downstream send and actual simulation waits. Timestamps SHALL use Unix microseconds and unknown values SHALL remain `-1`. Simulation SHALL preserve the existing primary timing and size attribution for the table, timelines, histories and exports.

#### Scenario: Ordinary limited response
- **WHEN** the upstream body ends before the final downstream send
- **THEN** primary response metrics retain upstream observations, downstream completion stays unknown until its own event, and the live record stays available for that event
- **AND** forwarding waits cannot overwrite connection measurements or manufacture completion, sizes or peer acknowledgements

#### Scenario: Rewritten or paused response
- **WHEN** a shaped response is modified by Rewrite or actually paused at a response breakpoint, even if released unedited
- **THEN** primary response metrics use the existing downstream send result, the raw upstream observations remain available separately and pre-reading cannot complete the primary response
- **AND** a request pause retains upstream request metrics, while a response rule with no edit or actual pause preserves ordinary attribution

#### Scenario: Retry or early response
- **WHEN** the transport retries a limited upload or receives response bytes before upload completion
- **THEN** the first request start is preserved, superseded attempt end times, response observations and body counts cannot leak into the final attempt, and overlapping phases retain their observed order
- **AND** no synthetic wait is subtracted from the upstream timestamps or added to a derived total

#### Scenario: Partial transfer or stale observation
- **WHEN** an ordinary response fails, a released stream is canceled or a downstream send ends before delivery completes
- **THEN** upstream and downstream outcomes retain their respective evidence, with existing distinctions between cancellation, timeout, abort and truncation
- **AND** late updates after deletion, clear or capture restart cannot restore a discarded entry or attach to a reused ID

#### Scenario: Save or export
- **WHEN** a shaped exchange is spilled, saved, reopened or exported
- **THEN** the existing primary metrics, body availability, field ordering and redaction behavior remain intact
- **AND** no additional simulation detail or rule identity enters spill records, HBIN, HAR or other exports, and exchanges with simulation off retain their prior behavior
