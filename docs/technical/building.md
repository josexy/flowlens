# Building and Packaging

Use the Go version in [go.mod](../../go.mod) or newer and [Task](https://taskfile.dev). Run `task dev` for live reload or `task run` for a single launch. Ordinary builds and tests need no C compiler or Node.js. Python hooks use an external Python 3 interpreter.

## Local Go Workspace

Ordinary builds use the `mitmproxy-go` revision pinned in [go.mod](../../go.mod) for [HTTP/2 upload isolation](network-conditions.md#http2-flow-control). A local workspace is optional.

To develop both repositories together, run `go work init . ../mitmproxy-go` from the FlowLens root, or `go work use . ../mitmproxy-go` in an existing workspace. Keep workspace files local. Set `GOWORK=off` to verify the pinned dependencies before submitting a change.

## Native UI Dependency

`go.mod` pins MyGo, its CLI (`go tool mygo`), and Nuxt UI Go. Ordinary builds and tests use `CGO_ENABLED=0` and `mygo_nowebview` to exclude the web engine loader. Linux [package dependencies](#packaging-metadata-and-formats) are configured separately.

### Direct Go and MyGo Commands

The [Taskfile](../../Taskfile.yml) merges the tag into `go env GOFLAGS`. For direct commands, add it to your existing tag list, as in `GOFLAGS="-mod=readonly -tags=custom,mygo_nowebview"`. The examples assume no existing flags.

```sh
export CGO_ENABLED=0 GOFLAGS=-tags=mygo_nowebview MYGO_LDFLAGS=-macos=13.0
go tool mygo dev
```

```powershell
$env:CGO_ENABLED = "0"
$env:GOFLAGS = "-tags=mygo_nowebview"
$env:MYGO_LDFLAGS = "-macos=13.0"
go tool mygo dev
```

Use the same environment for `go test ./...`. Task and release packaging set `MYGO_LDFLAGS` for MyGo. For a direct Darwin `go build`, pass `-ldflags=-macos=13.0` instead. The linker ignores `-macos` on other platforms.

## Cgo and Platform Tools

- **Race detector** — `task test:race` keeps the native build tag and sets `CGO_ENABLED=1`. Install a supported C compiler. Pass package paths after `--` to narrow the run.
- **macOS executables** — Cross-compilation requires no macOS SDK. Process attribution, icons, system proxy support, and physical-footprint sampling call system frameworks through `purego`.
- **macOS packages** — Sign bundles and create DMGs on macOS using `codesign` and `hdiutil`. Install the Xcode Command Line Tools if needed. Set both `macos.minimumSystemVersion` in [mygo.json](../../mygo.json) and the Mach-O deployment target to `13.0`.

## CI Verification

[CI](../../.github/workflows/ci.yml) and [release verification](../../.github/workflows/release.yml) check Go formatting, UI lifecycles (`go tool mygo vet .`), message catalogs (`go tool mygo i18n check`), and `go test ./...` on `ubuntu-latest` and `macos-latest`.

- On `macos-latest`, the test step sets `FLOWLENS_APPKIT_TEST=1` so the AppKit main-loop fixture runs as part of the standard suite.
- CI also verifies `go mod tidy` consistency (`go.mod` and `go.sum`).
- Local `task verify` additionally runs `golangci-lint`.

Native macOS acceptance remains pending until both architectures pass the [runtime, proxy, and package checks](macos-native-verification.md), including on macOS 13.0.

## Common Builds

```shell
task run                      # build under .mygo/run/ and launch once
task package                  # build packages for the current system under build/
task package -- -platform windows/amd64,linux/amd64,linux/arm64 -skip-installer
```

`task run` skips the Windows installer and macOS DMG, though MyGo still generates Linux distribution packages under `.mygo/run/` on Linux.

`task package` writes artifacts to `build/<target>/`:

| Target | Outputs |
| --- | --- |
| `windows/amd64`, `windows/arm64` | Executable and NSIS installer (`flowlens-setup-<version>-<arch>.exe`). MyGo downloads NSIS automatically on Windows; on Linux, install `nsis` or pass `-skip-installer`. |
| `darwin/arm64`, `darwin/universal` | Application bundle (`.app`) and disk image (`.dmg`). Must be built on macOS. |
| `linux/amd64`, `linux/arm64` | Executable, Debian (`.deb`) and RPM (`.rpm`) packages, `flowlens-<version>-linux-<arch>.tar.gz`, a separate `install.sh`, and a `PKGBUILD` with its icon source files. |

### Packaging Metadata and Formats

- **Linux formats** — Leaving `linux.formats` unset keeps MyGo's defaults (`deb`, `rpm`, and `pkgbuild`). RPM uses `x86_64` and `aarch64`. The release includes `.deb`, `.rpm`, `.tar.gz`, and `install.sh`. Run `sh install.sh` beside the matching archive. The local `PKGBUILD` and icon sources support `makepkg -si` on Arch Linux.
- **Linux dependencies** — In `mygo.json`, `linux.webview` is `false`, so packages and the archive installer omit WebKitGTK. The same file sets the maintainer, description, and `Development`/`Network` categories. See [GTK requirements by distribution](#linux-runtime-transition).
- **Package identity and licenses:** Publisher, copyright, and license identifier (`MIT`) come from `mygo.json`. The root `LICENSE` is bundled via `resources` (beside the executable on Windows/Linux, or in `Contents/Resources` on macOS). The font license at `fonts/OFL.txt` is retained, while embedded fonts and PNG images are excluded from duplicate resource copies.
- **Signed update artifacts** — With `MYGO_UPDATER_PRIVATE_KEY` set, each target produces a signed archive (`flowlens-<version>-<target>.tar.gz`) and manifest (`update-<target>.json`). Targets use hyphens, as in `darwin-universal`. Linux reuses its standard tar archive. Without the key, Windows and macOS omit update archives and manifests.

## Application and Tray Icons

All platforms share the same shield-and-nodes artwork generated from `assets/icons/app-icon.svg` and, for the macOS menu bar, `assets/icons/tray-template.svg`:

| Usage | Generated File |
| --- | --- |
| Windows and Linux app/tray icon, macOS Dock icon under `go tool mygo dev` | `resources/icon.png` |
| macOS application bundle (`macos.icon` in `mygo.json`) | `assets/macos/app-icon.icns` |
| macOS menu bar | `resources/trayicon-template.png` |

After editing either SVG source, run `task icons:generate` (or `go run ./assets/icons/generate.go`) to regenerate all three outputs with supersampled anti-aliasing. The generated `.icns` includes multiple resolutions and works with the macOS 13.0 deployment target without Icon Composer or a newer Xcode.

The macOS menu-bar icon is a 72-pixel template image displayed at 18 points with `IconIsTemplate`, allowing AppKit to tint it for the menu bar's appearance and selection state. Verify the packaged `.icns` on macOS via `task run` or `task package`: inspect Finder and Dock at small sizes, and verify the tray icon in light, dark, and selected states on both 1x and Retina displays.

## Linux runtime transition

FlowLens 2.0.4 uses GTK 3. Before upgrading, verify **GTK 4.14 or later**. Keep the current version if GTK 4 is missing, too old, or unverified.

| Distribution | Check the installed version | Package requirement |
| --- | --- | --- |
| Debian / Ubuntu | `dpkg-query -W libgtk-4-1` | `libgtk-4-1 (>= 4.14)` |
| RPM-based | `rpm -q gtk4` or `rpm -q libgtk-4-1` | `libgtk-4.so.1` and either `gtk4 >= 4.14` or `libgtk-4-1 >= 4.14` |
| Arch Linux | `pacman -Q gtk4` | `gtk4>=1:4.14` including the epoch |

Package managers enforce these dependencies. The archive installer checks the library cache before replacement. If the `ldconfig` cache is unavailable, check manually. With GTK development files installed, `pkg-config --modversion gtk4` also reports the version.

Use `task package` for distributable builds. After the pinned CLI builds the packages, [the packaging command](../../internal/cmd/package/main.go) removes MyGo’s exception for headless servers without GTK and updates the script checksum. Both Linux and macOS generate `install.sh`. The release workflow finalizes the draft script and its checksum once all platform uploads finish. The signed archives and manifests stay untouched. Review the generated check when changing the CLI pin.

Install a CJK font such as WenQuanYi Zen Hei or Noto Sans CJK to display Chinese labels on minimal Linux desktops. The two bundled fonts cover Latin text and code.

Build Linux packages on a Linux filesystem, as the release workflow does. A Windows cross-build can omit executable bits from the Debian payload and the archive. In WSL, use a checkout under the Linux home directory.

Older writable installations can install signed archives directly, bypassing `install.sh`. Keep the last compatible installer and a backup of the data directory. If the replacement cannot start, quit FlowLens, check the previous package against that release's `SHA256SUMS` and reinstall it using its original installation method. Use the matching older `install.sh` with its local archive for a per-user install. Keep the data directory. Clients built on MyGo 0.11.1 cannot restore the previous version after a failed first launch.

## Updates

`mygo.json` configures the update source (`updates.github`) and verification public key (`updates.publicKey`). FlowLens installs only updates signed with the matching private key.

Keep the application `identifier` stable and publish the manifests generated by the pinned CLI unchanged. MyGo 1.0.0-beta.14 requires `signature2`, which binds each archive or delta to the application, platform and version. The CLI also writes `signature` for older clients.

- **Signing key:** Store the contents of `mygo-update.key` in the GitHub Actions secret `MYGO_UPDATER_PRIVATE_KEY` (already wired into the release workflow), or set the same environment variable for local signed builds. Keep the private key out of Git, back it up securely, and reuse it across releases.
- **Manual fallback:** Development builds and installations without write access (including package-managed installs) direct users to the release page instead of running in-app installation.
- **Progress reporting:** FlowLens drives MyGo's `Updater.Check` and `Update.Install` from its native update window. Installation is a single operation: download bytes are reported as progress, while signature verification and file replacement have no separate progress callbacks, so the window transitions from byte progress to an indeterminate finishing state. A delta fallback resets byte progress and re-enables download cancellation.
- **Restart lifecycle:** **Restart automatically when finished** defaults to on for the current session and is captured when installation starts. On success, FlowLens requests a single restart through its standard unsaved-work guards and normal shutdown sequence, even if the update window was closed. Cancellation, failure, or application shutdown suppresses automatic restart. If installation finishes concurrently with cancellation, the installed update remains ready for a later restart; declining a quit guard keeps it ready without re-prompting, and a failed restart can be retried without re-downloading.
- **File replacement:** On Windows and Linux, MyGo replaces program files during installation; on macOS, it stages an application bundle and swaps it after the running process exits. **Restart later** defers launching the new version, not installing it. Closing or hiding the update window never cancels an active installation. Explicit cancellation applies during checks and incomplete downloads, and quitting FlowLens requests cancellation and waits for the framework call to finish. For updates installed by the new MyGo runtime, a retained previous version can be restored on the next launch if the first attempt exits before showing a window. The first window or a normal quit confirms startup. Even the startup failure window can confirm it, so keep a manual recovery path.

## Releasing

`mygo.json` is the single source of truth for the application version. `go tool mygo dev` and `go tool mygo build` embed it, and FlowLens reads it via `mygo.App.Version()` for environment info, update checks, and HAR exports. Plain `go run` or `go build` without MyGo metadata reports `0.0.0-dev`. (`go tool mygo version` prints the MyGo CLI version and does not change the application version.)

To cut a release:

1. For the first GTK 4 release, rename `## Unreleased` in `CHANGELOG.md` to `## <version>` and keep the Linux warning first. For subsequent releases add a matching version section. Inspect the generated manifest’s `notes` and the draft release body separately. Existing clients read the former for self-update and the latter for manual installation.
2. Update `version` in `mygo.json` to the matching version (for example, `1.2.3`) and commit.
3. Push the matching tag (for example, `v1.2.3`).

### Release Workflow Behavior

- `.github/workflows/release.yml` verifies that the tag (or manually supplied `workflow_dispatch` version) matches `mygo.json` and creates a draft GitHub Release before running verification and build jobs.
- `go tool mygo build -upload` checks the update configuration and verifies that `MYGO_UPDATER_PRIVATE_KEY` matches `updates.publicKey` before building or uploading. It extracts update notes from `CHANGELOG.md`.
- The workflow builds Windows `amd64`/`arm64` on `windows-latest`, Linux `amd64`/`arm64` on `ubuntu-latest`, and macOS `arm64`/`universal` on `macos-latest`, all with `CGO_ENABLED=0`. `darwin/universal` bundles `arm64` and `amd64` into one app; specifying `darwin/arm64,darwin/amd64` would instead build two separate apps.
- Build jobs run sequentially (`max-parallel: 1`) because MyGo merges and replaces the shared `SHA256SUMS` file on each upload.
- The final `check-assets` job verifies both Windows installers, both macOS DMGs, all six platform update archives, both Debian and RPM architectures, `install.sh`, their `SHA256SUMS` entries, and all six `update-<target>.json` manifests (which MyGo intentionally excludes from `SHA256SUMS`).
- Windows executables and installers are unsigned; macOS bundles use MyGo's default ad-hoc signing and are not notarized. No platform-signing certificates or secrets are required beyond `MYGO_UPDATER_PRIVATE_KEY`.

## Project Website

The optional Astro site in `_website/` has its own Node.js 24 workflow. Go tooling skips this directory, and application verification and packaging do not need Node.js. See the [website guide](../../_website/README.md) for development and deployment.

Keep `_website/src/lib/release.ts` and its tests aligned with the release workflow's `check-assets` job whenever asset names change.
