# Spec Delta

## MODIFIED Requirements

### Requirement: Default command bindings
FlowLens SHALL provide these default bindings: Save `Primary+S`; Open Settings `Primary+,`; the seven workbench sections `Primary+1` through `Primary+6` for existing sections plus `Primary+7` for Breakpoints; New HTTP `Primary+N`; New WebSocket `Primary+Shift+N`; Close Tab `Primary+W`; Next and Previous Tab `Control+Tab` and `Control+Shift+Tab`; Send `Primary+Enter`; Focus Filter `Primary+F`.

#### Scenario: Primary modifier on macOS
- **WHEN** FlowLens runs on macOS
- **THEN** `Primary` means Command in behavior and in displayed labels

#### Scenario: Primary modifier elsewhere
- **WHEN** FlowLens runs on Windows or Linux
- **THEN** `Primary` means Control in behavior and in displayed labels

#### Scenario: Existing section bindings preserved alongside Breakpoints
- **WHEN** the user opens FlowLens with default shortcuts
- **THEN** Capture through Memory Statistics retain `Primary+1` through `Primary+6`, Breakpoints is bound to `Primary+7`, and the Breakpoints Executor window binds no application shortcuts
