package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/lindevhard/wadb/internal/adb"
	"github.com/lindevhard/wadb/internal/mdns"
)

func TestRunPairOnlyUsesExplicitADBPathAndSkipsConnect(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	wantADB := "/tmp/custom-adb"
	var started, paired, connected bool

	getADBVersion = func(_ context.Context, adbPath string) (adb.VersionInfo, error) {
		if adbPath != wantADB {
			t.Fatalf("Version adbPath = %q, want %q", adbPath, wantADB)
		}
		return adb.VersionInfo{Raw: "Version 37.0.0", PlatformToolsMajor: 37}, nil
	}
	adbStartServer = func(_ context.Context, adbPath string) error {
		if adbPath != wantADB {
			t.Fatalf("StartServer adbPath = %q, want %q", adbPath, wantADB)
		}
		started = true
		return nil
	}
	browsePairing = func(_ context.Context, _ string, _ mdns.Options) (mdns.Endpoint, error) {
		return mdns.Endpoint{Host: "192.168.1.10", Port: 37123}, nil
	}
	adbPair = func(_ context.Context, adbPath, host string, port int, password string) error {
		if adbPath != wantADB {
			t.Fatalf("Pair adbPath = %q, want %q", adbPath, wantADB)
		}
		if host != "192.168.1.10" || port != 37123 {
			t.Fatalf("Pair endpoint = %s:%d, want 192.168.1.10:37123", host, port)
		}
		if password == "" {
			t.Fatal("Pair password is empty")
		}
		paired = true
		return nil
	}
	adbConnect = func(context.Context, string, string, int) (string, error) {
		connected = true
		return "", nil
	}

	withDiscardedOutput(t, func() {
		err := run(runOptions{
			ADBPath:        wantADB,
			PairingTimeout: time.Second,
			ConnectTimeout: time.Second,
			PairOnly:       true,
		})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	})

	if !started {
		t.Fatal("StartServer was not called")
	}
	if !paired {
		t.Fatal("Pair was not called")
	}
	if connected {
		t.Fatal("Connect was called in pair-only mode")
	}
}

func TestDoctorUsesExplicitADBPath(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	wantADB := "/tmp/doctor-adb"
	var started, listed bool
	adbKillServer = func(context.Context, string) error {
		t.Fatal("kill-server called without --restart-adb")
		return nil
	}

	getADBVersion = func(_ context.Context, adbPath string) (adb.VersionInfo, error) {
		if adbPath != wantADB {
			t.Fatalf("Version adbPath = %q, want %q", adbPath, wantADB)
		}
		return adb.VersionInfo{Raw: "Version 37.0.0", PlatformToolsMajor: 37}, nil
	}
	adbStartServer = func(_ context.Context, adbPath string) error {
		if adbPath != wantADB {
			t.Fatalf("StartServer adbPath = %q, want %q", adbPath, wantADB)
		}
		started = true
		return nil
	}
	adbMDNSServices = func(_ context.Context, adbPath string) (string, error) {
		if adbPath != wantADB {
			t.Fatalf("MDNSServices adbPath = %q, want %q", adbPath, wantADB)
		}
		listed = true
		return "List of discovered mdns services\n", nil
	}

	withDiscardedOutput(t, func() {
		if err := doctor(runOptions{ADBPath: wantADB}); err != nil {
			t.Fatalf("doctor: %v", err)
		}
	})

	if !started {
		t.Fatal("StartServer was not called")
	}
	if !listed {
		t.Fatal("MDNSServices was not called")
	}
}

func TestCapabilitiesIdentifyDoctorRestartAsMutating(t *testing.T) {
	for _, command := range buildCapabilities().Commands {
		if command.Invocation == "wadb doctor --restart-adb" {
			if !command.MutatesState || !command.SupportsStructuredOutput {
				t.Fatalf("restart capability = %+v", command)
			}
			return
		}
	}
	t.Fatal("doctor restart capability missing")
}

func TestDoctorRestartADBStopsThenStartsBeforeMDNS(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	var calls []string
	adbKillServer = func(_ context.Context, path string) error {
		calls = append(calls, "kill:"+path)
		return nil
	}
	adbStartServer = func(_ context.Context, path string) error {
		calls = append(calls, "start:"+path)
		return nil
	}
	adbMDNSServices = func(_ context.Context, path string) (string, error) {
		calls = append(calls, "mdns:"+path)
		return "", nil
	}

	stdout := captureStdout(t, func() {
		if code := executeCLI([]string{"doctor", "--restart-adb", "--adb", "/tmp/doctor-adb", "--output", "json"}); code != 0 {
			t.Fatalf("exit code = %d", code)
		}
	})
	if got, want := strings.Join(calls, ","), "kill:/tmp/doctor-adb,start:/tmp/doctor-adb,mdns:/tmp/doctor-adb"; got != want {
		t.Fatalf("calls = %q, want %q", got, want)
	}
	response := decodeJSONResponse(t, stdout)
	result := response.Result.(map[string]any)
	if result["adb_server"] != "running" || result["adb_restarted"] != true {
		t.Fatalf("doctor result = %#v", result)
	}
}

func TestDoctorRestartADBStopsOnKillFailure(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	adbKillServer = func(context.Context, string) error { return errors.New("daemon refused") }
	adbStartServer = func(context.Context, string) error {
		t.Fatal("start-server called after kill-server failed")
		return nil
	}
	stdout := captureStdout(t, func() {
		if code := executeCLI([]string{"doctor", "--restart-adb", "--adb", "/tmp/doctor-adb", "--output", "json"}); code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
	})
	response := decodeJSONResponse(t, stdout)
	if response.OK || response.Error.Code != "adb_error" || !strings.Contains(response.Error.Message, "daemon refused") {
		t.Fatalf("doctor error = %+v", response)
	}
}

func TestDoctorReportsMDNSConfiguration(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	adbServerStatus = func(context.Context, string) (adb.ServerStatusInfo, error) {
		disabled := false
		return adb.ServerStatusInfo{MDNSEnabled: &disabled, MDNSBackend: "OPENSCREEN"}, nil
	}
	getADBVersion = func(context.Context, string) (adb.VersionInfo, error) {
		return adb.VersionInfo{PlatformToolsMajor: 37}, nil
	}
	stdout := captureStdout(t, func() {
		if err := doctor(runOptions{ADBPath: "/tmp/adb", Output: "json"}); err != nil {
			t.Fatal(err)
		}
	})
	response := decodeJSONResponse(t, stdout)
	result := response.Result.(map[string]any)
	if result["mdns_enabled"] != false || result["mdns_backend"] != "OPENSCREEN" {
		t.Fatalf("doctor result = %#v", result)
	}
	warnings := fmt.Sprint(result["warnings"])
	if !strings.Contains(warnings, "mDNS is disabled") || !strings.Contains(warnings, "OPENSCREEN") {
		t.Fatalf("warnings = %q", warnings)
	}
	if strings.Contains(fmt.Sprint(result["hints"]), "No mDNS services is normal") {
		t.Fatalf("misleading hints = %v", result["hints"])
	}
}

func TestDoctorContinuesWhenServerStatusUnavailable(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()
	adbServerStatus = func(context.Context, string) (adb.ServerStatusInfo, error) {
		return adb.ServerStatusInfo{}, errors.New("unknown command")
	}
	calledMDNS := false
	adbMDNSServices = func(context.Context, string) (string, error) {
		calledMDNS = true
		return "", nil
	}
	stdout := captureStdout(t, func() {
		if err := doctor(runOptions{ADBPath: "/tmp/adb", Output: "json"}); err != nil {
			t.Fatal(err)
		}
	})
	result := decodeJSONResponse(t, stdout).Result.(map[string]any)
	if !calledMDNS || !strings.Contains(fmt.Sprint(result["warnings"]), "server-status") {
		t.Fatalf("doctor result = %#v, calledMDNS = %t", result, calledMDNS)
	}
}

func TestLoadEnvOptions(t *testing.T) {
	t.Setenv("WADB_ADB", " /tmp/env-adb ")
	t.Setenv("WADB_IFACE", " en0 ")
	t.Setenv("WADB_PAIR_ONLY", "true")
	t.Setenv("WADB_QR_ASCII", "1")
	t.Setenv("WADB_QR_INVERT", "true")
	t.Setenv("WADB_QR_SIXEL", "0")
	t.Setenv("WADB_VERBOSE", "false")
	t.Setenv("WADB_NON_INTERACTIVE", "true")
	t.Setenv("WADB_PAIR_TIMEOUT", "3m")
	t.Setenv("WADB_CONNECT_TIMEOUT", "45s")
	t.Setenv("WADB_SCAN_TIMEOUT", "5s")
	t.Setenv("WADB_DEVICE", " pixel-8 ")
	t.Setenv("WADB_ALL", "true")
	t.Setenv("WADB_JSON", "true")
	t.Setenv("WADB_OUTPUT", "json")

	got, err := loadEnvOptions()
	if err != nil {
		t.Fatalf("loadEnvOptions: %v", err)
	}
	if got.ADBPath != "/tmp/env-adb" {
		t.Fatalf("ADBPath = %q, want /tmp/env-adb", got.ADBPath)
	}
	if got.Iface != "en0" {
		t.Fatalf("Iface = %q, want en0", got.Iface)
	}
	if !got.PairOnly {
		t.Fatal("PairOnly = false, want true")
	}
	if !got.QRASCII {
		t.Fatal("QRASCII = false, want true")
	}
	if !got.QRInvert {
		t.Fatal("QRInvert = false, want true")
	}
	if got.QRSixel {
		t.Fatal("QRSixel = true, want false")
	}
	if got.Verbose || !got.NonInteractive {
		t.Fatalf("agent mode environment options = %+v", got)
	}
	if got.PairingTimeout != 3*time.Minute {
		t.Fatalf("PairingTimeout = %s, want 3m", got.PairingTimeout)
	}
	if got.ConnectTimeout != 45*time.Second {
		t.Fatalf("ConnectTimeout = %s, want 45s", got.ConnectTimeout)
	}
	if got.ScanTimeout != 5*time.Second || got.Device != "pixel-8" || !got.All || !got.JSON || got.Output != "json" {
		t.Fatalf("device-manager environment options = %+v", got)
	}
}

func TestLoadEnvOptionsRejectsInvalidValues(t *testing.T) {
	t.Setenv("WADB_PAIR_ONLY", "sometimes")
	if _, err := loadEnvOptions(); err == nil {
		t.Fatal("loadEnvOptions accepted invalid boolean")
	}

	t.Setenv("WADB_PAIR_ONLY", "")
	t.Setenv("WADB_CONNECT_TIMEOUT", "soon")
	if _, err := loadEnvOptions(); err == nil {
		t.Fatal("loadEnvOptions accepted invalid duration")
	}
}

func TestLoadEnvOptionsRejectsInvalidOutputFormat(t *testing.T) {
	t.Setenv("WADB_OUTPUT", "yaml")
	if _, err := loadEnvOptions(); err == nil {
		t.Fatal("loadEnvOptions accepted an unsupported output format")
	}
}

func TestCLIFlagsOverrideEnvDefaults(t *testing.T) {
	envOpts := runOptions{
		ADBPath:        "/tmp/env-adb",
		Iface:          "en0",
		PairingTimeout: 3 * time.Minute,
		ConnectTimeout: 45 * time.Second,
		PairOnly:       true,
		QRASCII:        true,
		QRInvert:       true,
		Verbose:        true,
		NonInteractive: true,
	}

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	_, options := registerFlags(fs, envOpts)

	if err := fs.Parse([]string{
		"--adb", "/tmp/flag-adb",
		"--iface", "en1",
		"--pair-only=false",
		"--qr-ascii=false",
		"--qr-invert=false",
		"--verbose=false",
		"--non-interactive=false",
		"--pair-timeout", "10s",
		"--connect-timeout", "20s",
		"--scan-timeout", "4s",
		"--device", "pixel-8",
		"--all",
		"--json",
		"--output", "json",
	}); err != nil {
		t.Fatalf("Parse: %v", err)
	}

	got := options()
	if got.ADBPath != "/tmp/flag-adb" {
		t.Fatalf("ADBPath = %q, want /tmp/flag-adb", got.ADBPath)
	}
	if got.Iface != "en1" {
		t.Fatalf("Iface = %q, want en1", got.Iface)
	}
	if got.PairOnly || got.QRASCII || got.QRInvert || got.Verbose || got.NonInteractive {
		t.Fatalf("bool flags did not override env defaults: %+v", got)
	}
	if got.PairingTimeout != 10*time.Second {
		t.Fatalf("PairingTimeout = %s, want 10s", got.PairingTimeout)
	}
	if got.ConnectTimeout != 20*time.Second {
		t.Fatalf("ConnectTimeout = %s, want 20s", got.ConnectTimeout)
	}
	if got.ScanTimeout != 4*time.Second || got.Device != "pixel-8" || !got.All || !got.JSON || got.Output != "json" {
		t.Fatalf("device-manager flags = %+v", got)
	}
}

func TestNormalizeCLIArgsAllowsFlagsAfterCommands(t *testing.T) {
	tests := []struct {
		args []string
		want []string
	}{
		{[]string{"devices", "--verbose", "--scan-timeout", "5s"}, []string{"--verbose", "--scan-timeout", "5s", "devices"}},
		{[]string{"pair", "192.168.1.20:37123", "--pair-only"}, []string{"--pair-only", "pair", "192.168.1.20:37123"}},
		{[]string{"connect", "--device=pixel", "--json"}, []string{"--device=pixel", "--json", "connect"}},
		{[]string{"doctor", "--output", "json"}, []string{"--output", "json", "doctor"}},
		{[]string{"--iface", "en0", "disconnect", "--all"}, []string{"--iface", "en0", "--all", "disconnect"}},
	}
	for _, tt := range tests {
		got, err := normalizeCLIArgs(tt.args)
		if err != nil {
			t.Fatalf("normalizeCLIArgs(%v): %v", tt.args, err)
		}
		if strings.Join(got, "|") != strings.Join(tt.want, "|") {
			t.Errorf("normalizeCLIArgs(%v) = %v, want %v", tt.args, got, tt.want)
		}
	}
}

var (
	optionToken     = regexp.MustCompile(`--?[a-zA-Z][a-zA-Z0-9-]*`)
	fishLongOption  = regexp.MustCompile(`-l\s+(\S+)`)
	fishShortOption = regexp.MustCompile(`-s\s+(\S+)`)
)

// TestPackagedFilesDocumentEveryFlag keeps the shell completions and the man
// page from drifting: every flag the binary accepts has to appear in each of
// them, so adding one without packaging it fails here rather than shipping.
func TestPackagedFilesDocumentEveryFlag(t *testing.T) {
	fs := flag.NewFlagSet("wadb", flag.ContinueOnError)
	registerFlags(fs, runOptions{})

	var flags []string
	fs.VisitAll(func(f *flag.Flag) {
		dashes := "--"
		if len(f.Name) == 1 {
			dashes = "-"
		}
		flags = append(flags, dashes+f.Name)
	})

	for _, path := range []string{
		"completions/wadb.bash",
		"completions/wadb.zsh",
		"completions/wadb.fish",
		"man/wadb.1",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		// Man pages escape the hyphens they print, and fish spells options as
		// "-l name" and "-s v" rather than writing the dashes out.
		content := strings.ReplaceAll(string(raw), `\-`, "-")
		if strings.HasSuffix(path, ".fish") {
			content = fishLongOption.ReplaceAllString(content, "--$1")
			content = fishShortOption.ReplaceAllString(content, "-$1")
		}

		// Match whole options, so that -v is not satisfied by --verbose.
		mentioned := make(map[string]bool)
		for _, option := range optionToken.FindAllString(content, -1) {
			mentioned[option] = true
		}
		for _, name := range flags {
			if !mentioned[name] {
				t.Errorf("%s does not mention %s", path, name)
			}
		}
		for _, command := range []string{"pair", "connect", "devices", "disconnect", "doctor", "capabilities", "schema"} {
			if !strings.Contains(content, command) {
				t.Errorf("%s does not mention the %s command", path, command)
			}
		}
	}
}

func TestPairByCodePairsAndConnects(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	wantADB := "/tmp/pair-adb"
	var pairedAddress, pairedCode, connectedAddress string

	readPairingCode = func() (string, error) { return "123456", nil }
	browsePairing = func(context.Context, string, mdns.Options) (mdns.Endpoint, error) {
		t.Fatal("pair-by-code browsed for a QR pairing announce")
		return mdns.Endpoint{}, nil
	}
	adbPair = func(_ context.Context, adbPath, host string, port int, code string) error {
		if adbPath != wantADB {
			t.Fatalf("Pair adbPath = %q, want %q", adbPath, wantADB)
		}
		pairedAddress = fmt.Sprintf("%s:%d", host, port)
		pairedCode = code
		return nil
	}
	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return []mdns.Endpoint{
			{Host: "192.168.1.99", Port: 40001},
			{Host: "192.168.1.20", Port: 40002},
		}, nil
	}
	adbConnect = func(_ context.Context, _ string, host string, port int) (string, error) {
		connectedAddress = fmt.Sprintf("%s:%d", host, port)
		return "connected", nil
	}

	withDiscardedOutput(t, func() {
		err := pairByCode(runOptions{
			ADBPath:        wantADB,
			ConnectTimeout: time.Second,
		}, "192.168.1.20:37123")
		if err != nil {
			t.Fatalf("pairByCode: %v", err)
		}
	})

	if pairedAddress != "192.168.1.20:37123" {
		t.Fatalf("paired address = %q, want 192.168.1.20:37123", pairedAddress)
	}
	if pairedCode != "123456" {
		t.Fatalf("pairing code = %q, want 123456", pairedCode)
	}
	if connectedAddress != "192.168.1.20:40002" {
		t.Fatalf("connected address = %q, want preferred host 192.168.1.20:40002", connectedAddress)
	}
}

func TestPairByCodePairOnlySkipsConnect(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	readPairingCode = func() (string, error) { return "654321", nil }
	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		t.Fatal("pair-only mode browsed for a connect endpoint")
		return nil, nil
	}
	adbConnect = func(context.Context, string, string, int) (string, error) {
		t.Fatal("pair-only mode ran adb connect")
		return "", nil
	}

	withDiscardedOutput(t, func() {
		if err := pairByCode(runOptions{ADBPath: "/tmp/pair-adb", PairOnly: true}, "pixel.local:37123"); err != nil {
			t.Fatalf("pairByCode: %v", err)
		}
	})
}

func TestPairByCodeRejectsInvalidAddressBeforeSetup(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	adbStartServer = func(context.Context, string) error {
		t.Fatal("ADB server started for an invalid address")
		return nil
	}
	readPairingCode = func() (string, error) {
		t.Fatal("pairing code requested for an invalid address")
		return "", nil
	}

	if err := pairByCode(runOptions{ADBPath: "/tmp/pair-adb"}, "192.168.1.20"); err == nil {
		t.Fatal("pairByCode accepted an address without a port")
	}
}

func TestValidatePairingCode(t *testing.T) {
	for _, code := range []string{"", "12345", "1234567", "12a456", "１２３４５６"} {
		if err := validatePairingCode(code); err == nil {
			t.Errorf("validatePairingCode(%q) succeeded", code)
		}
	}
	if err := validatePairingCode("012345"); err != nil {
		t.Fatalf("validatePairingCode rejected valid code: %v", err)
	}
}

func TestParseEndpointAcceptsIPv6(t *testing.T) {
	got, err := parseEndpoint("[fe80::1234]:37123")
	if err != nil {
		t.Fatalf("parseEndpoint: %v", err)
	}
	if got.Host != "fe80::1234" || got.Port != 37123 {
		t.Fatalf("parseEndpoint = %+v, want host fe80::1234 port 37123", got)
	}
}

func TestRunPrefersConnectEndpointFromPairingHost(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	var tried []string

	browsePairing = func(context.Context, string, mdns.Options) (mdns.Endpoint, error) {
		return mdns.Endpoint{Host: "192.168.1.20", Port: 37123}, nil
	}
	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return []mdns.Endpoint{
			{Host: "192.168.1.99", Port: 40001},
			{Host: "192.168.1.20", Port: 40002},
		}, nil
	}
	adbConnect = func(_ context.Context, _ string, host string, port int) (string, error) {
		tried = append(tried, host)
		return "connected", nil
	}
	adbDeviceName = func(context.Context, string, string) (string, error) {
		return "Google Pixel 8", nil
	}

	withDiscardedOutput(t, func() {
		err := run(runOptions{
			ADBPath:        "/tmp/custom-adb",
			PairingTimeout: time.Second,
			ConnectTimeout: time.Second,
		})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	})

	if len(tried) != 1 {
		t.Fatalf("tried %d endpoints, want 1: %v", len(tried), tried)
	}
	if tried[0] != "192.168.1.20" {
		t.Fatalf("first connect host = %q, want pairing host", tried[0])
	}
}

func TestRunFallsBackWhenPreferredConnectEndpointFails(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	var tried []string

	browsePairing = func(context.Context, string, mdns.Options) (mdns.Endpoint, error) {
		return mdns.Endpoint{Host: "192.168.1.20", Port: 37123}, nil
	}
	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return []mdns.Endpoint{
			{Host: "192.168.1.99", Port: 40001},
			{Host: "192.168.1.20", Port: 40002},
			{Host: "192.168.1.21", Port: 40003},
		}, nil
	}
	adbConnect = func(_ context.Context, _ string, host string, port int) (string, error) {
		addr := fmt.Sprintf("%s:%d", host, port)
		tried = append(tried, addr)
		if addr == "192.168.1.20:40002" {
			return "", errors.New("preferred endpoint refused connection")
		}
		return "connected", nil
	}

	withDiscardedOutput(t, func() {
		err := run(runOptions{
			ADBPath:        "/tmp/custom-adb",
			PairingTimeout: time.Second,
			ConnectTimeout: time.Second,
		})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	})

	want := []string{"192.168.1.20:40002", "192.168.1.99:40001"}
	if len(tried) != len(want) {
		t.Fatalf("tried endpoints = %v, want %v", tried, want)
	}
	for i := range want {
		if tried[i] != want[i] {
			t.Fatalf("tried[%d] = %q, want %q; all tried %v", i, tried[i], want[i], tried)
		}
	}
}

func TestRunReturnsAllConnectFailures(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	browsePairing = func(context.Context, string, mdns.Options) (mdns.Endpoint, error) {
		return mdns.Endpoint{Host: "192.168.1.20", Port: 37123}, nil
	}
	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return []mdns.Endpoint{
			{Host: "192.168.1.20", Port: 40002},
			{Host: "192.168.1.99", Port: 40001},
		}, nil
	}
	adbConnect = func(_ context.Context, _ string, host string, port int) (string, error) {
		return "", fmt.Errorf("connect %s:%d failed", host, port)
	}

	var err error
	withDiscardedOutput(t, func() {
		err = run(runOptions{
			ADBPath:        "/tmp/custom-adb",
			PairingTimeout: time.Second,
			ConnectTimeout: time.Second,
		})
	})
	if err == nil {
		t.Fatal("run succeeded, want connect failure")
	}

	got := err.Error()
	for _, want := range []string{
		"failed to connect to 2 discovered endpoint(s)",
		"connect 192.168.1.20:40002 failed",
		"connect 192.168.1.99:40001 failed",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("error %q does not contain %q", got, want)
		}
	}
}

func TestRunIgnoresDeviceNameFailureAfterSuccessfulConnect(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	var nameSerial string

	browsePairing = func(context.Context, string, mdns.Options) (mdns.Endpoint, error) {
		return mdns.Endpoint{Host: "192.168.1.20", Port: 37123}, nil
	}
	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return []mdns.Endpoint{{Host: "192.168.1.20", Port: 40002}}, nil
	}
	adbConnect = func(context.Context, string, string, int) (string, error) {
		return "connected", nil
	}
	adbDeviceName = func(_ context.Context, _ string, serial string) (string, error) {
		nameSerial = serial
		return "", errors.New("getprop unavailable")
	}

	withDiscardedOutput(t, func() {
		err := run(runOptions{
			ADBPath:        "/tmp/custom-adb",
			PairingTimeout: time.Second,
			ConnectTimeout: time.Second,
		})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	})

	if nameSerial != "192.168.1.20:40002" {
		t.Fatalf("DeviceName serial = %q, want 192.168.1.20:40002", nameSerial)
	}
}

func TestRunBrowsesOnlyTheRequestedInterface(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	wantIface := localInterface(t)
	var pairingIface, connectIface string

	browsePairing = func(_ context.Context, _ string, opts mdns.Options) (mdns.Endpoint, error) {
		pairingIface = opts.Iface
		return mdns.Endpoint{Host: "192.168.1.20", Port: 37123}, nil
	}
	browseConnect = func(_ context.Context, _ time.Duration, opts mdns.Options) ([]mdns.Endpoint, error) {
		connectIface = opts.Iface
		return []mdns.Endpoint{{Host: "192.168.1.20", Port: 40002}}, nil
	}
	adbConnect = func(context.Context, string, string, int) (string, error) {
		return "connected", nil
	}

	withDiscardedOutput(t, func() {
		err := run(runOptions{
			ADBPath:        "/tmp/custom-adb",
			Iface:          wantIface,
			PairingTimeout: time.Second,
			ConnectTimeout: time.Second,
		})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	})

	if pairingIface != wantIface {
		t.Fatalf("pairing browse iface = %q, want %q", pairingIface, wantIface)
	}
	if connectIface != wantIface {
		t.Fatalf("connect browse iface = %q, want %q", connectIface, wantIface)
	}
}

func TestConnectBrowsesOnlyTheRequestedInterface(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	wantIface := localInterface(t)
	var gotIface string

	browseConnect = func(_ context.Context, _ time.Duration, opts mdns.Options) ([]mdns.Endpoint, error) {
		gotIface = opts.Iface
		return []mdns.Endpoint{{Host: "192.168.1.30", Port: 40002}}, nil
	}
	adbConnect = func(context.Context, string, string, int) (string, error) {
		return "connected", nil
	}

	withDiscardedOutput(t, func() {
		err := connect(runOptions{
			ADBPath:        "/tmp/connect-adb",
			Iface:          wantIface,
			ConnectTimeout: time.Second,
		})
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
	})

	if gotIface != wantIface {
		t.Fatalf("connect browse iface = %q, want %q", gotIface, wantIface)
	}
}

func TestMDNSOptionsLogsOnlyWhenVerbose(t *testing.T) {
	got, err := (runOptions{}).mdnsOptions()
	if err != nil {
		t.Fatalf("mdnsOptions: %v", err)
	}
	if got.Logf != nil {
		t.Fatal("Logf is set without --verbose")
	}

	got, err = (runOptions{Verbose: true}).mdnsOptions()
	if err != nil {
		t.Fatalf("mdnsOptions: %v", err)
	}
	if got.Logf == nil {
		t.Fatal("Logf is nil with --verbose")
	}
}

func TestMDNSOptionsRejectsUnusableInterface(t *testing.T) {
	if _, err := (runOptions{Iface: "wadb-does-not-exist0"}).mdnsOptions(); err == nil {
		t.Fatal("mdnsOptions accepted an unknown interface")
	}
}

func TestConnectFailsBeforeStartingADBOnBadInterface(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	adbStartServer = func(context.Context, string) error {
		t.Fatal("adb server was started despite an unusable --iface")
		return nil
	}

	var err error
	withDiscardedOutput(t, func() {
		err = connect(runOptions{ADBPath: "/tmp/connect-adb", Iface: "wadb-does-not-exist0", ConnectTimeout: time.Second})
	})
	if err == nil {
		t.Fatal("connect succeeded with an unusable --iface")
	}
	if !strings.Contains(err.Error(), "wadb-does-not-exist0") {
		t.Fatalf("error %q does not name the interface", err)
	}
}

func TestConnectSkipsPairingAndConnectsDiscoveredDevice(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	wantADB := "/tmp/connect-adb"
	var started bool
	var nameSerial string

	adbStartServer = func(_ context.Context, adbPath string) error {
		if adbPath != wantADB {
			t.Fatalf("StartServer adbPath = %q, want %q", adbPath, wantADB)
		}
		started = true
		return nil
	}
	browsePairing = func(context.Context, string, mdns.Options) (mdns.Endpoint, error) {
		t.Fatal("connect browsed for a pairing announce")
		return mdns.Endpoint{}, nil
	}
	adbPair = func(context.Context, string, string, int, string) error {
		t.Fatal("connect ran adb pair")
		return nil
	}
	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return []mdns.Endpoint{{Host: "192.168.1.30", Port: 40002}}, nil
	}
	adbConnect = func(_ context.Context, adbPath string, host string, port int) (string, error) {
		if adbPath != wantADB {
			t.Fatalf("Connect adbPath = %q, want %q", adbPath, wantADB)
		}
		return fmt.Sprintf("connected to %s:%d", host, port), nil
	}
	adbDeviceName = func(_ context.Context, _ string, serial string) (string, error) {
		nameSerial = serial
		return "Google Pixel 8", nil
	}

	withDiscardedOutput(t, func() {
		if err := connect(runOptions{ADBPath: wantADB, ConnectTimeout: time.Second}); err != nil {
			t.Fatalf("connect: %v", err)
		}
	})

	if !started {
		t.Fatal("StartServer was not called")
	}
	if nameSerial != "192.168.1.30:40002" {
		t.Fatalf("DeviceName serial = %q, want 192.168.1.30:40002", nameSerial)
	}
}

func TestConnectTriesEveryDiscoveredEndpoint(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	var tried []string

	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return []mdns.Endpoint{
			{Host: "192.168.1.40", Port: 40001},
			{Host: "192.168.1.41", Port: 40002},
		}, nil
	}
	adbConnect = func(_ context.Context, _ string, host string, port int) (string, error) {
		addr := fmt.Sprintf("%s:%d", host, port)
		tried = append(tried, addr)
		if addr == "192.168.1.40:40001" {
			return "", errors.New("device is not paired with this host")
		}
		return "connected", nil
	}

	withDiscardedOutput(t, func() {
		if err := connect(runOptions{ADBPath: "/tmp/connect-adb", ConnectTimeout: time.Second}); err != nil {
			t.Fatalf("connect: %v", err)
		}
	})

	want := []string{"192.168.1.40:40001", "192.168.1.41:40002"}
	if len(tried) != len(want) {
		t.Fatalf("tried endpoints = %v, want %v", tried, want)
	}
	for i := range want {
		if tried[i] != want[i] {
			t.Fatalf("tried[%d] = %q, want %q; all tried %v", i, tried[i], want[i], tried)
		}
	}
}

func TestConnectFallsBackToServicesReportedByADB(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	var tried []string

	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return nil, errors.New("context deadline exceeded")
	}
	adbMDNSServices = func(context.Context, string) (string, error) {
		return strings.Join([]string{
			"List of discovered mdns services",
			"studio-AbCdEf1234\t_adb-tls-pairing._tcp\t192.168.1.50:41255",
			"adb-serial-vWTUFy\t_adb-tls-connect._tcp\t192.168.1.50:40002",
		}, "\n"), nil
	}
	adbConnect = func(_ context.Context, _ string, host string, port int) (string, error) {
		tried = append(tried, fmt.Sprintf("%s:%d", host, port))
		return "connected", nil
	}

	withDiscardedOutput(t, func() {
		if err := connect(runOptions{ADBPath: "/tmp/connect-adb", ConnectTimeout: time.Second}); err != nil {
			t.Fatalf("connect: %v", err)
		}
	})

	if len(tried) != 1 || tried[0] != "192.168.1.50:40002" {
		t.Fatalf("tried endpoints = %v, want [192.168.1.50:40002]", tried)
	}
}

func TestRunFallsBackToServicesReportedByADB(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	var tried []string

	browsePairing = func(context.Context, string, mdns.Options) (mdns.Endpoint, error) {
		return mdns.Endpoint{Host: "192.168.1.60", Port: 37123}, nil
	}
	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return nil, errors.New("context deadline exceeded")
	}
	adbMDNSServices = func(context.Context, string) (string, error) {
		return strings.Join([]string{
			"List of discovered mdns services",
			"adb-other-device\t_adb-tls-connect._tcp\t192.168.1.99:40001",
			"adb-paired-device\t_adb-tls-connect._tcp\t192.168.1.60:40002",
		}, "\n"), nil
	}
	adbConnect = func(_ context.Context, _ string, host string, port int) (string, error) {
		tried = append(tried, fmt.Sprintf("%s:%d", host, port))
		return "connected", nil
	}

	withDiscardedOutput(t, func() {
		err := run(runOptions{
			ADBPath:        "/tmp/custom-adb",
			PairingTimeout: time.Second,
			ConnectTimeout: time.Second,
		})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	})

	if len(tried) != 1 || tried[0] != "192.168.1.60:40002" {
		t.Fatalf("tried endpoints = %v, want the pairing host first", tried)
	}
}

func TestConnectKeepsDiscoveryErrorWhenADBReportsNothingUseful(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return nil, errors.New("context deadline exceeded")
	}
	adbMDNSServices = func(context.Context, string) (string, error) {
		return strings.Join([]string{
			"List of discovered mdns services",
			"studio-AbCdEf1234\t_adb-tls-pairing._tcp\t192.168.1.50:41255",
		}, "\n"), nil
	}
	adbConnect = func(context.Context, string, string, int) (string, error) {
		t.Fatal("connect ran adb connect against a pairing endpoint")
		return "", nil
	}

	var err error
	withDiscardedOutput(t, func() {
		err = connect(runOptions{ADBPath: "/tmp/connect-adb", ConnectTimeout: time.Second})
	})
	if err == nil {
		t.Fatal("connect succeeded without a connect endpoint")
	}
	if !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Fatalf("error %q lost the original discovery failure", err)
	}
}

func TestConnectHintsAtPairingWhenNoDeviceAnnounces(t *testing.T) {
	restore := replaceHooks(t)
	defer restore()

	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return nil, errors.New("context deadline exceeded")
	}
	adbConnect = func(context.Context, string, string, int) (string, error) {
		t.Fatal("connect ran adb connect without a discovered endpoint")
		return "", nil
	}

	var err error
	withDiscardedOutput(t, func() {
		err = connect(runOptions{ADBPath: "/tmp/connect-adb", ConnectTimeout: time.Second})
	})
	if err == nil {
		t.Fatal("connect succeeded, want discovery failure")
	}

	got := err.Error()
	for _, want := range []string{
		"no _adb-tls-connect._tcp announce appeared within 1s",
		"context deadline exceeded",
		"run wadb without arguments to pair a new one",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("error %q does not contain %q", got, want)
		}
	}
}

// localInterface returns an interface name this host will accept for --iface.
// Hardcoding one does not travel: a laptop has en0, a CI runner has eth0.
func localInterface(t *testing.T) string {
	t.Helper()
	ifaces, err := mdns.MulticastInterfaces()
	if err != nil {
		t.Fatalf("MulticastInterfaces: %v", err)
	}
	if len(ifaces) == 0 {
		t.Skip("no multicast-capable interface on this host")
	}
	return ifaces[0].Name
}

func replaceHooks(t *testing.T) func() {
	t.Helper()
	oldFindADB := findADB
	oldGetADBVersion := getADBVersion
	oldADBStartServer := adbStartServer
	oldADBKillServer := adbKillServer
	oldADBServerStatus := adbServerStatus
	oldADBMDNSServices := adbMDNSServices
	oldADBDevices := adbDevices
	oldADBDisconnect := adbDisconnect
	oldADBPair := adbPair
	oldADBConnect := adbConnect
	oldADBDeviceName := adbDeviceName
	oldBrowsePairing := browsePairing
	oldBrowseConnect := browseConnect
	oldReadPairingCode := readPairingCode
	oldStdinIsTerminal := stdinIsTerminal

	findADB = func() (string, error) {
		t.Fatal("findADB should not be called when ADBPath is explicit")
		return "", nil
	}
	getADBVersion = func(context.Context, string) (adb.VersionInfo, error) {
		return adb.VersionInfo{}, nil
	}
	adbStartServer = func(context.Context, string) error { return nil }
	adbKillServer = func(context.Context, string) error { return nil }
	adbServerStatus = func(context.Context, string) (adb.ServerStatusInfo, error) { return adb.ServerStatusInfo{}, nil }
	adbMDNSServices = func(context.Context, string) (string, error) { return "", nil }
	adbDevices = func(context.Context, string) ([]adb.DeviceEntry, error) { return nil, nil }
	adbDisconnect = func(context.Context, string, string) (string, error) { return "", nil }
	adbPair = func(context.Context, string, string, int, string) error { return nil }
	adbConnect = func(context.Context, string, string, int) (string, error) { return "", nil }
	adbDeviceName = func(context.Context, string, string) (string, error) { return "", nil }
	browsePairing = func(context.Context, string, mdns.Options) (mdns.Endpoint, error) {
		return mdns.Endpoint{}, nil
	}
	browseConnect = func(context.Context, time.Duration, mdns.Options) ([]mdns.Endpoint, error) {
		return nil, nil
	}
	readPairingCode = func() (string, error) { return "123456", nil }
	stdinIsTerminal = func() bool { return false }

	return func() {
		findADB = oldFindADB
		getADBVersion = oldGetADBVersion
		adbStartServer = oldADBStartServer
		adbKillServer = oldADBKillServer
		adbServerStatus = oldADBServerStatus
		adbMDNSServices = oldADBMDNSServices
		adbDevices = oldADBDevices
		adbDisconnect = oldADBDisconnect
		adbPair = oldADBPair
		adbConnect = oldADBConnect
		adbDeviceName = oldADBDeviceName
		browsePairing = oldBrowsePairing
		browseConnect = oldBrowseConnect
		readPairingCode = oldReadPairingCode
		stdinIsTerminal = oldStdinIsTerminal
	}
}

func withDiscardedOutput(t *testing.T, fn func()) {
	t.Helper()
	oldStdout := os.Stdout
	oldStderr := os.Stderr
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = devNull.Close() }()

	os.Stdout = devNull
	os.Stderr = devNull
	defer func() {
		os.Stdout = oldStdout
		os.Stderr = oldStderr
	}()

	fn()
}
