# desktop-shell Specification

## Purpose
Defines the FlowLens application frame: its windows, workbench layout, tray presence, single-instance behavior, startup failure recovery, and how it closes and quits.

## Requirements

### Requirement: Self-contained native interface
FlowLens SHALL render every window with native UI and SHALL NOT require a web view, a Node.js runtime, or a local web server.

#### Scenario: Running without web runtimes
- **WHEN** FlowLens starts on a machine with no Node.js and no web view runtime
- **THEN** the main window and every secondary window open and work

### Requirement: Workbench layout
The main window SHALL show a primary sidebar with Capture, Categories, API Collections, Rewrite Rules, Breakpoints, Python Plugins, and Memory Statistics sections, a resizable secondary sidebar, a content area, and a status bar.

#### Scenario: Switching sections
- **WHEN** the user selects a section in the primary sidebar
- **THEN** the secondary sidebar and content area show that section and the previously open section's selection is retained when the user returns

#### Scenario: Collapsing the secondary sidebar
- **WHEN** the user collapses the secondary sidebar
- **THEN** the content area takes the freed space and the sidebar can be expanded again to its previous width

### Requirement: Workspace tabs preserve sidebar navigation
Activating a workspace tab by pointer or shortcut, or closing a history tab, SHALL preserve the selected sidebar section, secondary sidebar visibility, and width. Capture and history tabs SHALL still update the selected traffic source, including the Capture sidebar selection and Categories content. Explicit sidebar navigation SHALL retain its existing behavior.

#### Scenario: Switching traffic tabs with Categories open
- **WHEN** the user switches between history and live capture tabs while Categories is selected
- **THEN** Categories stays selected and displays the active traffic source
- **AND** the Capture sidebar selection matches that source when the user returns to it

#### Scenario: Switching tabs with another sidebar selected
- **WHEN** the user switches workspace tabs with API Collections selected
- **THEN** API Collections stays selected

#### Scenario: Switching tabs with the sidebar collapsed
- **WHEN** the user switches workspace tabs while the secondary sidebar is collapsed
- **THEN** the sidebar stays collapsed and retains its width

#### Scenario: Closing history
- **WHEN** the history tab is closed, whether active or inactive
- **THEN** its data is released, any history traffic selection falls back to live capture, and sidebar navigation stays unchanged

#### Scenario: Explicit capture navigation
- **WHEN** the user opens Capture through the primary sidebar and selects its live capture item
- **THEN** the Capture sidebar is shown and the live capture tab becomes active

### Requirement: Status bar
The status bar SHALL show the current traffic total and selection count and provide the detail layout toggle, environment information, the GitHub project link, the update control, and a paused-breakpoint indicator when exchanges are waiting or the breakpoint queue cap is reached.

#### Scenario: Selection count
- **WHEN** the user selects rows in the traffic table
- **THEN** the status bar shows the total entry count and the selected count

#### Scenario: Environment information
- **WHEN** the user opens environment information
- **THEN** the app version, Go version, build commit, and platform are shown

#### Scenario: Paused breakpoint indicator
- **WHEN** one or more exchanges are waiting in the breakpoint queue
- **THEN** the status bar displays the waiting count badge, and activating it opens and focuses the Breakpoints Executor window

### Requirement: Single running instance
FlowLens SHALL run one instance per build mode, and launching it again SHALL restore and focus the existing main window.

#### Scenario: Second launch
- **WHEN** FlowLens is running with its main window hidden and the user launches it again
- **THEN** no second instance remains and the existing main window is shown and focused

### Requirement: Database opens after the instance guard
FlowLens SHALL acquire the single-instance guard before opening its database.

#### Scenario: Second launch does not touch the database
- **WHEN** a second instance starts while the first is running
- **THEN** the second instance exits without opening the database

### Requirement: Main window close behavior
Closing the main window SHALL follow the user's setting: hide to the tray by default, or quit the application.

#### Scenario: Hide to tray
- **WHEN** close behavior is hide to tray and the user closes the main window
- **THEN** settings are saved, the window hides, and capture keeps running

#### Scenario: Quit on close
- **WHEN** close behavior is quit and the user closes the main window
- **THEN** the application begins its normal shutdown

#### Scenario: Tray unavailable
- **WHEN** the tray icon could not be created and the user closes the main window with hide to tray selected
- **THEN** the application begins its normal shutdown instead of leaving a hidden process with no way to reopen it

### Requirement: System tray
FlowLens SHALL provide a tray icon that restores the main window on click and offers a menu with Open Main Window and Close actions in the current language.

#### Scenario: Restoring from the tray
- **WHEN** the user clicks the tray icon while the main window is hidden or minimized
- **THEN** the main window is shown and focused

#### Scenario: Quitting from the tray
- **WHEN** the user chooses Close from the tray menu
- **THEN** the application begins its normal shutdown

### Requirement: Graceful shutdown
On quit, FlowLens SHALL show a shutdown indicator in the main window, save settings, and stop updates, rule loading, active breakpoints, global shortcuts, memory monitoring, history maintenance, proxy services, and Python workers before exiting, aborting waiting breakpoints before stopping proxy services.

#### Scenario: Quit while capturing
- **WHEN** the user quits while the proxy is running with a managed system proxy
- **THEN** capture stops, the managed system proxy is restored unless it was changed externally, and the process exits

#### Scenario: Quit with waiting breakpoints after confirmation
- **WHEN** shutdown begins while exchanges remain paused in the breakpoint broker
- **THEN** breakpoint shutdown aborts and releases waiting exchanges before proxy shutdown runs so shutdown does not deadlock

#### Scenario: Repeated quit requests
- **WHEN** a quit request arrives while shutdown is already in progress
- **THEN** shutdown continues once and no additional confirmation is shown

### Requirement: Quit guards for unsaved work
FlowLens SHALL NOT quit or restart for an update while unsaved Settings, rewrite-rule drafts, breakpoint-rule drafts, Network Conditions drafts, or waiting paused breakpoint exchanges exist until the user resolves them.

#### Scenario: Dirty settings at quit
- **WHEN** the user quits with unsaved changes in the Settings window
- **THEN** the Settings window is focused and asks for confirmation, and quitting proceeds only if the user confirms

#### Scenario: Dirty rewrite drafts at quit
- **WHEN** the user quits with unsaved rewrite-rule drafts
- **THEN** FlowLens offers save, discard, and cancel, and cancel keeps the application running

#### Scenario: Dirty breakpoint-rule drafts at quit
- **WHEN** the user quits or restarts for an update with unsaved breakpoint-rule drafts
- **THEN** FlowLens offers save, discard, and cancel, and cancel keeps the application running

#### Scenario: Waiting paused exchanges at quit
- **WHEN** the user quits or restarts for an update while exchanges are paused in the breakpoint queue
- **THEN** the Breakpoints Executor window is shown and focused to resolve them (Execute All, Abort All, or Cancel), and cancel keeps the application running

#### Scenario: Dirty Network Conditions draft at quit
- **WHEN** the user quits or restarts for an update with unsaved Network Conditions changes
- **THEN** FlowLens focuses the existing window and offers Apply, Discard and Cancel
- **AND** Cancel, failed validation or a failed save keeps the application running and preserves the draft, while a successful Apply or explicit Discard continues the remaining quit guards exactly once

### Requirement: Window geometry persistence
FlowLens SHALL persist the main window's size, position, and maximized state and restore them at launch, keeping the window reachable on the current displays.

#### Scenario: Restoring geometry
- **WHEN** the user resizes the main window and restarts FlowLens
- **THEN** the window opens at the saved size and position

#### Scenario: Saved position on a removed display
- **WHEN** the saved position lies outside every connected display
- **THEN** the window opens at a visible position

### Requirement: Title bar modes
FlowLens SHALL support a custom title bar and the system title bar, with the choice taking effect after restart.

#### Scenario: Custom title bar
- **WHEN** custom title bar mode is active
- **THEN** the window draws its own title bar with minimize, maximize, and close controls on Windows and Linux, keeps native window controls on macOS, and can be dragged by the title bar

#### Scenario: Changing the mode
- **WHEN** the user changes the title bar mode and saves
- **THEN** the current window keeps its mode until FlowLens restarts

### Requirement: Secondary windows
Settings, Software Update, Breakpoints Executor, Proto Library and Network Conditions SHALL each open in a dedicated window, with at most one of each open.

#### Scenario: Reopening an open window
- **WHEN** the user opens Settings while the Settings window already exists
- **THEN** the existing window is shown and focused

#### Scenario: Reopening the Breakpoints Executor window
- **WHEN** the user activates the status bar paused indicator or a paused traffic row while the Breakpoints Executor window already exists
- **THEN** the existing Breakpoints Executor window is shown and focused without creating a duplicate window

#### Scenario: Reopening the Proto Library window
- **WHEN** the user opens the Proto Library from the gRPC client or an inspector while the library is open
- **THEN** the existing window is restored if minimized and focused without clearing its search, selection or current work
- **AND** both windows remain independently usable

#### Scenario: Quit during a Proto Library write
- **WHEN** the user quits or restarts for an update while the Proto Library is saving a change
- **THEN** shutdown waits for the write to succeed
- **AND** a failed write leaves the application open and brings the library forward with the error

#### Scenario: Reopen Network Conditions
- **WHEN** the user opens Network Conditions again while it is visible, hidden or minimized
- **THEN** the same window is restored and focused with its tab, selected rule and draft intact
- **AND** the window is nonmodal so that the user can keep inspecting or sending requests in the main window

#### Scenario: Edit while the toolbar changes
- **WHEN** a quick action from the main window succeeds while a Network Conditions draft exists
- **THEN** the window shows the newly applied state and preserves the draft, disclosing the conflict before an older draft can replace the newer configuration

#### Scenario: Close Network Conditions
- **WHEN** the user closes the window with a dirty draft
- **THEN** FlowLens offers Apply, Discard and Cancel and keeps the window open on cancellation or failure
- **AND** closing a clean window or discarding a draft leaves the applied policy in force, and reopening reads the latest saved state

#### Scenario: Close or quit during a Network Conditions write
- **WHEN** the user closes the window, quits or restarts for an update while a configuration write is in progress
- **THEN** the operation waits for the outcome, a failure keeps the application open with a visible error and any draft, and success continues the requested operation once subject to remaining guards

#### Scenario: Change theme or language while editing
- **WHEN** the user changes appearance or interface language while configuring simulation
- **THEN** controls and labels update, the active editor retains its contents and focus, and closing the window releases its subscriptions without disabling the policy

### Requirement: Startup failure reporting
When startup fails after the single-instance lock, FlowLens SHALL keep running and show a startup failure window with the failed step and its error instead of exiting. The window SHALL offer Retry, which runs the whole startup sequence again, Open Log Folder, and Quit. The failure SHALL always be written to the log file, even when saved settings turn logging off.

#### Scenario: Database cannot be opened
- **WHEN** the application database cannot be opened at startup
- **THEN** the error is logged and the startup failure window shows the failed step and its error

#### Scenario: Retry succeeds
- **WHEN** the user selects Retry and startup now succeeds
- **THEN** the main window opens and replaces the startup failure window

### Requirement: Shutdown indicator content
While FlowLens shuts down, the main window SHALL show a non-dismissible indicator with the shutdown title, the description "Saving data, please wait…" in the current language, and a spinner. It SHALL block input to the workbench until the process exits.

#### Scenario: Quitting from the tray
- **WHEN** the user quits FlowLens from the tray while data is being saved
- **THEN** the main window shows the shutdown title, the saving description, and a spinner, and ignores clicks on the workbench

### Requirement: Available update indicator
When a release is available, the status bar SHALL show a 24×24 download icon button with a notification dot and preserve the centered traffic counter. It SHALL provide a localized accessible label and tooltip containing the version with a v prefix when known and open Software Update on activation. Other update phases SHALL retain their existing icon controls.

#### Scenario: Available release in either theme
- **WHEN** a newer release is available in light or dark appearance
- **THEN** the primary-colored icon and green top-right dot with a background-colored ring are distinct against the status bar, the button provides hover and pressed feedback, and hovering shows the version in its tooltip

#### Scenario: Notification dot interaction
- **WHEN** the available-update indicator is rendered
- **THEN** the dot ignores input and is hidden from assistive technology, and clicking it activates the update button

#### Scenario: Missing release version
- **WHEN** available state has no release or an empty version
- **THEN** the control still opens Software Update and uses the localized available-update label without a fabricated version

### Requirement: Current state in idle and restored windows
Each visible window SHALL reflect changes to the state it displays without requiring a click, resize, page switch or unrelated input. Restoring a hidden window or reopening a secondary window SHALL show current shared state without replaying completed actions or transferring pending window-local work from a closed instance.

#### Scenario: An update finishes while the workbench is idle
- **WHEN** a background update check finds a new release while the main window and Software Update are visible and the user provides no input
- **THEN** the status control and Software Update show the same available release
- **AND** observing that result starts no additional check or installation

#### Scenario: Traffic progresses while hidden
- **WHEN** the main window is hidden to the tray during capture, traffic arrives, and the user restores the window
- **THEN** the active traffic source, counts and controls reflect the latest applied updates under the existing filtering and reading-position rules
- **AND** restoring the window neither restarts capture nor duplicates an event or notification

#### Scenario: A window is replaced during a read
- **WHEN** Settings closes during a window-specific log read, opens again, and the old read completes
- **THEN** the former window's result cannot replace the new contents, show a notification there or move focus

#### Scenario: An application operation outlives its window
- **WHEN** Software Update closes and reopens during an installation
- **THEN** the reopened window displays the current operation and its latest progress
- **AND** the existing installation, cancellation and guarded restart behavior continues exactly once

### Requirement: Traffic overview controls in the status bar
The bottom status bar SHALL show independent Traffic distribution and Traffic timeline icon toggles, in that order immediately before Environment, only while the active content is a Capture or History table. Each SHALL indicate its pressed state, provide a localized tooltip and accessible name, and support pointer and keyboard activation. Closing a panel from its header SHALL update the same toggle.

#### Scenario: Switch each panel independently
- **WHEN** the user turns on both panels and closes distribution from its header
- **THEN** only the timeline toggle remains pressed and the distribution toggle can reopen its panel
- **AND** the centered total and selection count, paused-breakpoint indicator, environment, project, update and detail layout actions remain usable in the same bar

#### Scenario: Follow the active content
- **WHEN** the user views a history with Categories selected, switches to a request editor and then returns to Capture
- **THEN** the controls appear for History, disappear with the panels in the editor and return with their saved states in Capture
- **AND** switching the sidebar alone does not hide the controls while a traffic table remains active

#### Scenario: Accessible controls
- **WHEN** the user reaches either toggle with Tab in English or Simplified Chinese and activates it with Enter or Space
- **THEN** it changes only that panel, with visible focus and distinguishable on and off states in both themes
- **AND** keyboard dismissal from a panel header returns focus to the corresponding status bar toggle
