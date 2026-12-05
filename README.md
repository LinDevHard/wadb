# wadb

[![CI](https://github.com/LinDevHard/wadb/actions/workflows/ci.yml/badge.svg)](https://github.com/LinDevHard/wadb/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/LinDevHard/wadb)](https://github.com/LinDevHard/wadb/releases)
[![Go version](https://img.shields.io/github/go-mod/go-version/LinDevHard/wadb)](go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/lindevhard/wadb.svg)](https://pkg.go.dev/github.com/lindevhard/wadb)
[![Go Report Card](https://goreportcard.com/badge/github.com/lindevhard/wadb)](https://goreportcard.com/report/github.com/lindevhard/wadb)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Connect an Android 11+ device over ADB Wi-Fi by scanning a QR code from your terminal or entering the pairing code shown by Android.

Same protocol as Android Studio's *Pair device using Wi-Fi*, but without launching the IDE — just run `wadb`, scan, done. After that first pairing, `wadb connect` brings the device back without a QR code.

![demo](docs/demo.gif)

## Install

Requires Go (see [go.mod](go.mod) for the minimum version) and `adb` from Android platform-tools.

```sh
go install github.com/lindevhard/wadb@latest
```

Homebrew:

```sh
brew tap LinDevHard/tap
brew install wadb
```

Or build from a clone:

```sh
git clone https://github.com/LinDevHard/wadb && cd wadb
go build -o wadb .
```

## Usage

```sh
wadb
```

A QR code prints in the terminal. On your phone open
**Settings → Developer options → Wireless debugging → Pair device with QR code** and scan it. `wadb` will pair and connect automatically, then exit.

Both the phone and the host must be on the same Wi-Fi network (no AP isolation between clients), and Wireless debugging must be enabled in Developer options.

### Pairing with a code

As an alternative to the QR code, open **Wireless debugging → Pair device with pairing code** on the phone. Android displays an IP address, port, and six-digit code. Pass the address to `wadb`:

```sh
wadb pair 192.168.1.20:37123
Enter pairing code:
```

The code is read without echoing it to the terminal. After pairing, `wadb` discovers the device's separate connection port and connects automatically. Use `--pair-only` to stop after pairing. IPv6 addresses must use brackets, for example `wadb pair '[fe80::1234]:37123'`.

### Reconnecting

Pairing survives reboots and Wi-Fi reconnects, but the port Android listens on does not — which is why a previously paired device disappears from `adb devices` after a reboot. Once a device has been paired, bring it back without scanning anything:

```sh
wadb connect
```

This skips the QR flow entirely: it browses `_adb-tls-connect._tcp` and connects to the first discovered device this host is already paired with. Devices paired with someone else are discovered too, but they reject the connection, so `wadb connect` simply moves on to the next one. Raise `--connect-timeout` if your device is slow to announce.

### Listing devices

```sh
wadb devices
wadb devices --json
```

This combines `adb devices -l`, wadb's direct mDNS scan, and the mDNS cache maintained by adb. Connected USB and Wi-Fi devices keep their adb state and model; an endpoint that is announcing but not connected is shown as `discovered`. Duplicate USB and Wi-Fi entries are merged when the mDNS instance exposes the same device serial.

Connect one discovered device by serial, address, host, or full mDNS instance, or try every discovered device paired with this host:

```sh
wadb connect --device RF8M1234ABC
wadb connect --all
```

Disconnect one Wi-Fi endpoint or every Wi-Fi device:

```sh
wadb disconnect --device 192.168.1.20:40002
wadb disconnect --all
```

Flags can appear before or after a command. The v1.2 `--json` array output remains available for compatible `devices`, `connect`, and `disconnect` scripts. Use `--output json` for the versioned agent contract supported by `pair`, `doctor`, `devices`, `connect`, `disconnect`, `capabilities`, `schema`, and `--version`. QR pairing remains interactive and rejects structured output; use pairing by code for a non-interactive integration.

### AI agents and automation

Agents with access to the user's local shell can use wadb without parsing terminal prose:

```sh
wadb doctor --non-interactive --output json
wadb devices --non-interactive --output json
wadb connect --device RF8M1234ABC --non-interactive --output json
```

Every `--output json` invocation writes one versioned response to stdout and keeps progress on stderr. In structured mode, `connect` refuses to choose silently when multiple devices are available; pass `--device` or explicitly request `--all`.

For pairing by code, start `wadb pair <host:port> --non-interactive --output json` and provide the six-digit code through redirected stdin, never as a command argument. `--non-interactive` guarantees that wadb will not prompt on a terminal. First-time QR pairing still needs the user to scan the terminal QR code.

Agents can inspect the available operations, side effects, interaction requirements, stable error codes, and contract location without starting adb or scanning the network:

```sh
wadb capabilities --non-interactive --output json
```

The published JSON Schema is [`schemas/wadb-output-v1.schema.json`](schemas/wadb-output-v1.schema.json) and is also embedded in every binary:

```sh
wadb schema
```

Error objects include `retryable` and `requires_user_action` so an integration can distinguish retries from cases that need the user.

See the [agent integration contract](docs/agent-integration.md). A companion Agent Skill is available at [`skills/wadb/SKILL.md`](skills/wadb/SKILL.md).

#### Claude Code

Claude Code can load the included skill directly. Install `wadb` and Android platform-tools first, then choose one of these options from a cloned repository or an extracted release archive.

Load the release as a plugin for one session:

```sh
claude --plugin-dir /path/to/wadb
```

The skill is available as `/wadb:wadb` and can also be selected automatically when the request matches its description.

Alternatively, install only the skill for every local project:

```sh
mkdir -p ~/.claude/skills
cp -R /path/to/wadb/skills/wadb ~/.claude/skills/
```

The personal skill is available as `/wadb`. Restart Claude Code if the top-level `~/.claude/skills` directory did not exist when the session started. Claude needs permission to run `wadb` through its shell tool; pairing and device access still happen locally on the user's machine.

Useful diagnostics:

```sh
wadb doctor
wadb doctor --restart-adb
wadb devices
wadb devices --scan-timeout 5s
wadb --verbose
wadb --iface en0
wadb --pair-timeout 3m --connect-timeout 45s
wadb --adb /path/to/adb
wadb --pair-only
wadb --qr-ascii
wadb --qr-invert
wadb --qr-sixel
WADB_ADB=/path/to/adb WADB_PAIR_ONLY=true wadb
```

`doctor` checks the local `adb`, lists the network interfaces worth browsing, starts the server, inspects its mDNS settings with `adb server-status`, and prints services reported by `adb mdns services`. If the installed adb does not support `server-status`, doctor reports a warning and continues. JSON output includes `mdns_enabled` and `mdns_backend` when available. `--verbose` prints discovered mDNS entries during pairing.

If the adb daemon is stuck, run `wadb doctor --restart-adb` to execute `adb kill-server` followed by `adb start-server` before checking mDNS. This interrupts current adb connections. Structured output includes `adb_restarted: true` after a successful restart.

Use `--iface` when discovery times out on a host with more than one network path — a VPN tunnel, a container bridge, or a second NIC can swallow the multicast traffic before it reaches your Wi-Fi interface. `wadb doctor` lists the candidate names, and an unusable one fails immediately instead of timing out.

Use `--adb` to force a specific Android platform-tools install. Use `--pair-only` when pairing works but your device delays or hides the `_adb-tls-connect._tcp` announce; after it exits, connect manually with the host and port shown in Android's Wireless debugging screen.

If the phone will not scan the code, the rendering is usually to blame:

| Flag | When |
| --- | --- |
| `--qr-invert` | Light terminal background. The default lights up the code's light modules, which a light theme turns inside out. |
| `--qr-ascii` | Font or emulator renders half blocks poorly, leaving the code smeared or gapped. |
| `--qr-sixel` | Terminal speaks sixel (iTerm2, WezTerm, foot, mlterm). Draws the code as an image with its own black-on-white palette, so it scans under any theme. |

The same options can be set with environment variables: `WADB_ADB`, `WADB_IFACE`, `WADB_PAIR_ONLY`, `WADB_QR_ASCII`, `WADB_QR_INVERT`, `WADB_QR_SIXEL`, `WADB_VERBOSE`, `WADB_NON_INTERACTIVE`, `WADB_PAIR_TIMEOUT`, `WADB_CONNECT_TIMEOUT`, `WADB_SCAN_TIMEOUT`, `WADB_DEVICE`, `WADB_ALL`, `WADB_JSON`, and `WADB_OUTPUT`. CLI flags override environment values. Boolean variables accept values like `true`, `false`, `1`, or `0`; timeout variables use durations like `30s` or `3m`.

## How it works

1. `wadb` locates the local `adb` binary.
2. It generates a single-use service name (`studio-<random>`) and password, then renders them as a QR code with payload `WIFI:T:ADB;S:...;P:...;;` — the same format Android Studio uses.
3. When the phone scans the QR, it advertises `_adb-tls-pairing._tcp` via mDNS. `wadb` matches the announce by instance name and runs `adb pair`.
4. After pairing succeeds, the phone advertises `_adb-tls-connect._tcp`. `wadb` tries connect endpoints from the same IP as the pairing announce first, then falls back to other discovered endpoints. If its own browse turns up nothing, it asks `adb mdns services` — adb runs a separate mDNS implementation and often has the announce cached already.
5. After a successful `adb connect`, `wadb` prints the result and, when available, the device name from Android system properties.

The actual TLS pairing handshake is handled by `adb pair`; `wadb` only orchestrates discovery and credential generation.

With `wadb pair <host:port>`, steps 2–3 are replaced by the address and pairing code displayed by Android; connection discovery then proceeds identically.

## Background

For a technical walkthrough of the QR payload, pairing and connection services,
and the discovery problems wadb handles, see
[How ADB Wi-Fi pairing works: QR codes, mDNS, and two different ports](docs/how-adb-wifi-pairing-works.md).

For more on newer reconnect improvements, see the Android Makers/droidCon 2026
talk [How ADB Wifi 2.0 works](https://www.youtube.com/watch?v=_CR44gRhad4).

## `adb` discovery

`wadb` searches for `adb` in this order and uses the first match:

1. `$ANDROID_HOME/platform-tools/adb`
2. `$ANDROID_SDK_ROOT/platform-tools/adb`
3. `~/Library/Android/sdk/platform-tools/adb` (macOS Android Studio default)
4. `~/Android/Sdk/platform-tools/adb` (Linux default)
5. `adb` on `$PATH` (e.g. Homebrew `android-platform-tools`)
6. `/opt/homebrew/share/android-commandlinetools/platform-tools/adb`

If none match, set `ANDROID_HOME` or install platform-tools.

## Troubleshooting

| Symptom | Likely cause |
| --- | --- |
| *"did not see device announce within 2m"* | Phone could not reach the host over mDNS. Check same Wi-Fi subnet, no AP isolation, firewall not blocking UDP 5353. With a VPN or Docker running, try `--iface`. |
| `adb pair` fails immediately | Stale daemon. Run `adb kill-server` and retry. |
| Connect timeout after a successful pair | Some Android builds delay the connect announce. Run `wadb connect` (no need to pair again), or run `adb connect <ip>:<port>` manually once Wireless debugging shows the device's port. |
| `wadb connect` finds nothing | The device is not advertising. Open Wireless debugging on the phone to wake the announce, and confirm the device was paired with this host. |

## Platform support

| Platform | Status |
| --- | --- |
| macOS | Supported and tested. |
| Linux | Supported, expected to work as-is. |
| Windows | Experimental. `adb` discovery is partially implemented and unverified; use `--adb` or `WADB_ADB` to point at a known platform-tools install. |

## Shell completions and man page

The release archives carry a man page and completions for bash, zsh, and fish. Homebrew installs all of them; from a downloaded archive, copy them where your shell looks:

```sh
sudo install -m 0644 man/wadb.1 /usr/local/share/man/man1/wadb.1
sudo install -m 0644 completions/wadb.bash /usr/local/etc/bash_completion.d/wadb
sudo install -m 0644 completions/wadb.zsh /usr/local/share/zsh/site-functions/_wadb
sudo install -m 0644 completions/wadb.fish /usr/local/share/fish/vendor_completions.d/wadb.fish
```

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) and the [Code of Conduct](CODE_OF_CONDUCT.md).

## License

[MIT](LICENSE)
