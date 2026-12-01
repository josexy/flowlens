## ADDED Requirements

### Requirement: Automatic update preferences
General settings SHALL show Software Updates after Appearance and Behavior, with an automatic-check switch and an interval selector for 6 hours, 12 hours, daily, and weekly. The selector SHALL be disabled while automatic checks are off. Neither control SHALL have explanatory text beneath it. Preferences SHALL persist independently of common settings and apply on save without restart.

#### Scenario: Defaults and invalid interval
- **WHEN** update settings are absent
- **THEN** automatic checks are off and the interval is daily
- **AND** an invalid saved interval falls back to daily

#### Scenario: Reset preferences
- **WHEN** settings are reset to defaults
- **THEN** automatic checks turn off and the interval becomes daily while the last successful check time is retained

### Requirement: Successful update timestamp preservation
The last successful update check time SHALL persist in Unix seconds, defaulting to zero. A failed database write SHALL leave the in-memory timestamp unchanged. Settings saves SHALL retain the backend's latest timestamp even when their draft is stale.

#### Scenario: Check finishes while Settings is open
- **WHEN** a successful check records a timestamp after Settings opens and the user then saves update preferences
- **THEN** the newer timestamp is retained
