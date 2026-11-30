# Spec Delta

## ADDED Requirements

### Requirement: General preferences
General settings SHALL configure fonts, font sizes, theme colors, animations, and main window close behavior, and SHALL NOT offer a title bar mode switch or pointer cursor option.

#### Scenario: Font search
- **WHEN** the user searches the font list
- **THEN** matching system fonts are offered with a preview

#### Scenario: No title bar mode option
- **WHEN** the user opens General settings, including after upgrading from a database whose window config stored the legacy system title bar mode
- **THEN** no title bar mode selector or window-style restart notice is shown, and the other general settings load and save unchanged

#### Scenario: No pointer cursor option
- **WHEN** the user opens General settings, including after upgrading from 1.0.5 with the pointer cursor enabled
- **THEN** no pointer cursor option is shown, and the other general settings load and save unchanged

## REMOVED Requirements

### Requirement: General settings
**Reason**: The title bar mode selector and its restart-required notice are removed along with system title bar mode.
**Migration**: Replaced by `General preferences`, which preserves font, font size, theme color, animation, and main window close behavior settings while ignoring legacy persisted `frameMode` values on load.
