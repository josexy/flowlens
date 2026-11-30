# Spec Delta

## ADDED Requirements

### Requirement: Unified custom title bar
FlowLens SHALL always use a custom title bar on every window, with minimize, maximize, and close controls on Windows and Linux, native controls on macOS, and a draggable blank region. The main window title bar SHALL omit the app title text, show only the app icon on Windows and Linux, and right-align global proxy controls across every section; secondary windows SHALL show their window title.

#### Scenario: Main window custom title bar on Windows and Linux
- **WHEN** the main window opens on Windows or Linux
- **THEN** its title bar shows only the app icon on the left without the application title text, keeps a continuous draggable blank region, right-aligns the global proxy controls separated from the minimize, maximize, and close buttons, and remains visible across every workbench section

#### Scenario: Main window custom title bar on macOS
- **WHEN** the main window opens on macOS
- **THEN** its title bar keeps the native window controls on the left without drawing custom window buttons or the application title text, preserves a draggable blank region, and right-aligns the global proxy controls

#### Scenario: Secondary windows keep titled custom title bars
- **WHEN** the user opens Settings or Software Update
- **THEN** the secondary window draws a custom title bar showing its window title and platform-appropriate window controls

#### Scenario: Legacy system title bar setting on startup
- **WHEN** FlowLens starts with persisted window settings containing the legacy system title bar mode
- **THEN** FlowLens opens every window with the custom title bar without error

## MODIFIED Requirements

### Requirement: Status bar
The status bar SHALL show an icon-only proxy status indicator at the bottom-left, the current traffic total and selection count in the center, and the detail layout toggle, environment information, the GitHub project link, and the update control on the right. The proxy status icon SHALL reflect stopped, running-recording, and running-paused states by color without adjacent port or address text, show the status and listening address in its tooltip, and copy the address when clicked while running.

#### Scenario: Selection count
- **WHEN** the user selects rows in the traffic table
- **THEN** the status bar shows the total entry count and the selected count

#### Scenario: Environment information
- **WHEN** the user opens environment information
- **THEN** the app version, Go version, build commit, and platform are shown

#### Scenario: Stopped proxy status indicator
- **WHEN** the proxy is not running
- **THEN** the bottom-left status bar icon shows the stopped color without address or port text, its tooltip states that the proxy is not running, and clicking it does not copy an address

#### Scenario: Running proxy status indicator and copy
- **WHEN** the proxy is running and recording and the user hovers or clicks the bottom-left status bar icon
- **THEN** the icon shows the running color without adjacent address or port text, its tooltip shows the formatted listening address and copy hint, and clicking copies that address to the clipboard with a confirmation notification

#### Scenario: Paused proxy status indicator and copy
- **WHEN** the proxy is running with recording paused and the user hovers or clicks the bottom-left status bar icon
- **THEN** the icon shows the paused color without adjacent address or port text, its tooltip indicates paused recording with the formatted listening address, and clicking still copies that address to the clipboard

## REMOVED Requirements

### Requirement: Title bar modes
**Reason**: System title bar mode is removed so the main window can embed global proxy controls directly inside one unified custom title bar without maintaining a separate fallback bar or restart-deferred frame switching.
**Migration**: Every window now uses the custom title bar defined in `Unified custom title bar`. Existing databases with a persisted system title bar mode value load cleanly and automatically open with the custom title bar.
