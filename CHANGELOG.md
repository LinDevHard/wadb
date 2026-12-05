# Changelog

All notable changes to this project are documented here.

## [Unreleased]

## [1.4.0] - 2026-12-05

### Added

- `wadb doctor --restart-adb` kills and restarts the adb server before diagnostics, reporting a successful restart in text and structured output.
- `wadb doctor` reports the server's mDNS enabled state and backend, with guidance when discovery is disabled or a newer adb uses an older backend.

## [1.3.0] - 2026-09-22

### Added

- Added `--output json` and a versioned JSON envelope for pairing by code, diagnostics, device listing, connect, disconnect, version output, and structured errors.
- Added stable machine-readable error codes and actionable suggestions for agent integrations.
- Added an Agent Skill and an integration guide covering safe device selection, pairing-code input, and state-changing operations.
- Added a Claude Code plugin manifest and documented plugin and personal-skill installation; release archives can be loaded with `claude --plugin-dir`.
- Added `wadb capabilities` for machine-readable discovery of commands, side effects, interaction requirements, and stable errors.
- Added `--non-interactive`/`WADB_NON_INTERACTIVE` to prevent terminal prompts while still allowing pairing codes through redirected stdin.
- Added a published and binary-embedded JSON Schema for the complete v1 response envelope, available through `wadb schema`, plus retry/user-action metadata on structured errors.

### Changed

- Structured JSON mode writes exactly one response object to stdout and keeps progress on stderr; the v1.2 `--json` array shapes remain backward compatible.
- `connect --output json` refuses to choose silently when multiple devices are discovered; agents must pass `--device` or explicitly request `--all`.
- Interactive QR pairing rejects structured output and directs integrations to pairing by code.
- CI now validates agent-facing JSON assets and the GoReleaser configuration before tagged releases.

## [1.2.0] - 2026-09-14

### Added

- Added `wadb pair <host:port>` to pair with the six-digit code shown by Android as an alternative to scanning a QR code. The code is entered without echo and wadb connects automatically after pairing.
- Added the v1.2 Device Manager: `wadb devices`, device selection for `connect`, `connect --all`, `disconnect`, direct plus adb-cached mDNS discovery, stable device IDs when available, transport/status metadata, and JSON output.
- Flags can now appear after subcommands, so both `wadb --verbose devices` and `wadb devices --verbose` work.

### Security

- Pairing codes are now sent to the interactive stdin of `adb pair` instead of appearing in its process arguments.

## [1.1.1] - 2026-08-15

### Changed

- Release archives are now named `wadb-<os>-<arch>-<version>` instead of `wadb-<version>-<os>-<arch>`. Scripts that download a specific asset need the new pattern.
- The Homebrew formula no longer declares `version`: with the version last in the archive name, Homebrew derives it from the URL on every version of Homebrew, and `brew audit` rejects the redundant declaration.

## [1.1.0] - 2026-08-15

### Added

- Added `wadb connect` to reconnect a device that is already paired with this host, without generating a QR code.
- Added `--iface` (env: `WADB_IFACE`) to browse mDNS on a single network interface when a VPN, container bridge, or second NIC swallows the multicast traffic.
- `wadb doctor` now lists the network interfaces worth passing to `--iface`, and validates one when given.
- Added `--qr-invert` (env: `WADB_QR_INVERT`) for terminals with a light background.
- Added `--qr-sixel` (env: `WADB_QR_SIXEL`) to draw the QR code as an image on terminals that support sixel.

### Fixed

- `--qr-ascii` drew one character per module, rendering the QR code twice as tall as it was wide; each module is now doubled so the code stays square.
- The Homebrew formula's test block compared `wadb --version` against a `v`-prefixed string the binary never prints.

### Changed

- Fall back to the endpoints reported by `adb mdns services` when the built-in mDNS browse finds no `_adb-tls-connect._tcp` announce.
- Updated the transitive `github.com/miekg/dns` dependency from 1.1.27 to 1.1.72, and `golang.org/x/net` to 0.56.0.
- Release archives now carry the man page and the shell completions; the Homebrew formula installs them.
- CI gained gofmt, golangci-lint, and govulncheck jobs, and Dependabot keeps Go modules and actions current.

## [1.0.0] - 2026-06-02

### Added

- Added `--adb` to force a specific `adb` binary.
- Added `--pair-only` to stop after successful pairing without running `adb connect`.
- Added `--qr-ascii` for terminals that render the default compact QR poorly.
- Added environment variable equivalents for UX flags and timeouts.
- Prefer `_adb-tls-connect._tcp` endpoints from the same host as the pairing announce.
- Print the connected device name when Android system properties are available.
- Added SHA-256 checksum generation for release archives.
- Added a Homebrew formula for future tap publishing.
- Added GoReleaser configuration for release archives, checksums, and GitHub Releases.
- Added release workflow automation to update the Homebrew tap over SSH.

### Changed

- Marked Windows support as experimental until `adb` discovery is verified.
- Switched the release workflow from hand-rolled archive jobs to GoReleaser.

## [0.2.0] - 2026-05-25

### Added

- Added `--pair-timeout` and `--connect-timeout` flags.
- Added `--verbose` mDNS discovery logging.
- Added `wadb doctor` for local `adb` and mDNS diagnostics.
- Added a platform-tools version warning for older `adb` installations.
- Documented diagnostics options and linked the Android Makers/droidCon 2026 ADB Wi-Fi 2 talk.

### Changed

- Try multiple discovered `_adb-tls-connect._tcp` endpoints after pairing instead of only the first one.
- Improved pairing and connect timeout errors with actionable network and mDNS hints.
- Improved `wadb doctor` output when `adb mdns services` reports no discovered services.
- Added the demo GIF to the README.

## [0.1.1] - 2026-05-25

### Added

- Added `--version` and `--help` flags.
- Added cross-platform release builds in CI.
- Added SECURITY, CONTRIBUTING, and Code of Conduct documents.

### Changed

- Polished README metadata and project badges.

## [0.1.0] - 2026-05-25

### Added

- Initial release of `wadb`.
- Terminal QR code generation for Android 11+ ADB Wi-Fi pairing.
- mDNS discovery for `_adb-tls-pairing._tcp` and `_adb-tls-connect._tcp`.
- `adb pair` and `adb connect` orchestration.

[Unreleased]: https://github.com/LinDevHard/wadb/compare/v1.4.0...HEAD
[1.4.0]: https://github.com/LinDevHard/wadb/compare/v1.3.0...v1.4.0
[1.3.0]: https://github.com/LinDevHard/wadb/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/LinDevHard/wadb/compare/v1.1.1...v1.2.0
[1.1.1]: https://github.com/LinDevHard/wadb/compare/v1.1.0...v1.1.1
[1.1.0]: https://github.com/LinDevHard/wadb/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/LinDevHard/wadb/compare/v0.2.0...v1.0.0
[0.2.0]: https://github.com/LinDevHard/wadb/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/LinDevHard/wadb/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/LinDevHard/wadb/releases/tag/v0.1.0
