# Spec Delta

## ADDED Requirements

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
