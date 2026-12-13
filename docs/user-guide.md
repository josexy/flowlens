# FlowLens User Guide

This guide covers day-to-day workflows in FlowLens. For installation and building from source, see the [README](../README.md).

Use the sidebar to switch workbench pages. Drag its divider to resize it, or click the active navigation icon to collapse it. Settings open in a separate window; **Settings > General** controls interface and code font sizes.

Switching workspace tabs or closing a history tab keeps the current sidebar section and its expanded or collapsed state. Categories follows the traffic source selected by the capture or history tab.

## Contents

- [Set Up Capture](#set-up-capture)
- [Inspect Traffic](#inspect-traffic)
- [History and HAR](#history-and-har)
- [Request Editor and WebSocket Client](#request-editor-and-websocket-client)
- [API Collections](#api-collections)
- [Rewrite Rules](#rewrite-rules)
- [Breakpoints](#breakpoints)
- [Python Plugins](#python-plugins)
- [Keyboard Shortcuts](#keyboard-shortcuts)
- [Windows and Tray](#windows-and-tray)
- [Settings, Logs, and Storage](#settings-logs-and-storage)
- [Update FlowLens](#update-flowlens)
- [Security](#security)

## Set Up Capture

Start the proxy from the toolbar and point your client to its listener address.

| Setting | Default |
| --- | --- |
| Mode | `HTTP` |
| Host | `127.0.0.1` |
| Port | `8080` |
| Process attribution | Enabled |
| Upstream proxy | `System Proxy` |
| Use built-in CA certificate | Enabled on new installations |

Changing the listener address, proxy mode, or CA certificate may require restarting a running proxy. Listening on `ALL` (`0.0.0.0`) exposes the proxy to every device that can reach this machine.

Upstream proxy modes:

- **`No Proxy`:** Sends traffic directly to upstream targets.
- **`System Proxy`:** Uses the operating-system or environment proxy configuration.
- **`Custom Proxy`:** Routes upstream traffic through the configured proxy URL.

### Pause Recording Without Disconnecting Clients

- **Start Proxy** begins forwarding and recording.
- **Pause** stops recording new traffic while forwarding continues. **Resume** records new traffic in the same session; skipped traffic is not recovered.
- Choose **Stop Proxy** from the button's dropdown to stop forwarding.

Previously admitted requests, downloads, SSE streams, and WebSocket connections continue recording to completion while paused. Requests and connections started while paused stay unrecorded; each HTTP request on a reused connection gets its own decision. Existing records remain available to inspect, save, and export.

Clear/restart-capture actions and configuration-driven proxy restarts preserve pause. An explicit Stop followed by Start enables recording, and pause is not saved across application restarts. **Toggle Proxy** shortcuts still start/stop forwarding; **Toggle Recording** is a separate command with no default binding. Configure both under **Settings > Shortcuts**.

### MITM Certificates

HTTPS decryption requires a CA trusted by the client. Configure it in **Settings > Proxy**, add it to the client's trust store, and restart the proxy when prompted.

- **Built-in CA:** Enabled on new installations. FlowLens generates a pair only when both managed files are absent and reuses valid files. Incomplete, invalid, expired, or unreadable files require manual repair with **Generate CA / Regenerate CA**; Settings remains accessible.
- **Custom CA:** Disable **Use built-in CA certificate** and select both a certificate and private key. FlowLens never generates or overwrites custom files. Switching modes preserves custom paths and does not change trust. Upgrades retain earlier paths in custom mode.

#### Current-User Trust on Windows and macOS

Save CA mode/path changes, then use the shield button to install or uninstall the configured CA. Installation validates the certificate and matching private key but installs only the public certificate. Applications with separate trust stores need their own setup.

| Platform | Trust location and behavior |
| --- | --- |
| Windows | Current user's **Trusted Root Certification Authorities**, without a confirmation dialog. Machine-wide certificates are neither shown nor removed. |
| macOS | Login keychain, trusted for `ssl` and `basic`. Authentication may be required. Canceling can leave an **installation incomplete** state; uninstall before retrying. No System keychain changes or `sudo`. |
| Linux | Manage trust manually. |

Uninstall removes only the exact certificate and user trust record, keeping files on disk. It works with an expired certificate or missing private key, and on macOS can remove orphaned trust records. Uninstall installed or incomplete trust before regenerating. FlowLens never replaces trust automatically or removes older CAs. If trust status cannot be read, reopen **Settings > Proxy** to retry.

### Managed System Proxy

The toolbar's system-proxy control temporarily points operating-system proxy settings at the active FlowLens listener:

- **Windows:** Supports HTTP/HTTPS. SOCKS5 is disabled because WinINet clients do not reliably support a SOCKS system proxy.
- **macOS:** Supports HTTP/HTTPS and SOCKS5.
- **Linux:** Not offered.
- **Bind address:** A listener bound to `ALL` (`0.0.0.0`) configures the system proxy as `127.0.0.1`.

FlowLens snapshots the original system proxy settings in memory and restores them on normal shutdown. If you or another application modifies the system proxy in the meantime, FlowLens leaves the newer configuration untouched. After a crash, forced termination, or power loss, restore the system proxy manually in OS network settings—restarting FlowLens cannot recover a lost in-memory snapshot.

### DNS Cache

Click the globe button beside the HTTP cache control, enable caching, set an expiration of `1`–`3600` seconds, and click **Apply**. Defaults are disabled and 60 seconds; settings persist across restarts.

Capture, Request Editor, resend, and WebSocket connections share up to 1,024 successful domain lookups. The duration is FlowLens's expiration period, not the DNS record TTL. An upstream proxy may resolve destinations itself.

**Clear cache**, disabling, or changing the duration evicts entries without interrupting active connections. Stopping capture keeps the cache; quitting releases it. These controls do not affect OS/upstream caches or update checks.

## Inspect Traffic

### Traffic Tables

- **Show or hide columns** by right-clicking a header or pressing `Shift+F10` on a focused header. The table updates after each choice and the menu stays open. Choose **Show all columns** to restore them.
- **Sort** by clicking a header or pressing `Enter` or `Space` on a focused header. Repeat to cycle through ascending, descending, and unsorted.
- **Resize columns** by dragging dividers. Widths, order, and visibility save automatically. Path initially fills available space. Manually resized columns keep their widths, with horizontal scrolling when needed.
- **Selection:** Click selects a row; `Ctrl`-click (`Cmd` on macOS) toggles it; `Shift`-click selects a range. With table focus, use arrows to move, `Shift`+arrows to extend, and `Primary+A` to select all.
- **Details** open with `Enter` or **View**. Double-click without modifiers to toggle the panel. **Close details** keeps the selection and returns focus to the table. Deselecting the last row closes the panel.
- **Quick browsing** works in both live capture and history. `↑` and `↓` move the selection immediately, including with `Shift`. The open panel waits 120 ms after the last move before loading the selected row. Click a row or press `Enter` to start loading it immediately.
- **Long values:** Shortened cells end in `…`. Copy or inspect the record for full values; search, sorting, and exports use the complete record.
- **Cleanup:** Clearing/restarting capture releases its view caches. Closing details or changing records releases the previous viewer; reopening reloads it. Stopping the proxy keeps captured records. See [memory use](#check-flowlens-memory-use) for delayed OS memory recovery.
- **Exports:** Capture/history menus export all or selected entries as CSV/HAR. Row menus also save individual requests, responses, headers, bodies, or combined exchanges.

### Categories

Filter traffic by domain, process, or URL structure. Click a group header to expand or collapse it independently. Multiple filters can remain active, including filters hidden by sidebar search.

Use `Tab` to enter lists, `Up`/`Down` to move, and `Enter`/`Space` to toggle filters. In the URL tree, `Left`/`Right` collapses or expands branches. Right-click or use `Menu` / `Shift+F10` for request actions.

Search text, filters, and expanded nodes are kept when you switch pages or collapse the sidebar. Opening another history starts with fresh navigation.

### Bodies

Opening a live record on Overview and Headers leaves the body unloaded. Switch to Raw, Body or WebSocket to read it. Leaving live capture stops updates to the hidden panel. Returning to it loads the latest data for the visible tabs. Click a WebSocket message preview to read, copy or save the complete message.

When you switch rows, the previous detail can stay visible while FlowLens reads the selected body and prepares its preview. You can close the panel during this time. The previous tabs and content actions are disabled. After 180 ms of loading, a spinner replaces the previous content.

- **Text and Raw:** Show the full body with search, selection, copy, save, and optional wrapping. At 512 Ki characters total or 128 Ki characters on one line, syntax highlighting and bracket matching are disabled.
- **Binary:** Raw and Fmt are hidden. Images open in Image and multipart forms in [Multipart](#forms); other binary content opens in Hex. Unavailable tabs switch automatically; text-based formats such as SVG retain Raw.
- **Images** support PNG, JPEG, GIF, WebP, BMP, SVG, AVIF, and ICO. Large raster previews are scaled to 2,048 pixels on the longest side. The info bar shows the original dimensions and saving preserves the original bytes. Animation shows a still frame. ICO previews one stored image up to 256×256 px. Undecodable images remain available in Hex (and Raw for text).
- **Hex:** Renders visible rows only, supporting large bodies without pagination.

#### Forms

URL-encoded (`application/x-www-form-urlencoded`) request and response bodies open on the **Form** tab, and `multipart/form-data` bodies on the **Multipart** tab, in capture/history details and in the Request Editor response. **Hex** stays available, as does **Raw** for text bodies. The toolbar saves the original body; **Form** also copies it.

- **Fields:** Rows keep the body's order, duplicates, casing, and empty values. **Form** decodes fields as the **Query** tab does: `+` becomes a space, and malformed escapes stay as written.
- **Multipart values:** Text fields show their text; click one to read the whole value. File uploads show only an icon and their file name, with an image icon for images (an image type, or a generic type with an image extension such as `.png`). Click one to open its details, which show its type and size.
- **Part details:** Text files open in **Text**, showing the whole file with **Wrap** and **Copy text**. Images open in **Image**, which works like the body image preview (`Ctrl`+wheel to zoom, drag to pan, right-click to zoom or save). Both have **Hex** beside them, and other binary files open in **Hex**. **Save part** writes the part's exact bytes, suggesting its file name.
- **Incomplete bodies:** When a body ends before its closing boundary, or reading stops at a malformed part, the parts read so far are listed with a notice. A body without a usable boundary shows a message instead; inspect it in **Hex** or save it.
- **Limits:** Up to 10,000 rows are listed, with a notice when there are more. Values longer than 8 KiB are shortened with `…`, with a notice; text files show in full in their details, and saving still writes the complete body. Large bodies are read in the background.

#### Server-Sent Events (SSE)

`text/event-stream` responses open on the **SSE** tab in the Request Editor and in capture/history details:

- Complete events appear in arrival order with their event type, effective ID, and a data preview (drag column dividers to resize). Click any row to inspect the full data or original event block, with formatted JSON for small JSON payloads.
- Scrolling up pauses auto-scrolling; click **Jump to latest message** to resume following new events.
- Heartbeats and control-only blocks appear only in the **Raw** tab.
- Incomplete events lacking a terminating blank line are omitted, even after the stream closes.
- Encoded binary bodies cannot be parsed as SSE; save them or inspect them in **Hex**.
- The response toolbar copies or saves the full response, whereas the message dialog copies or saves only its selected view. The event list is reconstructed from the response body and adds no per-message timestamps.

### Timing and Sizes

The **Timing** panel reports the request and response timeline measured at the upstream transport boundary, along with DNS, TCP connect, and TLS handshake durations for the underlying connection:

- Connection-setup phases are shared across requests that reuse a connection and are not added to an individual request's **Total Duration**.
- Unavailable or incomplete values display `—`.
- A shared DNS cache hit reports a DNS duration of `0`.
- Header sizes measure the UTF-8 text displayed in the **Raw** panel (excluding HPACK compression and HTTP/2 frame overhead). Body sizes measure bytes as transferred on the wire before decompression.

See [Traffic Metrics and HAR](technical/traffic-metrics-and-har.md) for exact definitions.

### Process Attribution

Process attribution is enabled by default under **Settings > Proxy** and applies only to direct local connections (remote clients are marked as remote and skipped).

- The traffic list shows each process's icon and name when available; the detail panel includes process name, PID, app ID, executable path, and lookup status.
- Lookups run asynchronously and never delay proxy connections, so text metadata may appear before the icon finishes loading.
- Process metadata is saved with history; icons are loaded separately and cached under `cache/process-icons`.
- Missing permissions or unavailable metadata display a placeholder without interrupting capture.

## History and HAR

Saved capture sessions appear under **History** and persist across restarts. Use `Tab` to reach the list, arrow keys or `Home`/`End` to move, and `Enter` to open a session. Right-click or `Menu`/`Shift+F10` opens its actions.

Choose **Rename** from a saved session's menu, enter up to 120 characters, then press **Enter** or **Save**. Names are trimmed and saved across restarts. Leave the name empty to use its creation date, including for imported HAR files. The list, open history tab, Categories source, and subsequent export filename suggestions update without changing the session's rows, selection, or scroll position. Rename stays available during exports and is disabled while **Clear All** runs.

The live **Capture** sidebar item also offers **Rename**. Its name carries into the saved session; an empty name restores the default **Capture** label.

Right-click the **Capture** workspace tab and choose **Save** at the top of its menu to save the current session to History and immediately begin a new capture session. After **Save** or **Save and Restart** succeeds, the History list refreshes automatically while live capture stays selected. Save is unavailable when the session is empty or a capture restart is in progress.

Only the open history's rows stay in memory. Opening another history replaces it, and closing the history tab releases it and returns to live capture. If a history fails to load, the previous one stays open. FlowLens caches up to four recent indexes and evicts older ones sooner for large histories.

Details show headers and metadata first; bodies load only when you open **Raw**, **Body**, or **WebSocket**. When you switch rows, the previous view stays for up to 180 ms, with its content actions disabled, so fast reads do not flash a spinner. Slower reads show a loading indicator.

### Importing HAR Files

Click **Import HAR** beside the History refresh button, or drag and drop `.har` files onto the capture or history table:

- Files import one by one, each into a new history named after the file (re-importing the same file creates another history). The first imported history opens automatically.
- The import summary reports imported files and entries, skipped entries, unavailable bodies, and failed files. Canceling the file picker makes no changes.
- Supports HAR 1.2 and common HAR 1.1 fields, including UTF-8 BOM files.
- Limits: `512 MiB` per file, `32 MiB` per entry, and `100,000` entries per file.
- Invalid JSON, cancellation, or write errors roll back that file; invalid individual entries are skipped.
- The history's creation date reflects the import date while individual requests preserve their original timestamps. Source files are never modified or copied.
- Requests whose bodies were absent from the HAR archive cannot be resent, edited, or copied as complete requests.

### Exporting and HBIN Format

- **HAR export:** HTTP/HTTPS exchanges and WebSocket handshakes export as HAR 1.2; raw TCP tunnels and WebSocket frames are skipped. Entries with missing cached bodies still export and are counted in the summary. Re-exporting an imported history does not reproduce every original HAR field.
- **HBIN format:** New histories write HBIN v3 (requiring FlowLens 2.0.0+). HBIN v1 and v2 histories still open (v1 histories show `—` for connection timings). Files with unknown format versions are skipped without being deleted.
- **Redacting HAR exports:** Turn on **Redact HAR Exports** in **Settings > Storage > Export** and save. HAR exports started afterward, from the capture or a saved history, replace credentials with `[REDACTED]`: authorization header values (keeping the scheme, such as `Bearer`), cookie values, URL user info, and the values of URL parameters, form fields, and JSON keys (in bodies up to `4 MiB`) with sensitive names such as `password` or `access_token`. They also leave out the local process path and client address. Sizes and timings stay as captured, and both the file and the export notification say it was redacted. Matching uses names only, so other body formats, larger bodies, and secrets under unlisted names stay unchanged; see [Redaction](technical/traffic-metrics-and-har.md#redaction) for the rules.
- **Privacy warning:** CSV, Request, Response, Headers, Body, and Request + Response exports are never redacted, and HAR files are redacted only with the setting on. Exports can include authorization headers, cookies, payloads, and local process paths. Review them before sharing.

## Request Editor and WebSocket Client

Open a new **HTTP Request Editor** or **WebSocket Client** tab using the **+** button in the tab bar, edit a captured request from its row menu, or open a saved request from **API Collections**.

### Request Transport Settings

- **HTTP query encoding:** Type Unicode and spaces directly in query names and values. Sending percent-encodes Unicode, converts spaces to `%20`, and converts `%` without two following hex digits to `%25`. Valid escapes and query structure are preserved. The same rules apply after scripts and on redirects. The input stays unchanged; capture shows the sent URL. Whitespace around the URL is trimmed; use `%20` for an intended trailing space.
- **Query table:** Editing or copying rows encodes spaces as `%20` and literal `+` as `%2B`. To send the literal text `%2F`, enter it in the table or type `%252F` in the URL. Viewing rows does not re-encode the URL.
- **Fragments:** `#` and its suffix are not sent: `/get?q=a#section` sends `/get?q=a`. Use `%23` for a literal `#` in a path or query value. The input retains its fragment.
- **Proxy:** `No Proxy`, `System Proxy`, `MITM Proxy`, or `Custom Proxy`.
- **Protocol:** Automatic negotiation, or forced `HTTP/1.1` or `HTTP/2`.
- **Max Redirects** (**Settings** tab): Defaults to `0` (do not follow redirects). The initial request does not count—`1` follows `A → B` and returns `B`'s response even if `B` redirects again. Reaching the limit returns the last response without an error, and the request timeout covers the entire redirect chain.
- **TLS profile:** HTTPS and WSS requests support Go, Chrome, Firefox, Safari, Edge, iOS, Android 11 OkHttp, and randomized-ALPN ClientHello profiles.
- **Skip TLS Verification** (**Settings** tab): Per-tab and off by default. Applies to the client's own TLS connections (including HTTPS proxies); a MITM proxy still verifies upstream certificates according to its own settings.
- **HTTP/2 fingerprint:** Four-part `SETTINGS|WINDOW_UPDATE|PRIORITY|PSEUDO_HEADER_ORDER` string (ignored when `HTTP/1.1` is forced).

### Headers, Key/Value Grids, and WebSocket Controls

- **Header order:** Headers are sent in the exact order shown. The URL controls routing, while FlowLens manages pseudo-headers, `Host`, body framing, generated `Content-Type`, and fallback `User-Agent`. A header layout that the selected protocol cannot emit losslessly is rejected rather than silently reordered.
- **Key/value grid editing:** Press `Tab` to move between editable cells and `Enter` or `Space` to start editing with text selected. `Enter` commits without inserting a newline, `Tab`/`Shift+Tab` commits and advances, `Esc` reverts, and clicking outside commits. Confirming an IME composition keeps the cell editor open.
- Canceling input method composition restores the selected text in an editable cell, request URL or code editor. Confirming a candidate replaces the selection. In a grid, press `Esc` after composition ends to revert the entire cell edit.
- **WebSocket Client:** Lists sent and received frames; click the direction button to cycle between all, sent, and received messages. **Clear Messages** empties the list without closing the connection.
- **Python scripting:** The HTTP Request Editor supports global plugins and per-request scripts; see [Python Plugins](#python-plugins).

## API Collections

Use a request tab’s menu to save it into an API Collection folder. The dialog reveals the last chosen folder. Click a folder to choose it, or use its arrow to browse subfolders without changing the destination. Check the path below the tree before saving.

Saving a linked tab updates its existing entry. Saved requests preserve transport settings, ordered headers, body, and Python script source. Script enable switches default to off when reopened.

- **Request types:** HTTP entries show a braces (`{}`) icon and their method (such as `GET` or `POST`). WebSocket entries show a chat icon and `WS`.
- **Organize:** **New Folder** (toolbar) and **New Child Folder** (folder menu) open a name dialog (`Enter` or **Create** saves). Drag a request or folder directly from its row onto a folder to move it. Exit multi-select mode before dragging. Hold over a collapsed folder to expand it or drag near the edges to scroll. Move nested folders to the top level with **Move to Root** via the menu or root drop zone (requests must live inside a folder). Press `Esc` to cancel a drag.
- **Keyboard navigation:** Press `Tab` to enter the tree, `Up`/`Down` to move focus, `Left`/`Right` to collapse/expand folders, and `Enter`/`Space` to select a folder or open a request. Clicking a folder toggles it, while its chevron only expands/collapses. In multi-select mode, click or `Space` toggles a row and `Shift` selects a range (selecting a folder does not select its children). Right-click or press `Menu` / `Shift+F10` for row actions.

## Rewrite Rules

**Rewrite Rules** in the sidebar redirect URLs and modify headers, query parameters, and UTF-8 bodies on **live HTTP/HTTPS proxy traffic only**. The Request Editor, resend, imported history, WebSocket, `CONNECT` tunnels, and raw TCP bypass rewrite rules.

From the capture toolbar, click **Rewrite Rules** to toggle the master switch (hover for the current state and enabled count), or right-click it (`Menu` / `Shift+F10` when focused) to check or uncheck saved rules without leaving your current tab. Each toggle saves immediately while keeping the menu open, works even when the master switch is off, omits unsaved drafts, and leaves unavailable rules disabled. Choose **Open** at the bottom of the menu to edit or reorder rules.

### Example: Redirect an Endpoint

1. Create and name a new rule, and choose method `GET` or `ALL`.
2. Set the URL pattern to `https://api.example.com/users/*?token=*` and the **Redirect** target to `https://test.example.com/accounts/${1}?token=${2}`.
3. Use **Match test** to verify the expanded target without sending network traffic.
4. Save the rule, enable it, and turn on the master switch (new rules start disabled).

### Matching, Actions, and Lifecycle

- **Patterns:** Match the full URL. Scheme/host are case-insensitive; path/query preserve case and encoding. Each `*` captures text, `\*` matches a literal star, and `?` is literal. Redirect targets use `${1}`, `${2}`, etc., `$$` for `$`, and an absolute HTTP/HTTPS URL with the complete query. Redirects change routing without a `302`; **Keep current Host** preserves Host.
- **Header/query edits:** Run in row order. **Add** appends; **Set** replaces the first match and removes duplicates, or appends if absent; **Delete** removes all matches. Header names are case-insensitive; query names are case-sensitive.
- **Order:** Clear the search filter and drag rules to reorder; release saves, `Esc` cancels. Rules match the original request once and run top to bottom in each phase. Saved changes affect new requests; in-flight requests keep their snapshot.
- **Drafts:** **Save** (`Primary+S`) commits; **Revert** restores saved content. Switching rules preserves drafts. Enable switches and ordering save immediately. Resolve conflicts before overwriting. **Delete** permanently removes the rule and unsaved edits; failed operations preserve drafts. Quit/restart prompts offer save, discard, or cancel; forced exits lose drafts.
- **Bodies:** Literal or Go regex replacement supports UTF-8 text (`$1`, `$$`). Each stage is limited to 8 MiB and each body phase to 10 seconds, with additional regex bounds. Streaming, binary, non-UTF-8, and bodyless responses reject edits. **Any rewrite failure aborts the exchange.**
- **Preview:** Choose **Regex replace**, enter a sample, and click **Preview**. Edits refresh the match count and inline diff; the pencil returns to editing. Copy uses the sample or result, and is disabled while pending/failed. Large inputs show plain results. Preview sends no traffic and saves neither rules nor samples.
- **Startup:** Editing and proxy startup wait for rules to load. A load failure requires fixing the error and restarting. Unsupported rules remain visible but do not run.

Capture, history, and exports record rewritten traffic. See [HTTP Rewrite Rules](technical/http-rewrite-rules.md) for exact matching, preview, and processing limits.

## Breakpoints

Use **Breakpoints** in the sidebar (`Primary+7`) to pause **live HTTP/HTTPS proxy traffic**, inspect or edit it, and then forward or abort it. Request Editor sends, resends, WebSocket traffic, `CONNECT` and raw TCP tunnels, and passthrough hosts are never paused.

From the capture toolbar, click **Breakpoints** to toggle breakpoints on or off; turning them off while requests are paused also releases every waiting exchange unchanged. Right-click the button (`Menu` / `Shift+F10` when focused) to toggle breakpoints or saved rules—even while the master switch is off—or choose **Open** to switch to the **Breakpoints** sidebar.

### Create and Run a Breakpoint

1. Create a rule, name it, choose an HTTP method (default `ALL`), enter a URL pattern such as `*://api.example.com/*`, and choose **Request**, **Response**, or both.
2. Save (`Primary+S`), enable the rule, and turn on **Enable breakpoints**. New rules start disabled.
3. To change the order, clear the search filter and drag rules. Matching rules run top to bottom after rewrite rules, and each passes its edits to the next.
4. When matching traffic arrives, **Breakpoints Executor** opens. Edit the request's method, path and query, headers, or body, or the response's status code, headers, or body. Then choose **Execute**, **Skip Remaining** (execute and skip later rules in this phase), or **Abort**.

### Inspect and Edit a Paused Exchange

- Select an item in the queue on the left; drag the divider to resize the queue. The right side shows the method or status, the URL, and the actions.
- Requests have **Query**, **Headers**, and **Body** tabs. Responses have **Headers**, **Body**, and **Original Request**, which compares the original and final method and URL.
- **Change the method:** choose `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, or `TRACE`, or keep an unusual method the client sent. A `HEAD` request stays `HEAD`.
- **Change the path or query:** edit the field after the scheme and host; the **Query** tab follows your typing, and editing rows updates the field. The scheme and host are fixed, and the request still goes to the same server. Encoding you type, such as `%2F`, is sent as typed. Pressing Enter in the field does not execute.
- Use the pane toolbar to add, clear, or revert query and header rows. An added blank query row leaves the URL unchanged. **Revert changes** in the bottom bar undoes every edit to the selected item, including the method, path, body type, and chosen file.
- **Automatic framing:** FlowLens manages `Content-Length`, `Transfer-Encoding`, and `Trailer`. Disabling or editing these rows does not override outgoing framing or prevent Execute/Skip Remaining. Body changes determine the new length. Inspect the effective headers in **Capture** or at the next breakpoint.
- **Replace a body:** choose a **Data Type** in the **Body** tab. **None** sends an empty body. **Text** replaces the body with what you type. **File** sends a file you choose or drop on the pane, up to 8 MiB. Until you change the type, the text, or the file, the original body is sent unchanged.
- **Binary bodies:** a buffered body that is not text, such as an image, starts as **File** and shows its size and `Content-Type`. You can replace it with None, Text, or a file, but it cannot be viewed in the executor; use the traffic detail after it is released.
- **Set `Content-Type` yourself:** changing the body type never changes headers. **Text** needs a text `Content-Type` (or none); a file's name never changes it.
- **Compression:** text and files are treated as uncompressed content and compressed with the message's `Content-Encoding`, so an already compressed file would be compressed again. To send a file's bytes exactly, remove or change `Content-Encoding` in **Headers**.
- Changing a non-HEAD response from **204/304 to 200** starts with **None**; choose Text or File for the new body. Changing to **204/304** removes the body when you execute.
- Streaming, oversized, and slow bodies cannot be replaced: they are sent as they arrive, and their **Data Type** stays locked.
- The bottom bar shows the rule and protocol. On HTTP/1, Abort closes the connection and can affect other requests on it, and later requests can wait behind a paused one; hover the info icon for details. On HTTP/2, Abort affects only that request.

### Queue and Limits

- Breakpoints work while recording is paused. Click the status-bar badge to open the executor, or right-click a `Paused` row and choose **Open breakpoint**.
- **Execute All** and **Abort All** release every waiting item unchanged. With the system proxy on, avoid broad patterns such as `*` or `https://*`; when items are waiting, **Disable & Execute All** in the Breakpoints sidebar turns breakpoints off and releases everything at once.
- After **Abort** or **Abort All**, open the recorded request in Capture or History to view, save, or export its fully buffered body. The record keeps the abort error; unexecuted draft edits are not saved. Streaming, oversized, incomplete, or undecodable bodies remain unavailable. This applies to newly aborted traffic and does not recover bodies missing from older histories.
- Closing the executor while items wait lets you execute all, abort all, or cancel. Quit and update prompts protect waiting items and unsaved rules.
- The queue holds 64 items. When it is full, new matches pass through and you get one warning until it drains. Requests over 8 MiB, or whose body takes longer than 10 seconds to arrive, pass through with a notification.
- Stopping a streamed (SSE) response in the client after Execute keeps what was received; it is recorded as canceled, not failed. A `502` with the error `"upstream connection closed before response headers were received"` means the proxy got no usable response from the server, not that the server sent `502`.

See [Live HTTP Breakpoints](technical/http-breakpoints.md) for method, path, and status-code rules, body replacement and encodings, timing, and cleanup.

## Python Plugins

The HTTP Request Editor can run global Python plugins and a per-request script. Configure a Python 3 interpreter under **Settings > Python**, then see the [Python Plugin Guide](technical/python-plugins.md) for setup, the Hook/Body API, limits, and examples.

In the **Python Plugins** workbench, the file toolbar creates, renames, and deletes plugin files:

- New files never overwrite existing ones; renaming keeps unsaved edits; deleting discards them after confirmation.
- `main.py` and `manifest.json` can be edited but cannot be renamed or deleted.
- File dialogs close on success and stay open on failure so you can retry.
- Select a plugin to return to its last open file and unsaved drafts. While the next plugin loads, the previous workspace stays visible with editing disabled.
- Drag plugins to reorder them (as with rewrite rules), and use the sidebar toolbar to open the managed plugins directory.

## Keyboard Shortcuts

Open **Settings > Shortcuts** to search commands, record or clear bindings, and restore individual or all defaults. `Primary` maps to `Cmd` on macOS and `Ctrl` on Windows and Linux. Menus and tooltips display your active bindings.

| Command | Default Binding |
| --- | --- |
| Save active request, settings, Python file/params, rewrite rule, or breakpoint rule | `Primary+S` |
| Open Settings | `Primary+,` |
| Switch workbench: Capture / Categories / API Collections / Rewrite Rules / Python Plugins / Memory / Breakpoints | `Primary+1` – `Primary+7` |
| New HTTP / WebSocket request | `Primary+N` / `Primary+Shift+N` |
| Close active tab | `Primary+W` |
| Next / previous tab | `Control+Tab` / `Control+Shift+Tab` |
| Send active request | `Primary+Enter` |
| Focus capture or history filter | `Primary+F` |

**Toggle Proxy**, **Toggle Recording**, **Toggle System Proxy**, **Clear Traffic**, and **Show Main Window** have no default binding.

- **Scope:** Application shortcuts trigger only while a FlowLens window is focused and the command applies to the active page, tab, or dialog. Text inputs and code editors retain normal keystrokes unless a command explicitly applies.
- **Single-step bindings:** Each command takes one binding; multi-key chords and alternate bindings are not supported.
- **System-wide shortcuts:** Optional global shortcuts for **Show Main Window** and **Toggle Proxy** are off by default. The OS may request approval or report conflicts, and Wayland portals may select the final key combination.
- **Keyboard navigation:** `Tab` and `Shift+Tab` move across sidebar entries, settings sections, and controls; `Enter` or `Space` activates focused entries. Row checkboxes and switches are separate tab stops. Collapsed sidebars and inactive pages ignore navigation keys, and code editors keep `Tab` for indentation.

## Windows and Tray

- Closing the main window hides FlowLens to the system tray by default; use the tray menu to restore or quit. To quit on close instead, change **When closing main window** in **Settings > General**.
- Only one instance runs per build mode; launching FlowLens again focuses the existing window.
- Window size, position, and maximized state persist across launches when possible.
- Settings open in a dedicated window and prompt before discarding unsaved edits.
- Switching between the custom and native title bar takes effect after restart. The native title bar follows the active theme; switch between light, dark, and system appearance from the sidebar.

## Settings, Logs, and Storage

| Section | Contents |
| --- | --- |
| **General** | Theme colors, UI and code fonts, animations, title bar, and close behavior |
| **Proxy** | Process attribution, upstream proxy, built-in or custom CA, extra trusted roots, and per-host client certificates |
| **Python** | Interpreter selection, hook timeout, and global plugin master switch |
| **Shortcuts** | In-app bindings and optional system-wide shortcuts |
| **Logs** | Log enablement, level, and log file actions |
| **Storage** | Body-cache threshold, WebSocket and history retention, HAR export redaction, cache cleanup, and storage usage |

Appearance edits preview across every open window immediately—save to keep them or discard to restore the saved theme. Animations default to on and respect the OS reduced-motion preference; turning them off makes transitions and loading indicators static.

### Logs

Logging defaults to enabled at `info` level. Logs write to `flowlens.log` inside the `logs` directory of your FlowLens configuration folder, rotating at `10 MiB` with up to five backups. Development builds also log to stdout/stderr. Use **Settings > Logs** to toggle logging, change the level, clear logs, refresh, or open the log folder.

If startup fails, FlowLens remains open and displays the failed step and error with **Retry**, **Open Log Folder**, and **Quit**. Startup failures are always logged even when logging is disabled.

Logs can contain hostnames, paths, API Collection names, and local file paths—review them before sharing.

### Local Storage

FlowLens stores all data in the operating system's user configuration directory:

- `flowlens.db`: Settings, rewrite and breakpoint rules, API Collection metadata, and plugin registry.
- History file pairs (`.hidx` index and `.hbin` data) and `api_collections/files`: Saved histories and managed request-body files.
- `logs/` and `cache/` (including `cache/process-icons`): Application logs, session body caches, and process icons.

On Unix-like systems, FlowLens creates directories with mode `0700` and database, history, log, and body-cache files with mode `0600`. Windows relies on the user's configuration directory permissions.

#### Cache Lifecycle and Cleanup

- Capture session body caches are deleted automatically once no longer needed: after **Save and Restart** or **Discard and Restart**, after the final shutdown save succeeds, and on the next launch if a previous exit was unclean or the final save failed. Saved histories and cached process icons remain intact.
- **Storage cleanup** (**Settings > Storage**) removes either caches only, or caches together with the current capture and readable saved histories. Cache-only cleanup archives a non-empty current capture to history first. History files in unsupported/unknown formats are preserved, and cleanup never deletes `flowlens.db`, API Collections, preferences, certificates, or logs.
- Open windows update immediately: the history list refreshes, a removed open history returns to live capture, Request Editor tabs drop references to deleted draft-cache files but keep the rest of each draft, and process icons reload. If cleanup partly fails, the error appears after the successful parts are applied.

### Check FlowLens Memory Use

Open **Memory** from the sidebar (`Primary+6`). Opening it for the first time in a run records one sample. **Start** polls at the selected interval until paused, **Refresh** records one sample immediately, and **Clear** resets the chart until you refresh or start again.

**Memory** reports the FlowLens process's own memory using your operating system's primary process metric (figures can differ from OS tools by one sampling interval and rounding):

| Platform | Equivalent OS Metric |
| --- | --- |
| **Windows** | The **Memory** column on the FlowLens process row in Task Manager (expand the group—the group total also counts Python Workers and other child processes) |
| **macOS** | The **Memory** column in Activity Monitor |
| **Linux** | `RES` in `top`/`htop` (`RSS` in `ps`) |

- **Memory** never includes Python Workers, which run as separate processes. If the OS metric cannot be read, it shows `-` as unavailable.
- **Heap in use** tracks live Go objects (such as captured traffic and caches), rising between garbage collections and falling after each cycle.
- FlowLens schedules a background memory check after clearing a large capture or closing a large history. Repeated checks are grouped together. Process memory can stay elevated while Go retains free pages for reuse. Expand **Go runtime details** to inspect total runtime memory, **Kept for reuse**, and **Returned to the OS**. Process memory also includes the native renderer, fonts, and system libraries outside Go's heap. For deep profiling, see [Memory Diagnostics](technical/memory-diagnostics.md).

## Update FlowLens

On Linux, [check the GTK 4.14 requirement](technical/building.md#linux-runtime-transition) before moving from the GTK 3 release to a newer build. Older clients can skip the installer check. If your system lacks a compatible runtime, keep your current version.

Open **Software Update** from the status bar and click **Check for updates**. Review the new version and release notes, then click **Install and restart**.

- **Automatic checks** (**Settings > General > Software Updates**): Off by default. Enable **Check for updates automatically** and choose every 6 hours, every 12 hours, daily (default), or weekly; saving takes effect immediately. Available releases add a notification dot to the status-bar update icon; hover for the version or click to open **Software Update**. Background checks fail silently and never download or install automatically.
- **Restart automatically when finished** defaults to on for the current session (persisting if you close and reopen the update window); clear it to install now and restart manually later.
- **Hide** or the window close button lets an active update continue in the background. **Cancel** stops a check or an active download; once downloading finishes, installation runs to completion without cancellation. If installation completes before a concurrent cancel takes effect, the update remains ready for restart.
- Automatic restart triggers only after installation succeeds and still honors unsaved settings, rewrite-rule drafts, breakpoint-rule drafts, and waiting breakpoints. Canceling a quit guard keeps FlowLens running—reopen **Software Update** from the status bar to restart later. Failed restarts can be retried without re-downloading. **Restart later** keeps the current version running until the next launch; it does not postpone installation.
- Development builds and non-writable installations show **Open release page** for manual installation.

## Security

- Use FlowLens only on traffic and systems you own or are authorized to inspect.
- Listening on `ALL` (`0.0.0.0`) exposes the proxy to reachable network devices; apply appropriate firewall and network controls.
- Anyone possessing your MITM CA private key can impersonate sites that trust that CA. Protect it carefully and remove or regenerate it when no longer needed.
- Captures, history, exports, API Collections, logs, cached bodies, and process metadata can contain sensitive secrets.
- Python plugins run as trusted local code with your user permissions; interpreter isolation (`-I`) is not a security sandbox.

Report security vulnerabilities through [SECURITY.md](../SECURITY.md), never in a public issue.
