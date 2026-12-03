# Spec Delta

## ADDED Requirements

### Requirement: HTTP request query encoding
The HTTP Request Editor SHALL percent-encode non-ASCII UTF-8 query bytes before network transmission, including query text returned by request hooks and followed redirects. It SHALL preserve existing ASCII query text and SHALL NOT rewrite editor drafts or hook-matching inputs as part of this conversion.

#### Scenario: Non-ASCII names and values
- **WHEN** a URL contains Chinese or other non-ASCII query parameter names or values
- **THEN** HTTP/1.1 request targets and HTTP/2 `:path` contain the corresponding UTF-8 `%XX` sequences

#### Scenario: Existing query bytes remain stable
- **WHEN** non-ASCII text occurs alongside existing percent-encoding, plus signs, duplicate parameters, bare flags, empty values, or empty segments
- **THEN** only non-ASCII bytes are encoded, preserving all ASCII bytes, ordering, escape casing, and separators without double-encoding

#### Scenario: Missing and empty query
- **WHEN** the URL has no query or has a trailing `?` with an empty query
- **THEN** sending preserves that distinction without adding query parameters

#### Scenario: Request hooks keep their input and can produce Unicode
- **WHEN** request hooks run on a URL containing non-ASCII query text or return such a URL
- **THEN** matching and hook inputs retain their existing query text, and the final query is encoded after hooks and before generated headers and network transmission

#### Scenario: Followed redirects
- **WHEN** the configured redirect limit permits following a Location containing non-ASCII query text
- **THEN** the next request uses the same query encoding, including with an HTTP/2 fingerprint, while the existing redirect limit and fingerprint remain effective

#### Scenario: Captured request agrees with the wire
- **WHEN** the editor sends a URL with non-ASCII query text through its MITM proxy
- **THEN** captured request URLs and HTTP/2 `:path` show the percent-encoded query actually sent, while the editable URL remains unchanged and the Query table can display decoded names and values
