# Spec Delta

## MODIFIED Requirements

### Requirement: Export safety notice
Exports SHALL NOT redact content automatically, except HAR exports started while the HAR export redaction setting is on. CSV, Request, Request Headers, Request Body, Response, Response Headers, Response Body, and Request + Response exports SHALL always contain captured values unchanged, whatever the setting.

#### Scenario: Sensitive headers
- **WHEN** an entry with an `Authorization` header is exported as HAR while HAR export redaction is off
- **THEN** the exported file contains the header unchanged

#### Scenario: Non-HAR export while redaction is on
- **WHEN** HAR export redaction is on and the user exports an entry with an `Authorization` header as Request Headers, Request + Response, or CSV
- **THEN** the exported file contains the header unchanged

#### Scenario: Unredacted HAR output is unchanged
- **WHEN** HAR export redaction is off
- **THEN** the HAR file has the same content as before this setting existed and carries no redaction marker

## ADDED Requirements

### Requirement: HAR export redaction scope
When HAR export redaction is on, HAR export SHALL redact every exported entry for capture and saved history sources, whether all or selected entries are exported. Each export SHALL use the saved setting value at the moment the export starts.

#### Scenario: Exporting a saved history with redaction on
- **WHEN** HAR export redaction is on and the user exports selected entries of a saved history as HAR
- **THEN** the selected entries are redacted exactly as they would be in a capture export

#### Scenario: Setting changes during an export
- **WHEN** an export starts with redaction off and the user saves redaction on before it finishes
- **THEN** that export finishes without redaction, and the next HAR export is redacted

### Requirement: Sensitive name matching
Redaction SHALL use a fixed, built-in name list, compared case-insensitively after removing `-`, `_`, and `.`. A name SHALL match when it equals `auth`, `pwd`, `otp`, `session`, `csrf`, `xsrf`, `jwt`, `assertion`, `codeverifier`, or `cookie`, or ends with `authorization`, `token`, `secret`, `password`, `passwd`, `passcode`, `apikey`, `privatekey`, `signature`, `credential`, or `sessionid`. URL query and form parameters SHALL also match `code`, `key`, and `sig`.

#### Scenario: Matching names
- **WHEN** a redacted HAR contains a header `X-Amz-Security-Token`, a query parameter `access_token`, a form parameter `client_secret`, and a JSON key `apiKey`
- **THEN** all four values are redacted

#### Scenario: Names that do not match
- **WHEN** a redacted HAR contains a header `Sec-WebSocket-Key` or `Access-Control-Allow-Credentials`, a query parameter `state`, or a JSON key `token_type`
- **THEN** those values are unchanged

#### Scenario: Parameter-only names
- **WHEN** a redacted HAR contains a query parameter `code` and a JSON key `code`
- **THEN** the query value is redacted and the JSON value is unchanged

### Requirement: HAR header and cookie redaction
A redacted HAR SHALL replace the values of headers whose names match with `[REDACTED]`, keeping every header field's name, casing, position, and count. `Authorization`-style values SHALL keep a leading scheme word. `Cookie` and `Set-Cookie` SHALL keep cookie names and `Set-Cookie` attributes and replace only cookie values. The HAR `cookies` arrays SHALL match the redacted headers. Empty values SHALL stay empty.

#### Scenario: Bearer token
- **WHEN** a request has `Authorization: Bearer abc.def.ghi`
- **THEN** the redacted HAR header value is `Bearer [REDACTED]`

#### Scenario: Request cookies
- **WHEN** a request has `Cookie: sid=1; theme=dark`
- **THEN** the header value is `sid=[REDACTED]; theme=[REDACTED]` and the request `cookies` array lists `sid` and `theme` with value `[REDACTED]`

#### Scenario: Response cookie attributes
- **WHEN** a response has `Set-Cookie: sid=1; Path=/; Secure; HttpOnly`
- **THEN** the header value is `sid=[REDACTED]; Path=/; Secure; HttpOnly` and the response `cookies` entry keeps its path, secure, and httpOnly values

#### Scenario: Header order and duplicates
- **WHEN** a request has two `X-Api-Key` fields between other headers, one of them empty
- **THEN** both fields keep their positions and casing, the non-empty one reads `[REDACTED]`, and the empty one stays empty

#### Scenario: Header without a match
- **WHEN** a request has `Content-Type: application/json`
- **THEN** its value is unchanged

### Requirement: HAR URL redaction
A redacted HAR SHALL replace URL user info, and the values of query and fragment parameters whose names match, in the request URL, `queryString`, the HTTP/2 and HTTP/3 `:path` request header, `Location` and `redirectURL`, `Referer`, `Content-Location`, and URLs inside error text. Other URL parts, parameter order, duplicates, and empty values SHALL stay unchanged, and `queryString` SHALL agree with the redacted request URL.

#### Scenario: OAuth redirect
- **WHEN** a response has `Location: https://app.example/cb?code=abc&state=xyz`
- **THEN** both `Location` and `redirectURL` carry a redacted `code` value and keep `state=xyz`

#### Scenario: Request URL and query string
- **WHEN** a request URL is `https://api.example/v1?key=secret&q=test`
- **THEN** the HAR `url` redacts the `key` value, keeps `q=test`, and `queryString` lists `key` as `[REDACTED]` and `q` as `test`

#### Scenario: HTTP/2 request path
- **WHEN** an HTTP/2 request has `:path: /v1?access_token=abc&q=test`
- **THEN** the `:path` header value redacts the `access_token` value and keeps `q=test`

#### Scenario: Token in a fragment
- **WHEN** a response has `Location: https://app.example/cb#access_token=abc&state=xyz`
- **THEN** both `Location` and `redirectURL` carry a redacted `access_token` value and keep `state=xyz`

#### Scenario: User info
- **WHEN** a request URL contains `user:pass@` user info
- **THEN** the HAR `url` contains neither the user name nor the password

#### Scenario: Error text
- **WHEN** an exchange failed with an error whose text contains the request URL including `?token=abc`
- **THEN** the HAR `_error` text contains the URL with the `token` value redacted

#### Scenario: Scheme-relative URL user info
- **WHEN** a response has `Location: //user:pass@app.example/cb?code=abc`
- **THEN** both `Location` and `redirectURL` redact the user info and the `code` value

#### Scenario: Apostrophes in error URLs
- **WHEN** an error contains a URL with `?q=O'Reilly&token=abc'def&password=secret`
- **THEN** the HAR `_error` text keeps `q=O'Reilly` and redacts the complete `token` and `password` values, preserving surrounding quotes and error text

### Requirement: HAR body redaction
A redacted HAR SHALL replace the values of matching URL-encoded and multipart form parameters. For JSON request and response bodies up to 4 MiB, it SHALL replace each non-null, non-empty scalar under a matching key, including inside nested objects and arrays, with `"[REDACTED]"`, keeping the other bytes. Other bodies SHALL be exported unchanged, and empty and missing bodies SHALL stay distinct.

#### Scenario: Login form
- **WHEN** a URL-encoded request body is `user=alice&password=hunter2`
- **THEN** `postData.params` lists `user` as `alice` and `password` as `[REDACTED]`

#### Scenario: Token response
- **WHEN** a JSON response body is `{"access_token":"abc","token_type":"Bearer","expires_in":3600}`
- **THEN** the exported text is `{"access_token":"[REDACTED]","token_type":"Bearer","expires_in":3600}`

#### Scenario: Matching key with a nested value
- **WHEN** a JSON body contains `"password": {"old": "a", "new": "b"}`
- **THEN** the exported text contains `"password": {"old": "[REDACTED]", "new": "[REDACTED]"}` with its original spacing

#### Scenario: Bodies outside the supported forms
- **WHEN** a body is binary, Base64-encoded, not JSON or a structured form, malformed JSON, or a JSON body larger than 4 MiB
- **THEN** it is exported unchanged

#### Scenario: Empty and missing bodies
- **WHEN** a redacted export includes an empty body and an entry whose cached body is missing
- **THEN** the empty body stays empty and the missing body is still reported in the missing-body count

### Requirement: HAR local detail removal
A redacted HAR SHALL omit the originating process executable path and the client address, address family, and port extensions. It SHALL keep the process name, process ID, server address, and connection IDs.

#### Scenario: Process attribution present
- **WHEN** an entry with an attributed process and a local client address is exported with redaction on
- **THEN** the `_app` extension keeps its name, ID, and PID, and has no path, and the entry has no client address, family, or port

### Requirement: Redacted HAR metrics
Redaction SHALL NOT change sizes, timings, states, or timestamps. `headersSize`, `bodySize`, `content.size`, `compression`, `timings`, and FlowLens timestamp and state extensions SHALL keep the values an unredacted export would write, including unknown values of `-1`.

#### Scenario: Redacted JSON body sizes
- **WHEN** a JSON response body shrinks or grows after redaction
- **THEN** `content.size`, `compression`, and `bodySize` equal the values of an unredacted export of the same entry

### Requirement: Redacted HAR marking
A redacted HAR SHALL carry a log-level `_redacted: true` extension and a `log.comment` stating that sensitive values were redacted. The export result notification SHALL say so. HAR import SHALL treat redacted values as literal text.

#### Scenario: Export notification
- **WHEN** a redacted HAR export completes
- **THEN** the notification reports the exported, skipped, and missing-body counts and states that sensitive values were redacted

#### Scenario: Importing a redacted HAR
- **WHEN** the user imports a redacted HAR file
- **THEN** the import succeeds and the history shows `[REDACTED]` wherever a value was replaced
