# Spec Delta

## MODIFIED Requirements

### Requirement: Tooltips on icon-only controls
Every icon-only control that had a tooltip in FlowLens 1.0.5 SHALL show a tooltip with the same localized text, and the bottom-left status bar proxy status icon SHALL show a localized status and address tooltip. Where a control corresponds to a command that shows its key binding, the tooltip SHALL show the resolved binding.

#### Scenario: Shortcut row actions
- **WHEN** the user hovers the clear or reset button of a shortcut row in Settings
- **THEN** a tooltip names the action and the command

#### Scenario: Toolbar control with a binding
- **WHEN** the user hovers System Proxy in the title bar proxy controls or Clear Traffic beside the live capture filter bar's search box
- **THEN** the tooltip shows the control's label and its resolved command binding

#### Scenario: Status bar proxy indicator tooltip
- **WHEN** the user hovers the bottom-left proxy status icon in the status bar
- **THEN** the tooltip shows the proxy's current state and, when running, its formatted listening address and copy hint

#### Scenario: Split proxy control
- **WHEN** the user hovers the grouped icon-only Start Proxy, Pause, Resume, or Stop Proxy button in the title bar
- **THEN** a localized tooltip shows the button's label without shortcut keys, and the buttons retain their accessible names
