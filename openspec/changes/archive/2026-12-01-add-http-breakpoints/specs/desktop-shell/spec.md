# Spec Delta

## MODIFIED Requirements

### Requirement: Workbench layout
The main window SHALL show a primary sidebar with Capture, Categories, API Collections, Rewrite Rules, Breakpoints, Python Plugins, and Memory Statistics sections, a resizable secondary sidebar, a content area, and a status bar.

#### Scenario: Switching sections
- **WHEN** the user selects a section in the primary sidebar
- **THEN** the secondary sidebar and content area show that section and the previously open section's selection is retained when the user returns

#### Scenario: Collapsing the secondary sidebar
- **WHEN** the user collapses the secondary sidebar
- **THEN** the content area takes the freed space and the sidebar can be expanded again to its previous width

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
FlowLens SHALL NOT quit or restart for an update while unsaved Settings, rewrite-rule drafts, breakpoint-rule drafts, or waiting paused breakpoint exchanges exist until the user resolves them.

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

### Requirement: Secondary windows
Settings, Software Update, and Breakpoints Executor SHALL each open in a dedicated window, with at most one of each open.

#### Scenario: Reopening an open window
- **WHEN** the user opens Settings while the Settings window already exists
- **THEN** the existing window is shown and focused

#### Scenario: Reopening the Breakpoints Executor window
- **WHEN** the user activates the status bar paused indicator or a paused traffic row while the Breakpoints Executor window already exists
- **THEN** the existing Breakpoints Executor window is shown and focused without creating a duplicate window
