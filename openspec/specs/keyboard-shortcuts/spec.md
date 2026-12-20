# keyboard-shortcuts Specification

## Purpose
Defines the in-application keyboard commands, how they are scoped and customized, and the optional system-wide shortcuts.

## Requirements

### Requirement: Default command bindings
FlowLens SHALL provide these default bindings: Save `Primary+S`; Open Settings `Primary+,`; the seven workbench sections `Primary+1` through `Primary+6` for existing sections plus `Primary+7` for Breakpoints; New HTTP `Primary+N`; New WebSocket `Primary+Shift+N`; Close Tab `Primary+W`; Next and Previous Tab `Control+Tab` and `Control+Shift+Tab`; Send `Primary+Enter`; Focus Filter `Primary+F`.

#### Scenario: Primary modifier on macOS
- **WHEN** FlowLens runs on macOS
- **THEN** `Primary` means Command in behavior and in displayed labels

#### Scenario: Primary modifier elsewhere
- **WHEN** FlowLens runs on Windows or Linux
- **THEN** `Primary` means Control in behavior and in displayed labels

#### Scenario: Existing section bindings preserved alongside Breakpoints
- **WHEN** the user opens FlowLens with default shortcuts
- **THEN** Capture through Memory Statistics retain `Primary+1` through `Primary+6`, Breakpoints is bound to `Primary+7`, and the Breakpoints Executor window binds no application shortcuts

#### Scenario: Optional shortcut for a new gRPC request
- **WHEN** the user opens Settings > Shortcuts with default bindings
- **THEN** New gRPC Request appears under Workspace Tabs with no binding
- **AND** assigning an application shortcut shows it in the New menu and lets the user open a blank gRPC tab without starting a call

### Requirement: Command scoping
A shortcut SHALL run only while a FlowLens window has focus and an enabled handler exists for the current page, tab, and modal state. Each activation SHALL resolve the current binding, eligibility and target at the time of the key press and run at most one matching handler. Hidden or closed views SHALL NOT retain active commands.

#### Scenario: Blocked by a modal
- **WHEN** a modal dialog is open and the user presses the binding of a command that modals block
- **THEN** the command does not run

#### Scenario: No handler on the page
- **WHEN** the user presses the Send binding on a page with no active request
- **THEN** nothing is sent and the key press retains its normal behavior

#### Scenario: Switch between request tabs repeatedly
- **WHEN** two HTTP tabs have different drafts, the user switches between them repeatedly and presses the Send binding once in the active body editor
- **THEN** only the active tab sends its own current request and it sends once

#### Scenario: Rebind while a window stays open
- **WHEN** the user saves a different binding for a command and returns to a window that was already open
- **THEN** the old binding no longer invokes that command, the new one invokes it once when eligible, and hints reflect the saved binding
- **AND** clearing that binding and reopening the window leaves the command unbound

#### Scenario: Recording ends or is canceled
- **WHEN** the user starts shortcut recording, presses a key that would invoke an application command, and later exits recording
- **THEN** recording does not invoke the command, and normal dispatch resumes only under the effective configuration and active focus rules

#### Scenario: A secondary window is recreated
- **WHEN** Settings closes and opens again and the user invokes an eligible Save command in it
- **THEN** the current window receives one save action and neither the previous instance nor the main workbench receives it

### Requirement: Editable control precedence
Text inputs and code editors SHALL keep their own key behavior unless the command explicitly allows running while editing.

#### Scenario: Blocked in a text field
- **WHEN** focus is in a text input and the user presses the New HTTP binding
- **THEN** no tab is created

#### Scenario: Allowed while editing
- **WHEN** focus is in the request body editor and the user presses the Send binding
- **THEN** the active request is sent

### Requirement: Shared command behavior
A shortcut SHALL perform the same operation as the matching button or menu item.

#### Scenario: Saving through the shortcut
- **WHEN** the user presses the Save binding on a dirty rewrite rule
- **THEN** the rule is saved exactly as with the Save button

### Requirement: Customizing bindings
Settings SHALL let the user search commands, record or clear a single-step binding per command, and restore one or all commands to defaults. The Stop Proxy menu SHALL omit shortcut hints even when Toggle Proxy has a binding, without changing shortcut behavior.

#### Scenario: Conflicting binding
- **WHEN** the user records a binding already used by another command
- **THEN** FlowLens asks whether to replace it, confirming clears the binding from the other command, and canceling changes neither command

#### Scenario: Cleared binding
- **WHEN** the user clears a binding and saves
- **THEN** that command has no binding, including after restart

#### Scenario: Labels follow customization
- **WHEN** a binding is changed
- **THEN** menus and tooltips that display shortcut hints show the new binding

#### Scenario: Stop Proxy menu omits shortcut hints
- **WHEN** the user opens the proxy dropdown while recording is active or paused, with or without a Toggle Proxy binding
- **THEN** Stop Proxy shows its power icon and localized label without shortcut keycaps
- **AND** selecting it still stops the proxy, and configured application or global Toggle Proxy bindings retain their start/stop behavior

### Requirement: System-wide shortcuts
FlowLens SHALL offer optional system-wide shortcuts for showing the main window and toggling the proxy, disabled by default.

#### Scenario: Global shortcut while unfocused
- **WHEN** a system-wide shortcut for showing the main window is configured and pressed while another application is focused
- **THEN** the main window is shown and focused

#### Scenario: Rapid toggle
- **WHEN** the toggle-proxy shortcut is pressed repeatedly within 250 milliseconds
- **THEN** the proxy toggles once

### Requirement: System shortcut registration safety
A system-wide shortcut SHALL be registered with the operating system before it is persisted, and failures SHALL be reported without changing the saved configuration.

#### Scenario: Registration failure
- **WHEN** the operating system rejects a system-wide shortcut
- **THEN** the failure is shown, previously working registrations remain active, and the saved configuration is unchanged

#### Scenario: Unsupported session
- **WHEN** the desktop session offers no system-wide shortcut support
- **THEN** the unsupported state is shown in Settings and the rest of FlowLens works normally

### Requirement: Independent recording command
FlowLens SHALL expose a configurable in-application Toggle Recording command with no default binding. It SHALL pause or resume admission of captured exchanges only while the proxy is running and no conflicting proxy operation is pending. Existing application and global Toggle Proxy commands SHALL continue to start and stop the listener.

#### Scenario: Recording shortcut
- **WHEN** the user invokes Toggle Recording on a page exposing the proxy toolbar while the proxy is running
- **THEN** it performs the same pause or resume action as the primary split button without stopping the proxy

#### Scenario: Stopped proxy
- **WHEN** Toggle Recording is invoked while the proxy is stopped
- **THEN** the proxy remains stopped and the command does not run

#### Scenario: Existing proxy binding
- **WHEN** the user invokes an existing Toggle Proxy binding while recording is paused
- **THEN** the proxy stops, rather than resuming recording
