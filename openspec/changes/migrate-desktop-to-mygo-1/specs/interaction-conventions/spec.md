# Spec Delta

## ADDED Requirements

### Requirement: Current committed edits at action time
Where editing supports undo or redo, the visible committed value SHALL drive validation, derived fields, dirty indicators and subsequent actions. Initial population or a programmatic refresh SHALL NOT count as a user action. Existing commit, cancel and composition rules continue to determine when an edit takes effect.

#### Scenario: Undo immediately before saving
- **WHEN** the user edits a saved field in Settings and undoes the edit back to its saved value with no other pending changes
- **THEN** that field is clean and closing the window does not ask to discard the undone edit
- **AND** redoing the edit before closing marks the change pending again

#### Scenario: Redo immediately before sending
- **WHEN** the user edits an HTTP request URL, undoes and redoes the edit, then immediately invokes Send
- **THEN** URL, query rows, validation and the request submitted to the sender agree on the last committed edit
- **AND** only the explicit Send action initiates a request

#### Scenario: Composition in an editable grid
- **WHEN** Enter confirms a Chinese input method composition inside a grid cell
- **THEN** the cell stays in edit mode and no enclosing form is submitted
- **AND** Escape outside composition cancels the edit according to the cell's existing rules

#### Scenario: Loading a saved value
- **WHEN** a page or dialog opens, reopens or receives a saved switch value or selection
- **THEN** showing that value alone causes no user edit, save, deletion, proxy toggle or rule execution

### Requirement: Live overlay targets
A menu or dialog SHALL act only on its intended target. Dismissal SHALL restore focus to a surviving trigger or an operable fallback in the active scope. Background controls SHALL remain inaccessible while a blocking dialog is open.

#### Scenario: Trigger disappears during a menu
- **WHEN** a menu's row is removed or leaves its virtual viewport and another row occupies that position
- **THEN** the old menu closes without acting on the replacement row
- **AND** keyboard navigation remains available on the surviving surface

#### Scenario: Menu inside a dialog
- **WHEN** a user types in an open menu filter within a modal dialog and dismisses the menu
- **THEN** typing reaches the filter, the dialog remains open and keyboard focus returns inside the dialog
- **AND** the same keystrokes do not activate the workbench behind the dialog
