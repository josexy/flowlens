# Spec Delta

## MODIFIED Requirements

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
