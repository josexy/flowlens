# localization Specification

## Purpose
Defines the languages FlowLens is presented in and how interface text follows the user's language choice across windows.

## Requirements

### Requirement: Supported languages
FlowLens SHALL present all interface text in Chinese and English, defaulting to Chinese.

#### Scenario: Fresh installation
- **WHEN** FlowLens starts with no saved language
- **THEN** the interface is shown in Chinese

#### Scenario: Built-in control text
- **WHEN** the language is English
- **THEN** text supplied by interface components, such as empty states and picker labels, is also English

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

### Requirement: Complete translations
Every interface message SHALL exist in both languages with matching placeholders.

#### Scenario: Catalog check
- **WHEN** the localization check runs
- **THEN** it fails if a message is missing from either language or the placeholders of its translations differ

### Requirement: Localized Python API help
The Python plugin API help SHALL be available in both languages.

#### Scenario: Help in English
- **WHEN** the language is English and the user opens Python API help
- **THEN** descriptions are shown in English

### Requirement: Backend error presentation
Messages shown for known backend failures SHALL use the current language, and unknown errors SHALL show the original error text.

#### Scenario: Unknown backend error
- **WHEN** an operation fails with an error that has no translated message
- **THEN** a translated summary is shown together with the original error text
