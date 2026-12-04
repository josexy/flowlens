# Spec Delta

## MODIFIED Requirements

### Requirement: Request breakpoint inspection and editing
In a request-phase breakpoint, the executor SHALL display the request without HTTP/2 pseudo-headers and SHALL let the user edit the method, the path and query (keeping the scheme and host fixed), ordinary headers, and the body by type before backend normalization.

#### Scenario: Untouched query parameters preserve raw encoding
- **WHEN** the user edits one query parameter and leaves another parameter (including percent-encoding, bare flags without `=`, duplicates, or empty values) unchanged
- **THEN** the edited parameter updates while untouched query segments retain their exact original raw encoding and order

#### Scenario: New blank query row does not change URL
- **WHEN** a user adds an empty query row and executes without filling its key or value
- **THEN** that new row is omitted, while original empty segments, bare flags, empty keys, raw encoding, and order remain unchanged

#### Scenario: Path-and-query field and query rows stay in sync
- **WHEN** the user edits the path-and-query field or the Query tab rows
- **THEN** the other view updates to match, and the scheme and host are shown but cannot be edited

#### Scenario: Typed raw encoding is preserved
- **WHEN** the user types a path or query segment with specific percent-encoding in the path-and-query field
- **THEN** it is forwarded exactly as typed, unless it is not valid raw request-target text, while a row edited in the Query tab is re-encoded individually

#### Scenario: Literal path characters mixed with percent-encoding
- **WHEN** the user types a path containing both literal non-ASCII characters and valid escapes, such as `/café/a%2Fb/%7e`
- **THEN** only the literal characters needing encoding are escaped, producing `/caf%C3%A9/a%2Fb/%7e` while preserving the encoded slash, the casing of existing escapes, and characters valid in a path such as `(`, `)`, `'`, `!`, and `*`

#### Scenario: Path-only edits preserve query rows
- **WHEN** the user changes only the path of a target with existing query rows
- **THEN** the query rows retain their order, IDs, enabled states, and edits without being reconstructed, and any pending row edits are reflected in the updated target

#### Scenario: Invalid path is rejected
- **WHEN** an edited path is empty, does not start with `/`, or contains whitespace, control characters, `#`, or invalid percent-encoding
- **THEN** validation fails, the item stays paused with the error displayed and the underlying request untouched, and the user can fix and retry

#### Scenario: Path and query edits keep host and routing
- **WHEN** the user edits the path or query of a request, including one whose upstream target was changed by a rewrite rule
- **THEN** the request is sent to the same upstream target with the same `Host` or `:authority`, and breakpoint and rewrite rules are not rematched against the edited URL

#### Scenario: Changing the request method
- **WHEN** the user selects another method from `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, or `TRACE` and executes
- **THEN** the request forwards with that method in the HTTP/1 request line or HTTP/2 `:method`, the traffic entry shows the edited method, later rules and the response phase see the edited method, and rules are not rematched

#### Scenario: Non-standard paused method
- **WHEN** a paused request uses a method outside the selector's list
- **THEN** that method is also offered and can be kept, and any other method value, including `CONNECT` or an invalid token, is rejected by validation

#### Scenario: HEAD cannot be switched
- **WHEN** a paused request uses `HEAD`, or a decision changes a non-`HEAD` request to `HEAD`
- **THEN** the selector keeps `HEAD` fixed for a `HEAD` request and does not offer it for other methods, and validation rejects any change to or from `HEAD` so the item stays paused

#### Scenario: TRACE carries no body
- **WHEN** a decision changes the method to `TRACE` or replaces the body of a `TRACE` request and leaves it with a nonempty body
- **THEN** validation fails and the item stays paused until the user selects None or another method

#### Scenario: Request headers validated and normalized by backend
- **WHEN** the user submits invalid header syntax, a `:` pseudo-header, an unmanaged HTTP/2 connection-specific header such as `Connection` on HTTP/2, or an invalid `Host` value
- **THEN** validation fails synchronously, the item remains paused with the error displayed and the underlying request untouched, and the user can fix and retry
- **AND** syntactically valid draft `Content-Length`, `Transfer-Encoding`, and `Trailer` fields are normalized by the backend rather than rejected for their requested framing values or presence

#### Scenario: Valid request edits take effect on the wire
- **WHEN** the user modifies the method, path, query parameters, ordinary headers, and body and chooses Execute
- **THEN** the backend recalculates framing and pseudo-headers (`:method`, `:path`, `Host`, `Content-Length`), strips stale body validators and trailers when the body changes, clears `GetBody`, and forwards the modified request

## ADDED Requirements

### Requirement: Backend-owned breakpoint framing headers
For request and response breakpoints, the backend SHALL determine the effective presence and values of `Content-Length`, `Transfer-Encoding`, and `Trailer`. It SHALL match these names case-insensitively and ignore syntactically valid draft edits to them, normalizing the message from its body, protocol, method, status, and existing transport state before forwarding.

#### Scenario: Remove or disable Content-Length without changing the body
- **WHEN** a user disables or deletes a paused message's `Content-Length: 388565` and executes without changing its body, encoding, or framing semantics
- **THEN** the decision succeeds and forwards the original bytes with the effective original length
- **AND** neither Execute nor Skip Remaining fails with a transport-managed-header error, including when the decision is submitted directly to the backend

#### Scenario: Replace managed values or submit duplicates
- **WHEN** a decision adds or changes managed fields, including differently cased duplicates, an empty or nonnumeric `Content-Length`, a conflicting `Transfer-Encoding`, or a made-up trailer declaration, using valid header names and field-value syntax
- **THEN** those submitted values do not determine outgoing framing and do not by themselves prevent execution
- **AND** the backend forwards only the managed fields required by the effective message, without introducing draft duplicates or fabricated trailer fields

#### Scenario: Clear header rows while retaining effective framing
- **WHEN** a user clears all header rows or combines managed-field edits with ordinary header edits
- **THEN** the ordinary edits are applied and managed fields are restored or regenerated independently
- **AND** remaining ordinary fields retain submitted order, duplicates, casing, and empty values, while internal pseudo-header layout, sensitivity, and order-availability metadata remain consistent with the effective message

#### Scenario: No effective changes preserve the original layout
- **WHEN** a decision changes only managed fields and leaves the body and framing semantics unchanged
- **THEN** the effective ordered header block retains its original fields, positions, casing, and duplicates, and managed names absent from the original remain absent
- **AND** the message is not treated as having a replaced body merely because managed draft rows changed

#### Scenario: Unknown length and live trailers remain live
- **WHEN** a paused streaming or unbuffered response has unknown length or trailers and the user changes managed draft fields without changing its body or framing semantics
- **THEN** execution preserves the original stream and its actual trailers, does not consume more body bytes to calculate a length, and does not convert unknown length into zero or buffered-prefix length
- **AND** HTTP/1.1 chunked framing and HTTP/2 trailer delivery remain valid for their respective protocols

#### Scenario: HTTP2 normalizes a draft Transfer-Encoding
- **WHEN** a user adds a syntactically valid `Transfer-Encoding: chunked` row to an HTTP/2 breakpoint draft
- **THEN** execution succeeds when the other edits are valid and no `Transfer-Encoding` field is sent on HTTP/2
- **AND** other HTTP/2 restrictions, including `TE` only permitting `trailers`, continue to apply

#### Scenario: Replace or re-encode a body while editing managed fields
- **WHEN** a user chooses None, replaces a body with Text or File, or changes a supported `Content-Encoding`, while also adding, deleting, or changing managed header rows
- **THEN** the backend computes framing from the final encoded body rather than any draft length, and None replacing a nonempty body sends an unencoded empty body with `Content-Length: 0`
- **AND** the existing body-change policy clears old transfer encoding, trailer declarations, actual trailers, body validators, digests, and range metadata consistently
- **AND** existing body size, encoding, file, and replacement eligibility checks still apply

#### Scenario: Preserve original HEAD and 304 representation lengths
- **WHEN** managed rows are edited on a response originally paused as `HEAD` or `304` without a status or body change
- **THEN** the backend preserves any original representation length, including its absence, rather than deriving zero from the empty transmitted body

#### Scenario: Status transitions determine framing
- **WHEN** managed rows are edited while a response changes to `204` or `304`, or a non-HEAD response changes from `204` or `304` to a body-bearing status
- **THEN** the existing transition rules determine the body and framing: entering a bodyless status removes the body and framing fields, and leaving it starts empty unless a valid replacement is supplied
- **AND** draft framing values cannot restore removed body metadata or override the resulting length

#### Scenario: Invalid syntax or other invalid edits remain atomic
- **WHEN** a submitted managed field contains invalid header syntax such as CR/LF in its value, or any other method, path, status, header, or body edit is invalid
- **THEN** validation fails, the item remains paused, and the live message and its trailer state remain unchanged so the user can correct and retry
- **AND** cancellation, bulk resolution, or shutdown that wins over validation prevents the prepared edit from committing and releases its temporary resources

#### Scenario: Later rules and capture use the effective message
- **WHEN** a normalized decision executes and the message reaches a later breakpoint or recorded traffic inspection
- **THEN** the next pause and the captured effective message describe the headers actually applied, not ignored draft values
- **AND** transport observers remain the source of timing and size metrics, without marking completion while paused or reviving stale capture entries

### Requirement: Executor explains automatic framing
The executor SHALL keep the existing header-row controls and explain in the current interface language that `Content-Length`, `Transfer-Encoding`, and `Trailer` are handled automatically when sending. Its validation feedback SHALL distinguish a managed draft field from an invalid field that prevents execution.

#### Scenario: Existing editing controls remain usable
- **WHEN** a user opens request or response headers in English or Simplified Chinese
- **THEN** the pane provides a short explanation of automatic handling, and add, edit, enable, disable, remove, clear, and revert continue to operate on the draft
- **AND** the explanation does not promise that disabling a managed row will remove it from the transmitted message

#### Scenario: HTTP2 feedback agrees with normalization
- **WHEN** an HTTP/2 draft contains a valid `Transfer-Encoding` field name
- **THEN** the executor does not label that name invalid merely because the outgoing protocol is HTTP/2
- **AND** genuinely invalid names, pseudo-headers, and unmanaged forbidden HTTP/2 names continue to show their existing feedback
