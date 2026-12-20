# application-settings Specification

## Purpose
Defines the Settings window, covering general, proxy, Python, shortcuts, logging, and storage configuration, and how unsaved changes are handled.

## Requirements

### Requirement: Settings sections
The Settings window SHALL provide General, Proxy, Python Plugins, Shortcuts, Logs, and Storage sections.

#### Scenario: Navigating sections
- **WHEN** the user switches sections with unsaved changes in the current section
- **THEN** the changes remain and can be saved together

### Requirement: Unsaved changes guard
The Settings window SHALL track unsaved changes and confirm before they are discarded by closing the window.

#### Scenario: Closing with changes
- **WHEN** the user closes Settings with unsaved changes
- **THEN** FlowLens asks for confirmation before discarding them

#### Scenario: Saving
- **WHEN** the user saves valid changes
- **THEN** they persist, take effect in every window, and the unsaved state clears

### Requirement: Concurrent preference preservation
Saving settings SHALL NOT overwrite shortcut, Python runtime, traffic table, traffic detail or traffic overview preferences that were updated elsewhere after the Settings window opened.

#### Scenario: Layout changed while Settings is open
- **WHEN** the user changes the traffic detail layout in the main window and then saves Settings
- **THEN** the newer detail layout is retained

#### Scenario: Overlapping traffic layout changes
- **WHEN** the user changes overview visibility, drags a divider, changes detail orientation and saves an older Settings draft
- **THEN** each latest successfully saved choice survives in the running window and after restart
- **AND** a late save result cannot undo a newer edit or discard unrelated layout values

### Requirement: General settings
General settings SHALL configure fonts, font sizes, theme colors, title bar mode, and main window close behavior.

#### Scenario: Font search
- **WHEN** the user searches the font list
- **THEN** matching system fonts are offered with a preview

#### Scenario: Title bar change requires restart
- **WHEN** the user changes the title bar mode
- **THEN** a notice states that a restart is required

#### Scenario: No pointer cursor option
- **WHEN** the user opens General settings, including after upgrading from 1.0.5 with the pointer cursor enabled
- **THEN** no pointer cursor option is shown, and the other general settings load and save unchanged

### Requirement: Proxy connection settings
Proxy settings SHALL configure process attribution, upstream proxy mode (None, System, Custom), and connection options.

#### Scenario: Custom upstream without a URL
- **WHEN** the upstream proxy mode is Custom and the URL is empty or invalid
- **THEN** saving is blocked with a message

#### Scenario: Restart prompt
- **WHEN** a saved change requires the running proxy to restart
- **THEN** the user is told and can restart the proxy

#### Scenario: Restart reasons in the current language
- **WHEN** the user saves a change to the proxy mode and the listen port while the proxy is running
- **THEN** the saved notice names both reasons as translated text in the current language, in the order the proxy reported them, and never shows a message key

#### Scenario: Unrecognized restart reason
- **WHEN** the proxy reports a restart reason that has no translated text
- **THEN** the notice shows the reason as the proxy reported it, alongside any translated reasons

### Requirement: Certificate authority configuration
Proxy settings SHALL let the user use the built-in CA or select custom CA certificate and private key files, and inspect the selected CA.

#### Scenario: Custom CA mode
- **WHEN** built-in CA is turned off
- **THEN** both custom paths are required and generate and regenerate actions are disabled

#### Scenario: Invalid built-in CA files
- **WHEN** the built-in CA files are incomplete, invalid, or expired
- **THEN** Settings still opens and offers Generate or Regenerate CA without overwriting files automatically

#### Scenario: Trusted roots and client certificates
- **WHEN** the user adds extra trusted root paths or per-host client certificates and saves
- **THEN** they are persisted and used for upstream connections

### Requirement: Current-user CA trust
On Windows and macOS, Settings SHALL install or uninstall the saved CA for the current user and show whether trust is installed, incomplete, or unknown.

#### Scenario: Installation
- **WHEN** the user installs a valid saved CA
- **THEN** only the public certificate is added for the current user and the status updates

#### Scenario: Incomplete installation
- **WHEN** macOS authentication is canceled during install
- **THEN** the status shows installation incomplete and uninstall remains available

#### Scenario: Status unknown
- **WHEN** the trust store query fails
- **THEN** the action is disabled until the status can be refreshed

#### Scenario: Regenerating an installed CA
- **WHEN** the installed CA has not been uninstalled and the user tries to regenerate it
- **THEN** the user is told to uninstall it first

#### Scenario: Linux
- **WHEN** FlowLens runs on Linux
- **THEN** the install and uninstall control is not offered

### Requirement: Python runtime settings
Settings SHALL configure Python plugin enablement, interpreter path by browsing or detection, connection test, and hook timeout, and show runtime status.

#### Scenario: Detecting interpreters
- **WHEN** the user runs detection
- **THEN** discovered interpreters are listed with versions and can be selected

#### Scenario: Testing an interpreter
- **WHEN** the interpreter test fails
- **THEN** the error is shown and the previous runtime stays in use

### Requirement: Log settings
Log settings SHALL configure enablement and level, and offer clearing logs and opening the log directory.

#### Scenario: Changing the level
- **WHEN** the user changes the log level
- **THEN** the level applies immediately

### Requirement: Storage settings
Storage settings SHALL configure the body cache threshold, WebSocket message retention, and history retention, and show disk usage for cache, history, and total.

#### Scenario: Clearing cache only
- **WHEN** the user confirms clearing cache files with a non-empty capture
- **THEN** the current capture is archived first and then the live list is cleared

#### Scenario: Clearing all data
- **WHEN** the user confirms clearing all data
- **THEN** caches, the current capture, and readable saved history are removed while the database, API Collections, preferences, certificates, and logs remain

#### Scenario: History list after clearing cache only
- **WHEN** clearing cache files archives the current capture
- **THEN** the history list in the main window shows the archived capture without a restart, and an open saved history that still exists stays open

#### Scenario: History list after clearing all data
- **WHEN** clearing all data removes saved history
- **THEN** the history list no longer shows the removed histories; an open saved history that was removed closes and the live capture is shown; and a history list load that was already in progress does not bring back removed entries

#### Scenario: Request files in the cleared draft cache
- **WHEN** clearing cache files or all data removes the request draft cache while request editor tabs use files from it as a body, form-data file, or WebSocket draft file
- **THEN** those tabs no longer reference the removed files; file references outside the draft cache, the rest of each draft, and its unsaved state are kept

#### Scenario: Process icons after clearing
- **WHEN** clearing cache files or all data removes cached process icons
- **THEN** every window discards the icons it holds, and process icons shown afterwards are loaded again

#### Scenario: Clearing partly fails
- **WHEN** a cleanup removes some data but fails to remove a directory
- **THEN** the error is shown, and windows still refresh the history list, request file references, and process icons for what was removed

### Requirement: HAR export redaction setting
The Storage section SHALL include an Export group with a **Redact HAR Exports** switch, which is off by default. The saved value SHALL persist across restarts and return to off when settings are reset to defaults. It SHALL apply to HAR exports started after it is saved; an unsaved change SHALL NOT affect exports.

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

### Requirement: Shortcut settings
The Shortcuts section SHALL manage in-app and system-wide bindings as defined by the keyboard shortcut capability.

#### Scenario: Unsaved shortcut change
- **WHEN** the user records a binding and closes Settings without saving
- **THEN** the binding is discarded after confirmation

### Requirement: Descriptive certificate and interpreter pickers
File pickers opened from Settings SHALL show the localized title and, where the platform shows one, a message naming the expected file. This covers the MITM CA certificate and key, upstream Root CA files, the client certificate and key, and the Python interpreter. Key pickers SHALL offer a filter named "Private Key Files".

#### Scenario: Choosing a client key on macOS
- **WHEN** the user browses for a client certificate's private key on macOS
- **THEN** the dialog explains that it expects the key matching the client certificate, and it offers the Private Key Files filter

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

### Requirement: Saved traffic overview layout
Capture and History SHALL share the two overview visibility choices, preferred row height and distribution share. Each successful change SHALL survive restart. Missing preferences SHALL default to both panels off, a 200 DIP row and equal shares. Invalid dimensions SHALL fall back independently, preserving valid preferences and existing traffic layouts. A failed save SHALL leave the last committed preferences intact and report the error.

#### Scenario: Upgrade with existing layout
- **WHEN** FlowLens opens settings that contain a horizontal detail layout and custom dividers but no overview preferences
- **THEN** the table and details retain their geometry and neither overview panel is open
- **AND** opening both panels uses the default geometry within the available space

#### Scenario: Remember layout without saving traffic
- **WHEN** the user saves a 240 DIP row and 60% distribution share, closes the timeline and restarts
- **THEN** distribution alone occupies the row in both Capture and History
- **AND** reopening the timeline restores the 60% share when it fits, without restoring any prior session's chart data or filters

#### Scenario: Constrained window
- **WHEN** the available space temporarily shrinks below the preferred dimensions and then grows again
- **THEN** the overview fits the smaller window and restores the saved preference without treating a window resize as a user divider change

#### Scenario: Write failure
- **WHEN** saving a toggle or divider change fails without a subsequent edit
- **THEN** the controls and panels return to the last saved layout with a localized failure notice
- **AND** the table, details and unrelated Settings drafts remain usable and retrying is possible
