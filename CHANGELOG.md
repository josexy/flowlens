# Changelog

Each `## <version>` section becomes the release notes that the Software Update window shows for that version.

## 2.1.1

### Highlights

- Explore traffic distribution by process and host in Capture and History. Drag across the timeline to filter requests by time.
- Open request details in separate windows to compare requests side by side or follow live streams.
- Inspect DNS, TCP, TLS, and HTTP timings with interactive timelines that show connection reuse and overlapping transfers.
- Fixed API Collections selection when switching request tabs. Copied requests now open in their own tabs.

## 2.1.0

**Linux users, check for GTK 4.14 or later before installing.** An older FlowLens updater can replace the application directly from a signed archive and skip the installer check.

- Check the installed version with `dpkg-query -W libgtk-4-1` on Debian or Ubuntu, `rpm -q gtk4` on RPM systems, or `pacman -Q gtk4` on Arch Linux.
- If GTK 4 is missing, older than 4.14 or unconfirmed, defer the update and keep your current build. WebKitGTK is unnecessary.
- If the new app cannot start, quit FlowLens and reinstall your previous compatible version from [Releases](https://github.com/josexy/flowlens/releases) using the same installation method. Keep the data directory intact. Older clients cannot automatically roll back this upgrade after a failed launch.

### Highlights

- Inspect native gRPC calls in Capture and History. Decode messages with the Proto Library using imported `.proto` files or server reflection.
- Send unary and streaming calls from the new gRPC editor and save drafts in API Collections.
- Switch between traffic previews with less flicker. Large histories, WebSocket messages, and image previews use less memory.
- Fixed issues with canceled uploads, disk caching, and context menus.

## 2.0.4

- Inspect URL-encoded form and `multipart/form-data` bodies with new Form and Multipart body views in capture, saved history, and Request Editor responses. File parts open a detail dialog with Text, image, or Hex previews and a Save part action; large bodies parse in the background.
- Optional HAR export redaction (`Settings > Storage > Export`, off by default) masks credential headers, cookies, URL user info, sensitive query/fragment parameters, form fields, and JSON fields up to 4 MiB, and omits process paths and client addresses while keeping non-HAR exports unchanged.
- Rename saved histories without rewriting HBIN files; updated names stay in sync across the history list, open tabs, categories, and export filename suggestions.
- Save a capture session directly from the capture tab's context menu, and refresh the saved history list immediately after saving.
- Reduced memory allocations and spikes during periodic capture saves and disk spills by reusing write buffers and avoiding redundant body copies.
- Fixed method selector border gaps at fractional display scales and restored context menu hover highlights in message detail dialogs.

## 2.0.3

- Pause live HTTP/HTTPS requests and responses with breakpoint rules. Edit the request method, path, query, headers, and body, or the response status, headers, and body, then execute or abort. Bodies can be replaced with text or a file.
- Aborting a breakpoint retains eligible, fully buffered bodies for inspection, history, and export. Unexecuted draft edits are not saved, and unavailable bodies stay distinct from empty bodies.
- Breakpoints manage `Content-Length`, `Transfer-Encoding`, and `Trailer` automatically, so editing these fields no longer prevents execution or overrides outgoing framing.
- Toggle Rewrite Rules and Breakpoints from the capture toolbar; right-click to enable or disable individual saved rules. Turning breakpoints off also releases waiting exchanges unchanged.
- Optional background update checks run every 6 hours, 12 hours, day, or week and show a notification dot when a release is available. Checks default to off and never download or install automatically.
- Fixed the Categories sidebar briefly jumping when switching back to it.
- Memory statistics reuse sample buffers and avoid redrawing windows while the Memory page is inactive.

## 2.0.2

- Capture and history tables, detail viewers, and window icons use less memory.
- History details show headers right away and load bodies only for Raw, Body, or WebSocket. Switching rows no longer flashes a blank panel or a brief spinner.
- Fixed zstd decoding: a small response could hold up to 512 MiB of memory, a corrupt body could hang a request editor send, and disconnecting an encoded SSE stream could reuse a decoder still in use.
- zstd bodies that declare a window over 8 MiB are no longer decoded: capture forwards them unchanged, and request editor sends and body rewrite rules report a decoding error.
- API Collections show WebSocket requests as WS instead of GET.
- Switching traffic tabs or closing history keeps the current sidebar section and its collapsed state.

## 2.0.1

- Pause recording while the proxy keeps forwarding traffic. Stop Proxy is now in the proxy button's menu.
- Tighter spacing in every window shows more traffic and editor content.
- Clearing cache files or all data in `Settings > Storage` refreshes open windows right away.
- Restart notices name the changed settings in the current language.
- Fixed proxy restarts failing with "address in use", and flicker in the traffic table and proxy controls.
- Linux packages no longer depend on WebKitGTK.

## 2.0.0

FlowLens is now a native desktop application built on MyGo instead of a web view.

- Every window, including capture, the request editor, rewrite rules, Python plugins, API Collections, settings, and Software Update, is drawn natively.
- Updates are signed: an update installs only after its signature matches the key built into the application.
- macOS keeps process attribution with icons and the managed system proxy. Windows and Linux builds no longer need cgo.
- A response in the request editor now shows the time the client measured for it.
- The "Use pointer cursor" setting is removed: controls show the system's default cursor. Your other settings are kept.
- Traffic tables use native selection: Ctrl/Cmd-click adds or removes rows and Shift-click selects a range. Enter, double-click, or Show opens details; Close details preserves selection. This replaces the former Shift-toggle and Ctrl/Cmd-detail gestures.

### Installing this version

- Versions 1.0.x cannot update to this release on their own. Install it once from the release page; your data is picked up.
- AppImage and portable ZIP packages are no longer published. Windows uses the installer; Linux offers Debian and RPM packages or the tar archive. Linux packages require GTK 3, without WebKitGTK.
- Histories saved by this version use a new file format and need 2.0.0 or later to open. Histories saved earlier still open.
