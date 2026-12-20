# Spec Delta

## MODIFIED Requirements

### Requirement: Runtime language switching
Changing the language SHALL update every open window and the tray menu without a restart, and the choice SHALL persist. Relabeling SHALL preserve the active logical page, tab, selection and unsaved edits. Where the same editor remains available it SHALL retain its caret, undo history and focus within its window.

#### Scenario: Switching language
- **WHEN** the user switches from Chinese to English
- **THEN** every open window and the tray menu show English text immediately

#### Scenario: Language after restart
- **WHEN** the user has selected English and restarts FlowLens
- **THEN** the interface is shown in English

#### Scenario: Change language with an unsaved tab
- **WHEN** the user switches between English and Chinese with an active request tab containing unsaved text and a selection
- **THEN** the active tab, text, caret or selection, undo history and dirty state survive and the tab can be edited again without selecting a different field
- **AND** the language change sends no request and performs no automatic save of the draft

#### Scenario: Derived text and choices
- **WHEN** the user changes the language while a traffic filter and a saved selection are active
- **THEN** captions including counts, column headings, applicable control labels, empty states and the next opened menu use the new language
- **AND** the selected record, filter values and user-provided text remain unchanged
