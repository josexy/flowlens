# Spec Delta

## ADDED Requirements

### Requirement: Standard Overview during network simulation
The main inspector and independent detail windows SHALL keep Timeline immediately above Size for simulated exchanges. Overview SHALL omit the Network Conditions section and use the existing primary timing and size measurements.

#### Scenario: Simulation observations arrive while Overview is open
- **WHEN** a live exchange receives a simulation update
- **THEN** Timeline and Size retain their positions and no simulation details appear between them
- **AND** the HTTP total uses the existing timestamps without adding or subtracting measured simulation waits

#### Scenario: Inspect a simulated exchange independently
- **WHEN** the user opens a matching exchange in a separate detail window
- **THEN** the window shows the same Timeline and Size layout and primary metrics as the main inspector
