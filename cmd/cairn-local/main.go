// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// cairn-local brings up a local Cairn development chain, mines it, and prints
// what it is, in Go, so that a stranger needs nothing but the Go toolchain:
// no bash, no curl, no python3.
//
// Two nodes, not one. The CPU miner's generateBlocks loop sleeps and retries
// while the node has no connected peer, so a single node accepts setgenerate,
// logs "CPU miner started", and then mines nothing at all. The second node
// exists only to be that peer.
//
//   go run ./cmd/cairn-local [-b N] [-t SECONDS] [--keep]
//
//   -b N        mine until the chain is at least N blocks tall (default 10)
//   -t SECONDS  give up after this long (default 180)
//   --keep      leave both nodes running when the script exits
//
// Expect -b to overshoot: the development chain starts at an easy proof-of-work
// limit, so the first couple of hundred blocks arrive almost at once and only
// then does LWMA tighten.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	rpcUser = "u"
	rpcPass = "p"

	minerRPC = 21102
	peerRPC  = 21104

	minerListen = "127.0.0.1:21101"
	peerListen  = "127.0.0.1:21103"
)

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func main() {
	target := flag.Int("b", 10, "mine until the chain is at least N blocks tall")
	timeout := flag.Int("t", 180, "give up after this long (seconds)")
	keep := flag.Bool("keep", false, "leave both nodes running when done")
	flag.Parse()

	if err := runLocal(*target, *timeout, *keep); err != nil {
		fmt.Fprintf(os.Stderr, "cairn-local: %v\n", err)
		os.Exit(1)
	}
}

func say(s string) { fmt.Println(s) }

// findSrc returns the module root: $CAIRN_SRC if set, else the nearest
// directory above the working directory that contains go.mod.
func findSrc() (string, error) {
	if s := os.Getenv("CAIRN_SRC"); s != "" {
		return s, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found at or above %s", dir)
		}
		dir = parent
	}
}

// buildNodes compiles the node and cairn-anchor into .bin, the one remaining
// thing that needs the go toolchain. It reuses whatever GOPROXY/GOFLAGS the
// caller already exported.
func buildNodes(src, bin string) error {
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	for _, pkg := range []string{".", "./cmd/cairn-anchor"} {
		name := "cairn"
		if pkg != "." {
			name = "cairn-anchor"
		}
		out := filepath.Join(bin, name+exeSuffix())
		cmd := exec.Command("go", "build", "-o", out, pkg)
		cmd.Dir = src
		cmd.Env = os.Environ()
		if b, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("go build %s: %w\n%s", pkg, err, b)
		}
	}
	return nil
}

// portOpen reports whether something is answering on the given local port.
func portOpen(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 400*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// killNodes ends whatever is holding the development ports and waits for the
// miner's RPC port to fall silent. A node left over from an earlier run answers
// on the same ports with an old chain, and this program would then report the
// height of a chain it did not start.
//
// It stops by port, never by image name. The same executable mines the live
// chain, and a gate that killed every cairn.exe on the machine took the real
// chain offline the one time it ran next to a miner.
func killNodes() error {
	for _, pid := range listeningPids() {
		n, err := strconv.Atoi(pid)
		if err != nil {
			continue
		}
		if p, err := os.FindProcess(n); err == nil {
			_ = p.Kill()
		}
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if !portOpen(minerRPC) {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("a node is still answering on 127.0.0.1:%d", minerRPC)
}

// listeningPids returns the processes listening on a development port, asking
// the platform's own tools: netstat on Windows, lsof elsewhere. No interpreter
// in between, so a stranger with the Go toolchain and nothing else can run it.
func listeningPids() []string {
	ports := []string{"21101", "21102", "21103", "21104"}
	seen := make(map[string]bool)
	var pids []string
	add := func(pid string) {
		if pid == "" || pid == "0" || seen[pid] {
			return
		}
		seen[pid] = true
		pids = append(pids, pid)
	}

	if runtime.GOOS == "windows" {
		out, err := exec.Command("netstat", "-ano", "-p", "tcp").Output()
		if err != nil {
			return nil
		}
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) < 5 || !strings.EqualFold(f[0], "TCP") ||
				!strings.Contains(strings.ToUpper(line), "LISTENING") {
				continue
			}
			for _, port := range ports {
				if strings.HasSuffix(f[1], ":"+port) {
					add(f[len(f)-1])
					break
				}
			}
		}
		return pids
	}

	out, err := exec.Command("lsof", "-t",
		"-i", "tcp:21101", "-i", "tcp:21102", "-i", "tcp:21103", "-i", "tcp:21104").Output()
	if err != nil {
		return nil
	}
	for _, pid := range strings.Fields(string(out)) {
		add(pid)
	}
	return pids
}

// readAddress reads the mining address out of the key file cairn-anchor wrote.
func readAddress(keyPath string) (string, error) {
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return "", err
	}
	var k struct {
		Address string `json:"address"`
	}
	if err := json.Unmarshal(data, &k); err != nil {
		return "", err
	}
	if k.Address == "" {
		return "", fmt.Errorf("no address in %s", keyPath)
	}
	return k.Address, nil
}

// startNode launches one cairn node with its stdout and stderr to a log file.
func startNode(bin, datadir, listen, rpclisten, miningaddr, connect, logPath string) (*exec.Cmd, error) {
	args := []string{
		"--cairntest",
		"--datadir=" + datadir,
		"--rpcuser=" + rpcUser,
		"--rpcpass=" + rpcPass,
		"--notls",
		"--listen=" + listen,
		"--rpclisten=" + rpclisten,
	}
	if miningaddr != "" {
		args = append(args, "--miningaddr="+miningaddr)
	}
	if connect != "" {
		args = append(args, "--connect="+connect)
	}
	logf, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdout = logf
	cmd.Stderr = logf
	if err := cmd.Start(); err != nil {
		logf.Close()
		return nil, err
	}
	return cmd, nil
}

// callRPC does one JSON-RPC 1.0 call and returns the raw result. The params
// argument is already-serialised JSON, e.g. "[]" or "[true, -1]".
func callRPC(port int, method, params string) (json.RawMessage, error) {
	body := []byte(fmt.Sprintf(`{"jsonrpc":"1.0","id":"devnet","method":%q,"params":%s}`, method, params))
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/", port), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(rpcUser, rpcPass)
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if len(r.Error) > 0 && string(r.Error) != "null" {
		return nil, fmt.Errorf("rpc error: %s", r.Error)
	}
	return r.Result, nil
}

func getBlockCount(port int) (int64, error) {
	raw, err := callRPC(port, "getblockcount", "[]")
	if err != nil {
		return 0, err
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, err
	}
	return n, nil
}

func getBlockHash(port int, height int64) (string, error) {
	raw, err := callRPC(port, "getblockhash", fmt.Sprintf("[%d]", height))
	if err != nil {
		return "", err
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", err
	}
	return s, nil
}

func getBlockHeader(port int, hash string) (bits, difficulty string, err error) {
	raw, err := callRPC(port, "getblockheader", fmt.Sprintf("[%q]", hash))
	if err != nil {
		return "", "", err
	}
	var hdr struct {
		Bits       string      `json:"bits"`
		Difficulty json.Number `json:"difficulty"`
	}
	if err := json.Unmarshal(raw, &hdr); err != nil {
		return "", "", err
	}
	return hdr.Bits, hdr.Difficulty.String(), nil
}

func setGenerate(port int, enable bool) error {
	p := "[false]"
	if enable {
		p = "[true, -1]"
	}
	_, err := callRPC(port, "setgenerate", p)
	return err
}

// spendable lists the mining key's unspent outputs via cairn-anchor and counts
// how many lines carry a " CRN " amount.
func spendable(anchorBin, keyPath string, port int) (count int, first3 []string) {
	cmd := exec.Command(anchorBin, "utxos",
		"-key", keyPath, "-net", "cairntest",
		"-rpc", fmt.Sprintf("127.0.0.1:%d", port),
		"-user", rpcUser, "-pass", rpcPass)
	out, err := cmd.Output()
	if err != nil {
		return 0, nil
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if !strings.Contains(line, " CRN ") {
			continue
		}
		count++
		if len(first3) < 3 {
			first3 = append(first3, line)
		}
	}
	return count, first3
}

func runLocal(target, timeout int, keep bool) error {
	src, err := findSrc()
	if err != nil {
		return err
	}
	bin := filepath.Join(src, ".bin")
	dev := filepath.Join(src, ".dev", "devnet")
	minerData := filepath.Join(dev, "miner")
	peerData := filepath.Join(dev, "peer")
	keyPath := filepath.Join(dev, "key.json")
	minerLog := filepath.Join(dev, "miner.log")
	peerLog := filepath.Join(dev, "peer.log")
	nodeBin := filepath.Join(bin, "cairn"+exeSuffix())
	anchorBin := filepath.Join(bin, "cairn-anchor"+exeSuffix())

	say("building")
	if err := buildNodes(src, bin); err != nil {
		return err
	}

	if err := killNodes(); err != nil {
		return err
	}
	if err := os.MkdirAll(dev, 0o755); err != nil {
		return err
	}
	if err := os.RemoveAll(minerData); err != nil {
		return err
	}
	if err := os.RemoveAll(peerData); err != nil {
		return err
	}

	// The key outlives the chain: a fresh chain is worthless, but the seed is
	// the one thing not worth regenerating on every run. keygen prints the
	// network, address and key file, so let them through to the caller.
	if _, err := os.Stat(keyPath); os.IsNotExist(err) {
		cmd := exec.Command(anchorBin, "keygen", "-out", keyPath, "-net", "cairntest")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("keygen: %w", err)
		}
	}
	addr, err := readAddress(keyPath)
	if err != nil {
		return err
	}
	say("mining address " + addr)

	say("starting the miner")
	miner, err := startNode(nodeBin, minerData, minerListen,
		fmt.Sprintf("127.0.0.1:%d", minerRPC), addr, "", minerLog)
	if err != nil {
		return err
	}
	say("starting the peer, which is what lets the miner work")
	peer, err := startNode(nodeBin, peerData, peerListen,
		fmt.Sprintf("127.0.0.1:%d", peerRPC), "", minerListen, peerLog)
	if err != nil {
		return err
	}

	cleanup := func() {
		if keep {
			say(fmt.Sprintf("leaving both nodes up (miner rpc 127.0.0.1:%d)", minerRPC))
			return
		}
		if miner != nil {
			miner.Process.Kill()
		}
		if peer != nil {
			peer.Process.Kill()
		}
		killNodes()
	}
	defer cleanup()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		cleanup()
		os.Exit(0)
	}()

	deadline := time.Now().Add(time.Duration(timeout) * time.Second)
	for {
		if _, err := getBlockCount(minerRPC); err == nil {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the miner node never answered on 127.0.0.1:%d; see %s", minerRPC, minerLog)
		}
		time.Sleep(300 * time.Millisecond)
	}

	genesis, err := getBlockHash(minerRPC, 0)
	if err != nil {
		return err
	}
	say("genesis " + genesis)
	if err := setGenerate(minerRPC, true); err != nil {
		return err
	}

	say(fmt.Sprintf("mining to height %d", target))
	for {
		h, err := getBlockCount(minerRPC)
		if err == nil && h >= int64(target) {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("stalled at height %d; see %s", h, minerLog)
		}
		time.Sleep(500 * time.Millisecond)
	}

	if err := setGenerate(minerRPC, false); err != nil {
		return err
	}

	// Stop mining before reading so the numbers below describe one chain state.
	// Blocks the miner had already submitted keep landing for a moment after
	// the stop, so the height is read again once the two nodes agree rather
	// than reused from the loop above.
	var height int64
	for i := 0; i < 30; i++ {
		a, errA := getBlockCount(minerRPC)
		b, errB := getBlockCount(peerRPC)
		if errA == nil {
			height = a
			if errB == nil && a == b {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if height == 0 {
		height, _ = getBlockCount(minerRPC)
	}

	best, err := getBlockHash(minerRPC, height)
	if err != nil {
		return err
	}

	say("")
	say(fmt.Sprintf("height    %d", height))
	say("best      " + best)
	for _, h := range []int64{1, height} {
		hh, err := getBlockHash(minerRPC, h)
		if err != nil {
			return err
		}
		bits, diff, err := getBlockHeader(minerRPC, hh)
		if err != nil {
			return err
		}
		say(fmt.Sprintf("block %d  bits %s  difficulty %s", h, bits, diff))
	}

	say("")
	count, first3 := spendable(anchorBin, keyPath, minerRPC)
	say(fmt.Sprintf("spendable outputs for the mining address: %d", count))
	for _, l := range first3 {
		say(l)
	}
	if count > 3 {
		say(fmt.Sprintf("  ... %d more; run cairn-anchor utxos for the list", count-3))
	}

	say("")
	ph, err := getBlockCount(peerRPC)
	if err != nil {
		return err
	}
	say(fmt.Sprintf("peer height %d (should match the miner)", ph))
	say("logs " + minerLog + " " + peerLog)
	return nil
}
