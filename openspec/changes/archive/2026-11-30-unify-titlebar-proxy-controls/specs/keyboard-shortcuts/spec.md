# Spec Delta

## MODIFIED Requirements

### Requirement: Independent recording command
FlowLens SHALL expose a configurable in-application Toggle Recording command with no default binding. Because the main window title bar exposes proxy controls across every workbench section, Toggle Proxy, Toggle Recording, and Toggle System Proxy SHALL be operable from any workbench section when no modal blocks input and no conflicting proxy operation is pending. Toggle Recording SHALL pause or resume admission only while the proxy is running, and Toggle Proxy SHALL continue to start and stop the listener.

#### Scenario: Recording shortcut
- **WHEN** the user invokes Toggle Recording from any workbench section while the proxy is running
- **THEN** it performs the same pause or resume action as the title bar split button without stopping the proxy

#### Scenario: Stopped proxy
- **WHEN** Toggle Recording is invoked while the proxy is stopped
- **THEN** the proxy remains stopped and the command does not run

#### Scenario: Existing proxy binding
- **WHEN** the user invokes an existing Toggle Proxy binding while recording is paused
- **THEN** the proxy stops, rather than resuming recording
