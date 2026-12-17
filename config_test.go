package main

import (
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
)

func TestValidateMaxPeers(t *testing.T) {
	tests := []struct {
		name     string
		maxPeers int
		wantErr  bool
	}{
		{name: "negative", maxPeers: -1, wantErr: true},
		{name: "zero", wantErr: true},
		{name: "positive", maxPeers: 1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateMaxPeers(test.maxPeers)
			if test.wantErr && err == nil {
				t.Fatal("expected validation error")
			}
			if !test.wantErr && err != nil {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
}

// TestProxyTorIsolation checks when --torisolation applies to --proxy: always,
// unless --onion is set too, in which case it applies to the onion proxy.
func TestProxyTorIsolation(t *testing.T) {
	tests := []struct {
		name         string
		torIsolation bool
		onionProxy   string
		want         bool
	}{
		{name: "isolation", torIsolation: true, want: true},
		{name: "no isolation"},
		{
			name:         "bridge mode",
			torIsolation: true,
			onionProxy:   "127.0.0.1:9050",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := proxyTorIsolation(
				test.torIsolation, test.onionProxy,
			)
			if got != test.want {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}

var (
	rpcuserRegexp = regexp.MustCompile("(?m)^rpcuser=.+$")
	rpcpassRegexp = regexp.MustCompile("(?m)^rpcpass=.+$")
)

func TestCreateDefaultConfigFile(t *testing.T) {
	// find out where the sample config lives
	_, path, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("Failed finding config file path")
	}
	sampleConfigFile := filepath.Join(filepath.Dir(path), "sample-cairn.conf")

	// Setup a temporary directory
	tmpDir := t.TempDir()
	testpath := filepath.Join(tmpDir, "test.conf")

	// copy config file to location of btcd binary
	data, err := os.ReadFile(sampleConfigFile)
	if err != nil {
		t.Fatalf("Failed reading sample config file: %v", err)
	}
	appPath, err := filepath.Abs(filepath.Dir(os.Args[0]))
	if err != nil {
		t.Fatalf("Failed obtaining app path: %v", err)
	}
	tmpConfigFile := filepath.Join(appPath, "sample-cairn.conf")
	err = os.WriteFile(tmpConfigFile, data, 0644)
	if err != nil {
		t.Fatalf("Failed copying sample config file: %v", err)
	}

	err = createDefaultConfigFile(testpath)

	if err != nil {
		t.Fatalf("Failed to create a default config file: %v", err)
	}

	content, err := os.ReadFile(testpath)
	if err != nil {
		t.Fatalf("Failed to read generated default config file: %v", err)
	}

	if !rpcuserRegexp.Match(content) {
		t.Error("Could not find rpcuser in generated default config file.")
	}

	if !rpcpassRegexp.Match(content) {
		t.Error("Could not find rpcpass in generated default config file.")
	}
}

// TestDefaultCairnSeeds: a first run is handed two seeds on different hosts,
// so that one host being unreachable does not leave a newcomer with nowhere to
// go, and the first of them is the primary one (LisaHost).
func TestDefaultCairnSeeds(t *testing.T) {
	if defaultCairnSeeds[0] != "216.36.87.196:21001" {
		t.Fatalf("primary seed is %q, want the LisaHost seed", defaultCairnSeeds[0])
	}
	if len(defaultCairnSeeds) < 2 {
		t.Fatalf("only %d default seed(s)", len(defaultCairnSeeds))
	}
	hosts := make(map[string]int)
	for _, s := range defaultCairnSeeds {
		host, port, err := net.SplitHostPort(s)
		if err != nil || host == "" || port == "" {
			t.Fatalf("seed %q is not host:port", s)
		}
		hosts[host]++
		if hosts[host] > 1 {
			t.Fatalf("two default seeds share the host %q", host)
		}
	}
}
