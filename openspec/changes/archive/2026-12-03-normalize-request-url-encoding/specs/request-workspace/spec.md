# Spec Delta

## ADDED Requirements

### Requirement: HTTP request query encoding
The HTTP Request Editor SHALL percent-encode non-ASCII UTF-8 query bytes, spaces as `%20`, and `%` without two following ASCII hex digits as `%25`. These rules apply after request hooks and on redirects across HTTP protocols and fingerprints. Sending SHALL preserve other query bytes, omit fragments, and leave drafts and hook-matching inputs unchanged.

#### Scenario: Non-ASCII names and values
- **WHEN** query names or values contain non-ASCII text
- **THEN** HTTP/1.1 request targets and HTTP/2 `:path` use UTF-8 `%XX` sequences

#### Scenario: Spaces in query names and values
- **WHEN** query names or values contain spaces after whole-URL whitespace trimming
- **THEN** every space becomes `%20`, including consecutive spaces and spaces before a fragment; existing `%20`, `%2B`, and `+` stay unchanged

#### Scenario: URL fragments are not sent
- **WHEN** an unescaped `#` follows the path or query
- **THEN** it and its suffix are omitted from the request target, without changing the draft or treating fragment text as query parameters

#### Scenario: Encoded hash remains data
- **WHEN** a path or query contains `%23`
- **THEN** it is sent as data, even if an unescaped fragment follows

#### Scenario: Literal percent signs in direct URL input
- **WHEN** the user types `q=100%` or `q=%%` in the URL query
- **THEN** it is sent as `q=100%25` or `q=%25%25`, preserving the decoded value

#### Scenario: Incomplete or non-hexadecimal escapes
- **WHEN** a query name or value contains `%`, `%A`, or `%GG`
- **THEN** they become `%25`, `%25A`, or `%25GG`, including in ASCII-only queries

#### Scenario: Adjacent valid and invalid percent escapes
- **WHEN** literal percent signs adjoin valid escapes
- **THEN** `%%20` becomes `%25%20`, valid escapes retain their casing, and re-encoding leaves the result unchanged

#### Scenario: Existing query bytes remain stable
- **WHEN** query encoding changes some bytes
- **THEN** other bytes remain intact, including order, escape casing, plus signs, duplicates, bare flags, empty values, and empty segments

#### Scenario: Missing and empty query
- **WHEN** a URL has no query or an empty query, optionally followed by a fragment
- **THEN** the missing query remains absent and the empty query retains its `?`

#### Scenario: Request hooks keep their input and can produce Unicode
- **WHEN** request hooks receive or return a URL
- **THEN** matching and hook inputs keep their query text; encoding occurs after hooks and before request headers are built

#### Scenario: Followed redirects
- **WHEN** the configured limit permits following a redirect
- **THEN** the next request applies the same query and fragment rules, preserving redirect limits and the HTTP/2 fingerprint

#### Scenario: Captured request agrees with the wire
- **WHEN** the editor sends through its MITM proxy
- **THEN** captured URLs and HTTP/2 `:path` match the wire without fragments; the draft stays unchanged and Query rows show decoded names and values

## MODIFIED Requirements

### Requirement: HTTP request composition
The HTTP Request Editor SHALL edit method, URL, query parameters, ordered headers, cookies, and a body of type None, JSON, Text, XML, Form Data, URL-encoded, or File.

#### Scenario: URL and query stay synchronized
- **WHEN** the user edits a query parameter row
- **THEN** the URL updates, and editing the URL updates the query rows

#### Scenario: Query rows distinguish spaces from plus signs
- **WHEN** the user edits or copies query rows
- **THEN** names and values encode spaces as `%20` and literal `+` as `%2B`, and sending preserves this encoding

#### Scenario: Viewing query rows preserves the typed URL
- **WHEN** the user opens the Query table for a URL containing spaces, plus signs, or percent escapes without editing its rows
- **THEN** rows show decoded names and values while the URL input stays unchanged

#### Scenario: Header order is sent as displayed
- **WHEN** the user arranges header rows and sends the request
- **THEN** the headers are sent in the displayed order

#### Scenario: Invalid header layout
- **WHEN** the transport cannot represent the requested header layout
- **THEN** the request is rejected with a visible error and is not silently reordered

#### Scenario: Invalid input before send
- **WHEN** the URL, method, or a required file is invalid
- **THEN** a validation message is shown and nothing is sent
