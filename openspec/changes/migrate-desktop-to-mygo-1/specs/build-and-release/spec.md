# Spec Delta

## MODIFIED Requirements

### Requirement: Native Linux package dependencies
The native Linux interface SHALL require GTK 4.14 or later. Linux packages SHALL declare this minimum. Packages and the archive installer SHALL NOT require WebKitGTK. The archive installer SHALL stop before installing when it detects a missing or older GTK runtime. Desktop entries SHALL identify FlowLens as a development and networking application with a short description and package metadata SHALL identify its maintainer.

#### Scenario: Inspecting native Linux packages
- **WHEN** a Debian package, RPM package, PKGBUILD, or archive installer is generated
- **THEN** package dependencies require GTK 4.14 or later and omit WebKitGTK, and the archive installer omits the WebKitGTK prerequisite check
- **AND** the package and desktop metadata describe FlowLens rather than relying on generic defaults

#### Scenario: Unsupported runtime detected
- **WHEN** the Linux archive installer detects only GTK 3, no GTK 4, or GTK 4 earlier than 4.14
- **THEN** it reports the required minimum and exits without installing or replacing the application

#### Scenario: Native-only Linux environment
- **WHEN** a user runs the application in a supported graphical session with GTK 4.14 or later and no WebKitGTK
- **THEN** the application starts and its native windows can be used without installing web-view dependencies

## ADDED Requirements

### Requirement: Linux upgrade information at the runtime transition
The first release requiring GTK 4.14 SHALL state the minimum and how to check it before installation in release information available to existing users, including release notes delivered to older in-app updaters. The guidance SHALL explain how to keep or restore the previous compatible version on an unsupported system.

#### Scenario: Upgrading a writable Linux installation
- **WHEN** a user reads the transition release notes in a previous client that installs signed archives directly
- **THEN** the notes explain that the in-app path can bypass the installer check, ask the user to verify GTK support first and advise deferring installation if the requirement is unmet
- **AND** the notes identify a manual recovery path without promising automatic post-launch rollback
