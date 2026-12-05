package adb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Wifi2PlatformToolsMajor is the first platform-tools major version with the
// ADB Wi-Fi mDNS/reconnect improvements described as ADB Wi-Fi 2.
const Wifi2PlatformToolsMajor = 37

const mdnsServicesHeader = "List of discovered mdns services"

var platformToolsVersionRE = regexp.MustCompile(`(?m)^Version\s+([0-9]+)(?:\.[0-9]+)*`)

type VersionInfo struct {
	Raw                string
	PlatformToolsMajor int
}

type DeviceInfo struct {
	Manufacturer string
	Model        string
	Serial       string
}

// DeviceEntry is one row reported by `adb devices -l`.
type DeviceEntry struct {
	Serial      string
	State       string
	Product     string
	Model       string
	Device      string
	TransportID string
}

func (d DeviceInfo) DisplayName() string {
	parts := compactStrings(d.Manufacturer, d.Model)
	name := strings.Join(parts, " ")
	if name == "" {
		name = d.Serial
	}
	if name == "" {
		return ""
	}
	if d.Serial != "" && d.Serial != name {
		return fmt.Sprintf("%s (%s)", name, d.Serial)
	}
	return name
}

// Find locates the adb binary. It checks well-known SDK locations first,
// then $PATH, and finally Homebrew commandline-tools. Returns the first
// path that exists and is executable.
func Find() (string, error) {
	var candidates []string

	if v := os.Getenv("ANDROID_HOME"); v != "" {
		candidates = append(candidates, filepath.Join(v, "platform-tools", adbBin()))
	}
	if v := os.Getenv("ANDROID_SDK_ROOT"); v != "" {
		candidates = append(candidates, filepath.Join(v, "platform-tools", adbBin()))
	}
	if home, err := os.UserHomeDir(); err == nil {
		switch runtime.GOOS {
		case "darwin":
			candidates = append(candidates, filepath.Join(home, "Library", "Android", "sdk", "platform-tools", adbBin()))
		case "windows":
			if v := os.Getenv("LOCALAPPDATA"); v != "" {
				candidates = append(candidates, filepath.Join(v, "Android", "Sdk", "platform-tools", adbBin()))
			}
		}
		candidates = append(candidates, filepath.Join(home, "Android", "Sdk", "platform-tools", adbBin()))
	}

	for _, c := range candidates {
		if isExecutable(c) {
			return c, nil
		}
	}

	if p, err := exec.LookPath("adb"); err == nil {
		return p, nil
	}

	// Homebrew android-commandlinetools fallback.
	for _, c := range []string{
		"/opt/homebrew/share/android-commandlinetools/platform-tools/adb",
		"/usr/local/share/android-commandlinetools/platform-tools/adb",
	} {
		if isExecutable(c) {
			return c, nil
		}
	}

	return "", errors.New("adb not found: install Android platform-tools or set $ANDROID_HOME")
}

func adbBin() string {
	if runtime.GOOS == "windows" {
		return "adb.exe"
	}
	return "adb"
}

func isExecutable(p string) bool {
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

func Version(ctx context.Context, adbPath string) (VersionInfo, error) {
	cmd := exec.CommandContext(ctx, adbPath, "version")
	out, err := cmd.CombinedOutput()
	raw := strings.TrimSpace(string(out))
	if err != nil {
		return VersionInfo{Raw: raw}, fmt.Errorf("adb version: %w: %s", err, raw)
	}
	return parseVersion(raw), nil
}

func parseVersion(raw string) VersionInfo {
	info := VersionInfo{Raw: raw}
	m := platformToolsVersionRE.FindStringSubmatch(raw)
	if len(m) < 2 {
		return info
	}
	major, err := strconv.Atoi(m[1])
	if err != nil {
		return info
	}
	info.PlatformToolsMajor = major
	return info
}

func (v VersionInfo) SupportsWifi2Improvements() bool {
	return v.PlatformToolsMajor >= Wifi2PlatformToolsMajor
}

func MDNSServices(ctx context.Context, adbPath string) (string, error) {
	cmd := exec.CommandContext(ctx, adbPath, "mdns", "services")
	out, err := cmd.CombinedOutput()
	combined := strings.TrimSpace(string(out))
	if err != nil {
		return combined, fmt.Errorf("adb mdns services: %w: %s", err, combined)
	}
	return combined, nil
}

// Devices returns the devices known to the running adb server, including USB
// devices and TCP endpoints. Callers can merge these rows with mDNS announces
// to distinguish connected devices from endpoints that are merely advertising.
func Devices(ctx context.Context, adbPath string) ([]DeviceEntry, error) {
	cmd := exec.CommandContext(ctx, adbPath, "devices", "-l")
	out, err := cmd.CombinedOutput()
	combined := strings.TrimSpace(string(out))
	if err != nil {
		return nil, fmt.Errorf("adb devices -l: %w: %s", err, combined)
	}
	return ParseDevices(combined), nil
}

// ParseDevices parses the stable, whitespace-delimited output from
// `adb devices -l`. Unknown detail fields are ignored for forward
// compatibility with newer platform-tools releases.
func ParseDevices(raw string) []DeviceEntry {
	var devices []DeviceEntry
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices attached") || strings.HasPrefix(line, "* daemon") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		entry := DeviceEntry{Serial: fields[0], State: fields[1]}
		details := fields[2:]
		if entry.State == "no" && len(details) > 0 && details[0] == "permissions" {
			entry.State = "no permissions"
			details = details[1:]
		}
		for _, field := range details {
			key, value, ok := strings.Cut(field, ":")
			if !ok {
				continue
			}
			switch key {
			case "product":
				entry.Product = value
			case "model":
				entry.Model = value
			case "device":
				entry.Device = value
			case "transport_id":
				entry.TransportID = value
			}
		}
		devices = append(devices, entry)
	}
	return devices
}

// MDNSService is one entry of `adb mdns services`.
type MDNSService struct {
	Instance string
	Service  string
	Host     string
	Port     int
}

// ParseMDNSServiceEntries parses the table printed by `adb mdns services`:
// an instance name, a service name, and a host:port address, separated by
// whitespace. The column layout has shifted between platform-tools releases
// and is not a documented interface, so unparsable lines are skipped rather
// than reported — the caller treats this output as a hint, not a source of
// truth.
func ParseMDNSServiceEntries(raw string) []MDNSService {
	var services []MDNSService
	for _, line := range ParseMDNSServices(raw) {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		host, port, err := net.SplitHostPort(fields[len(fields)-1])
		if err != nil {
			continue
		}
		portNum, err := strconv.Atoi(port)
		if err != nil {
			continue
		}
		services = append(services, MDNSService{
			// Instance names may contain spaces; the two trailing columns
			// are the fixed part of the line.
			Instance: strings.Join(fields[:len(fields)-2], " "),
			Service:  strings.TrimSuffix(fields[len(fields)-2], "."),
			Host:     host,
			Port:     portNum,
		})
	}
	return services
}

func ParseMDNSServices(raw string) []string {
	var services []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == mdnsServicesHeader {
			continue
		}
		services = append(services, line)
	}
	return services
}

// StartServer ensures the adb daemon is running. Without this the first
// `adb pair` call sometimes hangs on daemon startup before the mDNS
// announce window closes.
func StartServer(ctx context.Context, adbPath string) error {
	cmd := exec.CommandContext(ctx, adbPath, "start-server")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("adb start-server: %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// KillServer stops the adb daemon before an explicit restart.
func KillServer(ctx context.Context, adbPath string) error {
	cmd := exec.CommandContext(ctx, adbPath, "kill-server")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("adb kill-server: %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

type ServerStatusInfo struct {
	MDNSEnabled *bool
	MDNSBackend string
}

// ServerStatus reads adb's server settings after the server has started.
func ServerStatus(ctx context.Context, adbPath string) (ServerStatusInfo, error) {
	cmd := exec.CommandContext(ctx, adbPath, "server-status")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ServerStatusInfo{}, fmt.Errorf("adb server-status: %w: %s", err, bytes.TrimSpace(out))
	}
	return ParseServerStatus(string(out)), nil
}

// ParseServerStatus extracts the mDNS fields from adb's text-proto output.
func ParseServerStatus(raw string) ServerStatusInfo {
	var status ServerStatusInfo
	for _, line := range strings.Split(raw, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		switch key {
		case "mdns_enabled":
			if value == "true" || value == "false" {
				enabled := value == "true"
				status.MDNSEnabled = &enabled
			}
		case "mdns_backend":
			status.MDNSBackend = value
		}
	}
	return status
}

// Pair runs `adb pair host:port`, sends the password through stdin so it is not
// exposed in the process arguments, and returns the stdout/stderr on failure.
// Success is detected by the "Successfully paired" substring, which adb prints
// on both stdout and stderr across versions.
func Pair(ctx context.Context, adbPath, host string, port int, password string) error {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	cmd := exec.CommandContext(ctx, adbPath, "pair", addr)
	cmd.Stdin = strings.NewReader(password + "\n")
	out, err := cmd.CombinedOutput()
	combined := string(out)
	if err != nil {
		return fmt.Errorf("adb pair %s failed: %w\n%s", addr, err, strings.TrimSpace(combined))
	}
	if !strings.Contains(combined, "Successfully paired") {
		return fmt.Errorf("adb pair %s: unexpected output: %s", addr, strings.TrimSpace(combined))
	}
	return nil
}

// Disconnect disconnects one TCP endpoint, or every TCP endpoint when address
// is empty. USB transports are not affected by adb disconnect.
func Disconnect(ctx context.Context, adbPath, address string) (string, error) {
	args := []string{"disconnect"}
	if address != "" {
		args = append(args, address)
	}
	cmd := exec.CommandContext(ctx, adbPath, args...)
	out, err := cmd.CombinedOutput()
	combined := strings.TrimSpace(string(out))
	if err != nil {
		return combined, fmt.Errorf("adb disconnect: %w: %s", err, combined)
	}
	return combined, nil
}

// Connect runs `adb connect host:port`. adb prints "connected to ..." on
// success and "failed to connect" / "cannot connect" on failure, but still
// exits 0 in some versions — so we inspect output.
func Connect(ctx context.Context, adbPath, host string, port int) (string, error) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	cmd := exec.CommandContext(ctx, adbPath, "connect", addr)
	out, err := cmd.CombinedOutput()
	combined := strings.TrimSpace(string(out))
	if err != nil {
		return combined, fmt.Errorf("adb connect %s: %w: %s", addr, err, combined)
	}
	lower := strings.ToLower(combined)
	if strings.Contains(lower, "failed to connect") || strings.Contains(lower, "cannot connect") {
		return combined, fmt.Errorf("adb connect %s: %s", addr, combined)
	}
	return combined, nil
}

func DeviceName(ctx context.Context, adbPath, serial string) (string, error) {
	info, err := DeviceInfoForSerial(ctx, adbPath, serial)
	if err != nil {
		return "", err
	}
	name := info.DisplayName()
	if name == "" {
		return "", fmt.Errorf("adb device %s: empty device properties", serial)
	}
	return name, nil
}

func DeviceInfoForSerial(ctx context.Context, adbPath, serial string) (DeviceInfo, error) {
	props := map[string]string{}
	for _, prop := range []string{"ro.product.manufacturer", "ro.product.model", "ro.serialno"} {
		value, err := getProp(ctx, adbPath, serial, prop)
		if err != nil {
			return DeviceInfo{}, err
		}
		props[prop] = value
	}
	return DeviceInfo{
		Manufacturer: props["ro.product.manufacturer"],
		Model:        props["ro.product.model"],
		Serial:       props["ro.serialno"],
	}, nil
}

func getProp(ctx context.Context, adbPath, serial, prop string) (string, error) {
	cmd := exec.CommandContext(ctx, adbPath, "-s", serial, "shell", "getprop", prop)
	out, err := cmd.CombinedOutput()
	combined := strings.TrimSpace(string(out))
	if err != nil {
		return "", fmt.Errorf("adb -s %s shell getprop %s: %w: %s", serial, prop, err, combined)
	}
	return combined, nil
}

func compactStrings(values ...string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
	}
	return out
}
