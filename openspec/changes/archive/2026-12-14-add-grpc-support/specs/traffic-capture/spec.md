# Spec Delta

## ADDED Requirements

### Requirement: Native gRPC identification
FlowLens SHALL identify an HTTP/2 POST as native gRPC from the parsed request media type `application/grpc` or `application/grpc+<subtype>`. Each RPC SHALL retain its HTTP(S) entry identity, transport protocol, ordered fields, flags, metrics and byte exports. The captured request endpoint and path SHALL determine a single schema decision shared by both directions.

#### Scenario: Request arrives before any response
- **WHEN** the proxy receives a qualifying request with media type parameters while recording
- **THEN** a single entry is visible under gRPC and its applicable existing protocol filters without waiting for the response, a message or a schema
- **AND** other streams on the same connection have independent entries

#### Scenario: Distinguish other protocols and codecs
- **WHEN** a request carries gRPC-Web, gRPC-Web-Text, ordinary Protobuf or an unrelated media type
- **THEN** it does not enter the native gRPC filter
- **AND** a native custom subtype such as `application/grpc+json` is classified as gRPC with its codec shown and is never interpreted as binary Protobuf

### Requirement: Directional message observation
Each admitted gRPC exchange SHALL track each body independently across arbitrary read boundaries. Each completed message SHALL have a one-based position within its direction. FlowLens SHALL NOT record message timestamps or a combined observation sequence. These observations SHALL remain independent of the visible inspector, decoding, forwarding and transport metrics.

#### Scenario: Split header and adjacent messages
- **WHEN** the first five-byte prefix spans several reads and the last read completes the first payload and contains another complete zero-length message
- **THEN** two messages appear once with correct offsets and lengths and the second is distinct from an absent body

#### Scenario: Concurrent observations
- **WHEN** a response finishes between two request messages while their complete bodies are still arriving
- **THEN** the requests occupy positions one and two, and the response occupies position one on its own side
- **AND** a message shared across reads is counted only when its last byte has been observed

#### Scenario: Recording paused or restarted
- **WHEN** recording pauses with a call in progress
- **THEN** the admitted call continues recording and a new call creates no entry or message pages while forwarding continues
- **AND** deletion, clearing or restarting cannot let a late observation update a replacement entry with the same ID

#### Scenario: Capture cannot build the index
- **WHEN** a malformed frame, an exhausted indexing queue or a local index write failure prevents complete observation
- **THEN** forwarding and the existing body capture continue independently and the inspector can rebuild pages from the captured bytes or disclose unavailable data

### Requirement: RPC result alongside HTTP status
FlowLens SHALL distinguish an open RPC, a final gRPC code, an absent or invalid final status, and a transport failure or cancellation. It SHALL read final status from trailers or an initial trailers-only response. The original HTTP status, raw fields, message bytes and transport metrics SHALL remain independently accessible.

#### Scenario: Immediate denial
- **WHEN** HTTP 200 carries `grpc-status: 7` and a message in its only header block
- **THEN** the result shows PERMISSION_DENIED with the available explanation and zero messages without a success indication

#### Scenario: Stream ends after useful data
- **WHEN** two complete replies precede a final `grpc-status: 13`
- **THEN** both replies remain readable and the final result shows INTERNAL with HTTP 200 still available if observed

#### Scenario: No trustworthy final status
- **WHEN** the transport ends without an available, unambiguous final status
- **THEN** the captured RPC status stays unknown with any transport error or cancellation still visible, even for HTTP 200

## MODIFIED Requirements

### Requirement: Traffic filtering
The table SHALL filter by a search query over URL, target, port, source, and path, and by type tabs All, HTTP, HTTPS, WebSocket, SSE, gRPC, TCP, HTTP1, HTTP2, JSON, XML, Text, HTML, JS, Image, Media, and Binary.

#### Scenario: Search query
- **WHEN** the user types a search query
- **THEN** only matching rows are shown and the status bar total still counts all entries in the session

#### Scenario: Type tab with live traffic
- **WHEN** the JSON tab is active and a non-JSON response completes
- **THEN** that entry is not shown

#### Scenario: Filtering by RPC from a saved capture
- **WHEN** the user selects gRPC on a saved session and searches for a method path
- **THEN** matching native RPCs appear using row metadata without reading payloads or requiring an installed definition
