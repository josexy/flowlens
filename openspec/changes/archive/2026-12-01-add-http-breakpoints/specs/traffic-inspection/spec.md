# Spec Delta

## ADDED Requirements

### Requirement: Breakpoint execution records in Overview
When an in-memory live traffic entry has breakpoint execution records, the Overview panel SHALL display each record's phase, rule name, outcome (executed, aborted, or skipped), and any reason without requiring body loading.

#### Scenario: Showing executed, aborted, or skipped breakpoint records
- **WHEN** the user inspects an in-memory live entry that was paused, aborted, or skipped (such as `request body too large` or `queue full`) at one or more breakpoint rules
- **THEN** the Overview panel lists those breakpoint execution records in execution order with their phase, rule name, outcome, and reason

#### Scenario: Spilled entries and saved histories omit memory-only records
- **WHEN** the user inspects an older live entry that spilled to disk or an entry from saved HBIN history
- **THEN** the Overview panel renders normally without fabricated breakpoint execution records, and HBIN/HAR persistence formats remain unchanged
