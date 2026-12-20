## ADDED Requirements

### Requirement: Open a traffic row in a new window
The row menu in live capture and history SHALL offer View in new window immediately after View. Only a single valid record can open a window. The action SHALL leave the main inspector's visibility and ordinary View, Enter and double-click behavior intact.

#### Scenario: Open a row with the keyboard or pointer
- **WHEN** the user opens the context menu on a single row and chooses View in new window
- **THEN** the window shows that record and the user can continue navigating the main table

#### Scenario: Ambiguous or obsolete target
- **WHEN** multiple rows are selected or the source or target becomes obsolete
- **THEN** the action is disabled or dismissed and cannot open a replacement record
