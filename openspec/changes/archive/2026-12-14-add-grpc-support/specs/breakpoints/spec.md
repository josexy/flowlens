# Spec Delta

## MODIFIED Requirements

### Requirement: Scope and ordered single-match evaluation
Breakpoints SHALL apply only to decrypted live HTTP and HTTPS proxy exchanges outside native gRPC and SHALL match enabled rules once against the original client HTTP method and original client URL in top-to-bottom order.

#### Scenario: Out-of-scope traffic bypasses breakpoints
- **WHEN** traffic comes from the HTTP Request Editor, Resend, the gRPC client, native gRPC exchanges, WebSocket upgrades or frames, `CONNECT` tunnels, raw TCP tunnels, or non-decrypted passthrough hosts
- **THEN** no breakpoint rule matches or pauses that traffic (even when a rule uses method `ALL`)

#### Scenario: Method filtering matches ALL or exact HTTP method
- **WHEN** an enabled breakpoint rule specifies a concrete HTTP method such as `POST` and another specifies `ALL`
- **THEN** a `GET` request matching the URL pattern matches only the `ALL` rule, while a `POST` request matches both in top-to-bottom order

#### Scenario: Multiple matching rules execute in order
- **WHEN** an exchange matches two enabled request-phase rules in top-to-bottom order
- **THEN** FlowLens pauses for rule 1 (`1/2`) first, passes any committed edits as the effective message to rule 2 (`2/2`), and never rematches rules against rewritten or edited URLs

#### Scenario: Breakpoints run after live rewrite rules
- **WHEN** both rewrite rules and breakpoint rules match the same exchange
- **THEN** request rewrite rules run before request breakpoints, response rewrite rules run before response breakpoints, and breakpoints display the effective post-rewrite message with an indicator if rewrite changed the URL

#### Scenario: Disabling master switch stops later pauses
- **WHEN** the user disables the breakpoint master switch while an exchange is already in flight
- **THEN** subsequent unentered rules or phases for that exchange do not pause, and FlowLens offers an action to disable breakpoints and execute all waiting items atomically

#### Scenario: A broad breakpoint matches the RPC URL
- **WHEN** an original native gRPC request arrives under an enabled catch-all breakpoint
- **THEN** neither direction reserves a pause slot, pre-reads a body, displays a paused state or records a breakpoint execution
- **AND** ordinary eligible HTTP calls continue to use the same rules
