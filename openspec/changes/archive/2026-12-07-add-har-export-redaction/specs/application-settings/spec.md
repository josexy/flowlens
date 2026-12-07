# Spec Delta

## ADDED Requirements

### Requirement: HAR export redaction setting
The Storage section SHALL include an Export group with a **Redact sensitive data in HAR exports** switch, which is off by default. The saved value SHALL persist across restarts and return to off when settings are reset to defaults. It SHALL apply to HAR exports started after it is saved; an unsaved change SHALL NOT affect exports.

#### Scenario: First launch and upgrade
- **WHEN** FlowLens starts with no saved export settings, including after upgrading from a build without this setting
- **THEN** the switch is off and HAR exports are not redacted

#### Scenario: Saving the switch
- **WHEN** the user turns the switch on, saves, and then exports HAR from the main window
- **THEN** the export is redacted, and the switch is still on after a restart

#### Scenario: Unsaved change
- **WHEN** the user turns the switch on without saving and exports HAR
- **THEN** the export is not redacted, and Settings still shows unsaved changes

#### Scenario: Reset to defaults
- **WHEN** the user resets settings to defaults and saves
- **THEN** the switch is off

#### Scenario: Settings saved by a build without the setting
- **WHEN** a build without this setting saves settings after this build saved the switch on
- **THEN** the next launch of this build still shows the switch on
