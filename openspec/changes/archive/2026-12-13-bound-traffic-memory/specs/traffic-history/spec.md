## ADDED Requirements

### Requirement: Releasing large session storage
Browsing SHALL bound retained indexes and release discarded rows and viewers. The desktop SHALL coalesce reclamation after bulk release and avoid forcing collection on each row change.

#### Scenario: Close a large session
- **WHEN** the user closes a large history
- **THEN** its records become collectible and an idle background operation can return unused pages to the operating system

#### Scenario: Large index
- **WHEN** recent history indexes exceed the estimated 16 MiB budget
- **THEN** older indexes are evicted first and the most recent remains usable even if it alone exceeds the budget
