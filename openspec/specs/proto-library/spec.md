# proto-library Specification

## Purpose
Defines how the Proto Library imports, updates, and matches local Protobuf definitions to RPCs.

## Requirements

### Requirement: Local schema management
The inspector and gRPC editor SHALL share a searchable local library of named schema sets. Each set SHALL expose its source, files, packages, services, methods, input and output types, streaming shape and endpoint bindings. Users SHALL be able to rename, disable, re-enable and remove a set. Refresh SHALL be available for sets backed by local Proto sources or an explicit reflection endpoint.

#### Scenario: Find a definition from a capture
- **WHEN** a user opens the library and searches for a source file, bound endpoint or binding scope
- **THEN** matching sets appear with their enabled state, source and a summary of their bindings
- **AND** browsing or searching leaves the current inspection and saved bindings unchanged

#### Scenario: Inspect a method
- **WHEN** a user searches for a fully qualified method and selects a result
- **THEN** the library shows its defining set, both message types and the two streaming flags
- **AND** opening a new request from the method selects that set without contacting a server

#### Scenario: Disable a set
- **WHEN** a user disables a set
- **THEN** automatic matching for new calls excludes it, and existing set references remain readable

#### Scenario: Save the selected definition
- **WHEN** a user saves a name, enabled state or automatic matching preference
- **THEN** the library keeps the form and current tab in place during the write and updates the same definition on success
- **AND** a failed write keeps the draft available for correction and leaves the published definition unchanged

### Requirement: Import a complete definition
Local imports SHALL accept only `.proto` sources selected individually or from a directory. Users SHALL be able to choose entry files and import roots. Imports SHALL resolve transitive dependencies and standard Protobuf types, preview the result and publish a complete validated definition only on confirmation. Compilation SHALL require no external compiler or generated client.

#### Scenario: Load a source tree offline
- **WHEN** a service imports a sibling file that in turn imports a standard timestamp type
- **THEN** the preview resolves the graph, shows the methods and reports which files it will use
- **AND** after confirmation and restart the definition works without its original directory

#### Scenario: Detect import problems
- **WHEN** an import escapes selected roots, resolves to different contents under two roots, lacks a dependency, exceeds a bound or contains a duplicate symbol
- **THEN** the user sees the cause and relevant file or symbol, with line and column when available
- **AND** no partial definition, binding or automatic network fetch results

#### Scenario: Load message definitions alone
- **WHEN** a valid set declares messages without services
- **THEN** the library lists the message names and the set provides no RPC match

### Requirement: Explicit server reflection
Reflection SHALL run only on a user's request for the selected endpoint using its current connection and authorization options. Users SHALL be able to preview the result before saving the definition locally with an endpoint binding. Library storage SHALL exclude authentication values. Capture and history browsing SHALL perform no discovery requests.

#### Scenario: Resolve dependencies across reflection responses
- **WHEN** a server supplies descriptors over several responses and omits files it already sent
- **THEN** the import resolves the full graph before offering to save, or reports the unresolved dependency

#### Scenario: Authorization denied or canceled
- **WHEN** reflection fails, is denied, is canceled or completes for a superseded target
- **THEN** the last good definition remains available and no stale result replaces the current preview

### Requirement: Deterministic endpoint matching
For a case-sensitive RPC path, FlowLens SHALL check enabled bindings at the normalized endpoint in method, service, then endpoint order. The first applicable scope SHALL select exactly one set for a match. Its definition SHALL be usable and declare the requested method. Only an absent binding permits fallback to enabled, unbound sets with automatic matching. The inspector SHALL expose the endpoint, path, rule, definition, and outcome. Successful decoding SHALL NOT influence matching.

#### Scenario: Two environments use the same method
- **WHEN** production and development both serve `/user.v1.Users/Get` with different output fields
- **THEN** the captured scheme, normalized authority and effective port select the applicable binding and the method selects the input for requests and output for responses
- **AND** a connection IP, a display alias or a case variant of the RPC name cannot select a different method

#### Scenario: A narrow binding overrides a general one
- **WHEN** the endpoint default and a service binding select A and a method binding selects B
- **THEN** B wins for that method and the inspector explains which binding selected B

#### Scenario: Unavailable method at the winning scope
- **WHEN** a winning binding selects a set with missing source metadata or a definition that lacks the requested method
- **THEN** the inspector reports the mismatch without falling through to another environment

#### Scenario: Equally ranked candidates
- **WHEN** two different eligible definitions offer the same RPC at the winning rank
- **THEN** the call remains ambiguous and the inspector lists the choices, even if either definition can decode the bytes

#### Scenario: Safe automatic fallback
- **WHEN** no applicable binding exists and exactly one unbound enabled definition declares the full path
- **THEN** that definition is identified as an automatic match
- **AND** a set scoped to another endpoint never enters the fallback candidates

### Requirement: Replace a definition in place
Each set SHALL store one definition locally. Confirming a refresh or repeated discovery SHALL replace that definition in place and preserve the set ID, bindings and draft references. Deletion SHALL require confirmation disclosing affected bindings, history and drafts.

#### Scenario: Update during a bidirectional stream
- **WHEN** a confirmed refresh replaces a definition during a client invocation
- **THEN** that invocation retains the acquired types for both directions, and the next invocation uses the replacement

#### Scenario: Failed refresh or simultaneous edit
- **WHEN** compilation, persistence or a concurrent edit prevents replacement
- **THEN** the previous definition and bindings remain usable and the user can retry

#### Scenario: Delete a referenced set
- **WHEN** the user confirms removal
- **THEN** running clients can finish, existing captures and drafts retain their content, captures re-evaluate local matches and missing draft definitions require explicit replacement

### Requirement: Automatic matching during inspection
Live calls SHALL prefer a usable capture-time match on open. Saved histories and unresolved calls SHALL use the current library. After a successful library change, the inspector SHALL automatically apply a unique new match to both directions using the method's declared types, preserving the recording and saved drafts.

#### Scenario: Import after capture
- **WHEN** the user confirms an import, refresh or reflection result that uniquely resolves the open RPC
- **THEN** both directions use the resulting definition without another action or network request and a later match is labeled as local

#### Scenario: Change an endpoint binding
- **WHEN** a binding change uniquely selects B for an open live call captured with A
- **THEN** both sides update to B for this view, while reopening that live call still prefers A when usable
- **AND** unrelated edits and new stream messages do not switch a usable live capture match

#### Scenario: No unique compatible method
- **WHEN** there is no usable capture reference and local rules no longer uniquely resolve the method
- **THEN** the inspector clears stale local decoding, shows the unresolved result and never guesses types from the payload

#### Scenario: Preview or failed save
- **WHEN** the user browses, previews, cancels or fails to save a definition
- **THEN** the published match and decoded content remain unchanged
