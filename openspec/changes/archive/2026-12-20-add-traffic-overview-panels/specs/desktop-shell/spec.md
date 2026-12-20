# Spec Delta

## ADDED Requirements

### Requirement: Traffic overview controls in the status bar
The bottom status bar SHALL show independent Traffic distribution and Traffic timeline icon toggles, in that order immediately before Environment, only while the active content is a Capture or History table. Each SHALL indicate its pressed state, provide a localized tooltip and accessible name, and support pointer and keyboard activation. Closing a panel from its header SHALL update the same toggle.

#### Scenario: Switch each panel independently
- **WHEN** the user turns on both panels and closes distribution from its header
- **THEN** only the timeline toggle remains pressed and the distribution toggle can reopen its panel
- **AND** the centered total and selection count, paused-breakpoint indicator, environment, project, update and detail layout actions remain usable in the same bar

#### Scenario: Follow the active content
- **WHEN** the user views a history with Categories selected, switches to a request editor and then returns to Capture
- **THEN** the controls appear for History, disappear with the panels in the editor and return with their saved states in Capture
- **AND** switching the sidebar alone does not hide the controls while a traffic table remains active

#### Scenario: Accessible controls
- **WHEN** the user reaches either toggle with Tab in English or Simplified Chinese and activates it with Enter or Space
- **THEN** it changes only that panel, with visible focus and distinguishable on and off states in both themes
- **AND** keyboard dismissal from a panel header returns focus to the corresponding status bar toggle
