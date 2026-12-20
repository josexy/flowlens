# Spec Delta

## MODIFIED Requirements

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
