# Spec Delta

## ADDED Requirements

### Requirement: Single application of Windows text scaling
On Windows, FlowLens SHALL apply the system text-size factor once to interface text, code and the geometry needed to use them in each window. Monitor DPI and saved interface and code font sizes SHALL remain independent of this preference.

#### Scenario: Elevated text size
- **WHEN** Windows text size is 150% and a user opens the main window and Settings at the same monitor DPI
- **THEN** a 14-unit text baseline has an effective size of 21 units before monitor DPI scaling
- **AND** table rows, custom controls, editors, menus and their pointer targets remain aligned and usable

#### Scenario: Repeated changes across displays
- **WHEN** the user changes text size from 100% to 150% to 200% and back to 100%, and moves a window between displays with different DPI
- **THEN** each change uses the original configured sizes as its baseline and returning to the original display and setting restores the original scale
- **AND** the saved font sizes are unchanged

### Requirement: Editing continuity during appearance changes
A change to appearance or a preview rollback SHALL preserve the content, selection, undo history and unsaved status of surviving editors. A control that remains focused in the active window SHALL retain its keyboard interaction.

#### Scenario: Preview and cancel with another editor open
- **WHEN** a user selects text in an unsaved request body, previews a new palette and font in Settings, then discards the preview
- **THEN** all windows return to the saved appearance and the request retains the same text, selection and unsaved status
- **AND** returning to the editor allows the previous edit to be undone

#### Scenario: Automatic appearance changes during typing
- **WHEN** a focused editable field remains visible during a system light-to-dark change in automatic mode
- **THEN** typing continues at the same caret or selection and text, focus and validation indicators remain legible
