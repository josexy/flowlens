## ADDED Requirements

### Requirement: Available update indicator
When a release is available, the status bar SHALL show a 24×24 download icon button with a notification dot and preserve the centered traffic counter. It SHALL provide a localized accessible label and tooltip containing the version with a v prefix when known and open Software Update on activation. Other update phases SHALL retain their existing icon controls.

#### Scenario: Available release in either theme
- **WHEN** a newer release is available in light or dark appearance
- **THEN** the primary-colored icon and green top-right dot with a background-colored ring are distinct against the status bar, the button provides hover and pressed feedback, and hovering shows the version in its tooltip

#### Scenario: Notification dot interaction
- **WHEN** the available-update indicator is rendered
- **THEN** the dot ignores input and is hidden from assistive technology, and clicking it activates the update button

#### Scenario: Missing release version
- **WHEN** available state has no release or an empty version
- **THEN** the control still opens Software Update and uses the localized available-update label without a fabricated version
