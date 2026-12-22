<p align="center">
  <img src="resources/icon.png" width="112" alt="FlowLens application icon">
</p>

<h1 align="center">FlowLens</h1>

<p align="center">
  A local-first desktop MITM traffic inspector for HTTP, HTTPS, gRPC, WebSocket, and SOCKS5 workflows.
</p>

<p align="center">
  <a href="https://github.com/josexy/flowlens/actions/workflows/ci.yml"><img src="https://github.com/josexy/flowlens/actions/workflows/ci.yml/badge.svg" alt="CI status"></a>
  <a href="https://github.com/josexy/flowlens/releases/latest"><img src="https://img.shields.io/github/v/release/josexy/flowlens?display_name=tag" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/josexy/flowlens" alt="License"></a>
</p>

<p align="center">
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
</p>

FlowLens captures proxy traffic and lets you inspect, edit, replay, and organize requests. It is built in Go with [MyGo](https://github.com/egoist/mygo) and [nuxt-ui-go](https://github.com/josexy/nuxt-ui-go).

## Screenshots

Filter captured traffic by [host, process, or path](docs/user-guide.md#categories). Select a request and press `Enter` to inspect it. Here, `POST /v1/orders` returned `201 Created` in 128 ms. [View in the dark theme](screenshots/capture-dark-en.png).

[![The selected order request with its HTTP/2 headers and formatted JSON response side by side](screenshots/capture-en.png)](screenshots/capture-en.png)

| [Follow a WebSocket in a separate window](docs/user-guide.md#timing-and-sizes) | [Traffic distribution and timeline](docs/user-guide.md#traffic-tables) |
| :---: | :---: |
| [![A 32 ms WebSocket handshake and messages tracking order ORD-1042 from confirmation to delivery](screenshots/detail-window-en.png)](screenshots/detail-window-en.png) | [![Of 67 requests in the selected interval, 16 went to pay.example.com. Both highlighted requests returned 503.](screenshots/traffic-overview-en.png)](screenshots/traffic-overview-en.png) |

| [HTTP requests with Python hooks](docs/user-guide.md#python-plugins) | [Server-streaming gRPC calls](docs/user-guide.md#grpc-client) |
| :---: | :---: |
| [![Python hooks validate item quantities and add the cart ID to the order response](screenshots/http-python-en.png)](screenshots/http-python-en.png) | [![The gRPC client sends one tracking request and receives 13 delivery events](screenshots/grpc-stream-en.png)](screenshots/grpc-stream-en.png) |

| [WebSocket messages](docs/user-guide.md#request-editor-and-websocket-client) | [API Collections and image previews](docs/user-guide.md#api-collections) |
| :---: | :---: |
| [![The WebSocket client shows a JSON subscription alongside sent and received order updates](screenshots/websocket-en.png)](screenshots/websocket-en.png) | [![A saved GET request opens from the collection tree and displays the store icon as a PNG](screenshots/api-collections-en.png)](screenshots/api-collections-en.png) |

| [Preview a URL rewrite](docs/user-guide.md#rewrite-rules) | [Edit a paused request before forwarding it](docs/user-guide.md#inspect-and-edit-a-paused-exchange) |
| :---: | :---: |
| [![A rewrite rule captures the order ID and previews the matching URL on the staging server](screenshots/rewrite-en.png)](screenshots/rewrite-en.png) | [![Breakpoints Executor with eight paused exchanges and the selected order's editable JSON body](screenshots/breakpoints-en.png)](screenshots/breakpoints-en.png) |

## Highlights

- **Capture:** HTTP/HTTPS MITM, SOCKS5, SSE, and WebSocket traffic. Pause recording without disconnecting clients.
- **[gRPC inspection](docs/user-guide.md#grpc)** decodes HTTP/2 calls using definitions from `.proto` files or on-demand server reflection. [Send unary or streaming requests](docs/user-guide.md#grpc-client).
- **[Inspect traffic](docs/user-guide.md#inspect-traffic)** in the main panel or independent windows. Compare ordered headers and trailers, phase timings, and transfer sizes. View bodies as text, forms, images, or hex.
- **Send and replay:** HTTP Request Editor and WebSocket Client with proxy selection, TLS profiles, HTTP/2 fingerprints, and shared DNS caching.
- **Rewrite:** Redirect URLs and edit headers, queries, and UTF-8 bodies on live HTTP/HTTPS traffic, with regex previews.
- **Breakpoints:** Pause matching live HTTP exchanges, edit them, then execute or abort. Native gRPC bypasses breakpoints.
- [**Network Conditions**](docs/user-guide.md#network-conditions) lets you share bandwidth limits and add latency or jitter to live HTTP streams, globally or by rule.
- **Organize and script:** API Collections, local history, traffic categories, and optional Python 3 hooks with a per-tab console.
- **Import and export:** Import HAR files; export capture or history as CSV/HAR, or save individual requests, responses, headers, and bodies.
- **Desktop integration:** Local process attribution, signed updates, shortcuts, themes, and English/Chinese localization. Windows and macOS also offer system-proxy and current-user CA trust controls.

## Install

Download the latest release from [GitHub Releases](https://github.com/josexy/flowlens/releases/latest).

| Platform | Packages |
| --- | --- |
| Windows x64 / ARM64 | NSIS installer |
| macOS | Apple Silicon DMG or universal DMG |
| Linux x64 / ARM64 | Debian package (`.deb`), RPM package (`.rpm`), or a `.tar.gz` archive with `install.sh` |

**Starting with FlowLens 2.1.0, Linux builds require GTK 4.14 or later.** FlowLens 2.0.4 uses GTK 3. Neither requires WebKitGTK.

Older updaters can skip the installer check. [Check your GTK version](docs/technical/building.md#linux-runtime-transition) before upgrading. If you cannot confirm GTK 4.14 or later, keep your current build. If the upgrade fails to start, quit FlowLens and reinstall the [previous compatible release](https://github.com/josexy/flowlens/releases) without deleting your data.

Verify downloads against `SHA256SUMS`. Windows packages are unsigned and macOS packages use ad-hoc signing (not notarized), so operating-system security warnings are expected on first launch.

Use the status-bar update control to check for releases and choose **Install and restart**. FlowLens downloads and verifies the update before restarting. Installations without write access use the release page. See [Update FlowLens](docs/user-guide.md#update-flowlens) for cancellation and restart options.

Upgrading from 1.0.x requires one manual installation of 2.0.0 or later; existing data is retained.

## Quick Start

1. Start the proxy from the toolbar and point your client at `127.0.0.1:8080`.
2. For HTTPS, open **Settings > Proxy** and use the built-in CA or select your own certificate and private key.
3. Trust that CA in your client. On Windows and macOS, the shield button installs it for the current user; clients with separate trust stores need manual setup.

See the [User Guide](docs/user-guide.md#set-up-capture) for detailed capture, certificate, and system-proxy setup.

## Build from Source

Install the Go version in [go.mod](go.mod) or newer and [Task](https://taskfile.dev). Task sets `CGO_ENABLED=0` and adds the `mygo_nowebview` tag. Building the app requires no C compiler or Node.js. Python hooks require an external Python 3 interpreter.

```shell
git clone https://github.com/josexy/flowlens.git
cd flowlens
task dev
```

See [Contributing](CONTRIBUTING.md) for development commands and [Building and Packaging](docs/technical/building.md) for platform requirements, direct MyGo commands, and release packaging.

## Documentation

| Document | Contents |
| --- | --- |
| [User Guide](docs/user-guide.md) | Capture setup, certificates, inspection, history and HAR, request clients, API Collections, Proto Library, rewrite rules, breakpoints, network conditions, shortcuts, settings, and storage |
| [Python Plugin Guide](docs/technical/python-plugins.md) · [简体中文](docs/technical/python-plugins.zh-CN.md) | Python setup, hook API, limits, troubleshooting, and [tested examples](docs/examples/python-plugins) |
| [HTTP Rewrite Rules](docs/technical/http-rewrite-rules.md) | Matching semantics, body processing, limits, and lifecycle |
| [Live HTTP Breakpoints](docs/technical/http-breakpoints.md) | Interactive pauses, editing, queue and body limits, timing, and cleanup |
| [Network Conditions](docs/technical/network-conditions.md) | Rate accounting, HTTP/2 flow control, and fairness tests |
| [Traffic Metrics and HAR](docs/technical/traffic-metrics-and-har.md) | Timing and size definitions, HAR mapping, HBIN history, recording admission, and capture memory |
| [Building and Packaging](docs/technical/building.md) | Cgo policy, platform packages, signed updates, releases, and [macOS native verification](docs/technical/macos-native-verification.md) |
| [Memory Diagnostics](docs/technical/memory-diagnostics.md) | Idle memory behavior, intentionally retained state, and profiling a running instance |
| [Contributing](CONTRIBUTING.md) · [Engineering Guidelines](AGENTS.md) | Development workflow, testing, and repository contracts |
| [Changelog](CHANGELOG.md) · [Security Policy](SECURITY.md) | Release notes and vulnerability reporting |

## Data and Security

FlowLens stores its data in the operating system's user configuration directory; see [Local Storage](docs/user-guide.md#local-storage).

- Use FlowLens only on traffic and systems you own or are authorized to inspect.
- Listening on `ALL` (`0.0.0.0`) exposes the proxy to every device that can reach the host.
- Protect the MITM CA private key and remove the CA from trust stores when you no longer need it.
- Captures, history, saved requests, exports, and logs can contain credentials. Optional redaction in **Settings > Storage > Export** applies only to HAR files and leaves binary Protobuf payloads intact.
- Python plugins run as trusted local code with your user permissions and without a sandbox.

See [Security](docs/user-guide.md#security) in the User Guide for more details, and report vulnerabilities through [SECURITY.md](SECURITY.md) rather than a public issue.

## Contributing and Support

Read [CONTRIBUTING.md](CONTRIBUTING.md) before proposing code or documentation changes. Open a [GitHub Issue](https://github.com/josexy/flowlens/issues) for reproducible bugs and focused feature requests, and strip credentials, captured traffic, private paths, certificates, and unredacted logs before posting.

## License

FlowLens is licensed under the terms in [LICENSE](LICENSE).
