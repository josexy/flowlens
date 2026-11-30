# Spec Delta

## ADDED Requirements

### Requirement: Title bar proxy control
The main window's global title bar SHALL right-align a compact, fixed-width, icon-only grouped proxy control: Start Proxy when stopped, Pause paired with Stop Proxy while recording, and Resume paired with Stop Proxy while paused. Pending operations SHALL disable conflicting actions, and proxy status and listening address SHALL appear via the bottom-left status bar indicator.

#### Scenario: Starting the proxy
- **WHEN** the user starts the proxy with a valid configuration from any workbench section
- **THEN** the control switches to Pause paired with Stop Proxy, the bottom-left status bar icon reflects the running state with the listening address in its tooltip, and recording is enabled

#### Scenario: Start failure
- **WHEN** the proxy cannot start, such as when the port is in use
- **THEN** the error is shown and the proxy control and status bar indicator stay in the stopped state

#### Scenario: Stop from the grouped control
- **WHEN** the user activates the Stop Proxy icon button beside Pause or Resume while recording is active or paused
- **THEN** the proxy stops and the control returns to Start Proxy without clearing existing traffic

#### Scenario: Accessible proxy control
- **WHEN** the user operates the control by keyboard in either theme and interface language
- **THEN** its Pause/Resume and Stop Proxy buttons are separately focusable, clearly named, and perform the same operations as pointer activation

## REMOVED Requirements

### Requirement: Proxy control
**Reason**: The text-labeled split button with a single-item Stop Proxy dropdown is replaced by a compact icon-only grouped control in the global title bar that places Stop Proxy directly beside Pause/Resume without an extra menu step.
**Migration**: Replaced by `Title bar proxy control`.

## MODIFIED Requirements

### Requirement: Quick proxy settings
The main window's global title bar SHALL let the user change proxy mode, listening host, port, upstream proxy disabling, HTTP/2 disabling, anti-cache, anti-compression, TLS verification skipping, and domain include and exclude filters from every workbench section.

#### Scenario: Invalid port
- **WHEN** the user enters a port outside 1 to 65535
- **THEN** the value is rejected with a message and the saved port is unchanged

#### Scenario: Domain filters
- **WHEN** the user saves domain filters
- **THEN** the title bar control reflects the active filter state and count in its tooltip and new traffic follows the filters

#### Scenario: Switching away from Capture
- **WHEN** the user switches to Rewrite Rules, Python Plugins, or Memory Statistics
- **THEN** the quick proxy settings and split proxy control remain visible and operable in the title bar, and no duplicate proxy toolbar row appears above the workspace tabs

### Requirement: DNS cache control
The main window's global title bar SHALL let the user enable the shared DNS cache, set a duration from 1 to 3600 seconds, apply it, and clear it.

#### Scenario: Invalid duration
- **WHEN** the user enters a duration outside 1 to 3600
- **THEN** the value is rejected and the applied configuration is unchanged

#### Scenario: Clearing the cache
- **WHEN** the user clears the DNS cache
- **THEN** cached records are removed without interrupting existing connections

### Requirement: Managed system proxy control
On Windows and macOS the main window's global title bar SHALL toggle the system proxy to the active listener, and on Linux the control SHALL NOT be shown.

#### Scenario: Unsupported mode on Windows
- **WHEN** the proxy mode is SOCKS5 on Windows
- **THEN** the system proxy control is disabled with an explanation

#### Scenario: Listener on all interfaces
- **WHEN** the listener host is `ALL`
- **THEN** the system proxy points to `127.0.0.1`

### Requirement: Capture session management
The capture workspace SHALL let the user clear live traffic from an icon button placed to the right of the live capture filter bar's search box, set a session alias, and restart capture with Save and Restart or Discard and Restart when records exist. Saved history filter bars SHALL omit the live Clear Traffic button.

#### Scenario: Clearing live traffic from the filter bar
- **WHEN** the live capture tab is active and has captured entries and the user activates the Clear Traffic button beside the search box
- **THEN** live captured traffic is cleared and the button becomes disabled when the live list is empty

#### Scenario: Saved history filter bar omits Clear Traffic
- **WHEN** the user views a saved history session
- **THEN** the filter bar shows the type tabs and search box without the live Clear Traffic button

#### Scenario: Restart with records
- **WHEN** the user restarts capture while the session has records
- **THEN** FlowLens asks whether to save or discard them before starting a new session
