# Spec Delta

## ADDED Requirements

### Requirement: Quick rewrite and breakpoint toggles
The capture toolbar SHALL provide quick icon buttons for Rewrite Rules and Breakpoints in the quick-settings bar. Both controls SHALL reflect saved rule state immediately after the main window opens without requiring the user to visit their sidebar sections first. Primary activation SHALL toggle each feature's master switch, and disabling Breakpoints while exchanges are waiting SHALL atomically disable breakpoints and execute all waiting exchanges.

#### Scenario: Toggling rewrite rules master switch
- **WHEN** the user activates the Rewrite Rules toolbar button while saved rules are ready
- **THEN** the rewrite master switch toggles and persists immediately, and the button state and tooltip update to match

#### Scenario: Disabling breakpoints with waiting exchanges
- **WHEN** breakpoints are enabled, one or more exchanges are paused in the breakpoint queue, and the user activates the Breakpoints toolbar button
- **THEN** breakpoints are atomically disabled and every waiting exchange is executed unchanged, rather than remaining paused in the queue

#### Scenario: Disabling breakpoints without waiting exchanges
- **WHEN** breakpoints are enabled, no exchanges are paused, and the user activates the Breakpoints toolbar button
- **THEN** the breakpoint master switch turns off and persists immediately

#### Scenario: Visual state and enabled counts
- **WHEN** the user views or hovers the Rewrite Rules or Breakpoints toolbar button in either theme and interface language
- **THEN** the control distinguishes master-off from master-on, and its concise tooltip reports the master state and the enabled-versus-total saved rule count (including when the master switch is on with zero enabled rules)

#### Scenario: Rules unavailable or mutation pending
- **WHEN** rules have not finished loading, failed to load, or a rule mutation is already in progress
- **THEN** activating the toolbar button does not issue a conflicting write, and any persistence failure reports an error while keeping the authoritative saved state

### Requirement: Quick rule selection menus
Right-clicking or pressing the context-menu key (`Menu` or `Shift+F10`) on the Rewrite Rules or Breakpoints toolbar button SHALL open a bounded scrollable menu containing the master switch, every saved rule in execution order as a stay-open checkbox item, and a navigation action to open the corresponding sidebar section.

#### Scenario: Toggling multiple saved rules without closing the menu
- **WHEN** the user opens the Rewrite Rules or Breakpoints toolbar menu and toggles two saved rule checkboxes in sequence
- **THEN** each change persists immediately, the menu remains open between toggles, and the toolbar and sidebar views reflect the updated states

#### Scenario: Toggling rules while the master switch is off
- **WHEN** the master switch is off and the user opens the toolbar context menu
- **THEN** the master toggle item appears unchecked, the menu still allows checking or unchecking available saved rules, and the master switch stays off until the user enables it

#### Scenario: Unavailable rules and unsaved drafts
- **WHEN** the ruleset contains a saved rule with an unavailable reason and an unsaved new draft
- **THEN** the unavailable saved rule appears in the menu in order as disabled, and the unsaved draft is omitted from the menu

#### Scenario: Empty ruleset still opens menu
- **WHEN** no saved rules exist and the user opens the Rewrite Rules or Breakpoints toolbar context menu
- **THEN** the menu opens with a disabled empty-state message and the navigation action to open the corresponding sidebar section

#### Scenario: Breakpoints menu while exchanges are waiting
- **WHEN** one or more exchanges are waiting in the breakpoint queue and the user opens the Breakpoints toolbar context menu
- **THEN** disabling breakpoints from the menu atomically disables breakpoints and executes all waiting exchanges

#### Scenario: Navigating to the management section
- **WHEN** the user selects the navigation item at the bottom of the Rewrite Rules or Breakpoints toolbar menu
- **THEN** the menu closes and FlowLens switches to the corresponding Rewrite Rules or Breakpoints sidebar section

#### Scenario: Staying open during rule persistence
- **WHEN** the user toggles a rule checkbox inside the toolbar context menu while the write completes asynchronously
- **THEN** the menu remains open without dimming items or moving focus, ignores conflicting clicks while busy, and updates the checkbox to the authoritative persisted state on completion or failure
