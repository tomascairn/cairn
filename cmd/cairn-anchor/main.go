// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/btcsuite/btcd/cmd/internal/amount"
	"github.com/btcsuite/btcd/cmd/internal/cairnnode"
	"github.com/btcsuite/btcd/cmd/internal/merkle"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/btcsuite/btcd/blockchain"
	"github.com/btcsuite/btcd/btcutil/v2"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/chainhash/v2"
	"github.com/btcsuite/btcd/cmd/internal/cairnwallet"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/btcsuite/btcd/wire/v2"
)

const (
	opReturnPrefix = "CAIRN" // magic so the commitment is identifiable on chain
	opReturnVer    = 1
	feePebbles     = 10_000 // 0.0001 CRN, about fifty times the relay minimum for a commitment
)

type keyFile struct {
	Seed      string `json:"seed"`
	Address   string `json:"address"`
	Network   string `json:"network"`
	NextIndex uint32 `json:"next_index"`
}

type fileEntry struct {
	Name   string   `json:"name"`
	SHA256 string   `json:"sha256"`
	Index  int      `json:"index"`
	Proof  []string `json:"proof"`
}

type receipt struct {
	Version     int         `json:"version"`
	Network     string      `json:"network"`
	MerkleRoot  string      `json:"merkle_root"`
	Files       []fileEntry `json:"files"`
	TxID        string      `json:"txid"`
	BlockHeight int32       `json:"block_height"`
	BlockHash   string      `json:"block_hash"`
	OPReturn    string      `json:"op_return"`
	CreatedUnix int64       `json:"created_unix"`

	// TxHex is the transaction itself. Without it a receipt could name any
	// transaction in the block and claim a commitment that transaction does not
	// carry; the bytes hash to the txid, and the txid folds to the block root.
	TxHex string `json:"tx_hex"`

	// TxIndex and TxProof let a reader walk from the txid to the block's merkle
	// root without asking a node anything. BlockMerkleRoot is what the proof
	// must fold to, and it is also in the header the reader checks.
	TxIndex         int      `json:"tx_index"`
	TxProof         []string `json:"tx_proof"`
	BlockMerkleRoot string   `json:"block_merkle_root"`

	// Pending marks a receipt written right after the broadcast, before the
	// transaction reached a block. Everything except the block proof is
	// already known at that point, and a reader must not mistake it for a
	// finished one.
	Pending bool `json:"pending,omitempty"`
}

// rpcFor fills in the RPC port that belongs to the network a command works on,
// so that -net cairn reaches the live node without also naming a port. btcd
// puts the RPC listener one above the peer listener.
func rpcFor(host string, params *chaincfg.Params) string {
	if host != "" {
		return host
	}
	port, err := strconv.Atoi(params.DefaultPort)
	if err != nil {
		return host
	}
	return fmt.Sprintf("127.0.0.1:%d", port+1)
}

func netParams(name string) *chaincfg.Params {
	switch name {
	case "cairntest":
		return &chaincfg.CairnTestParams
	case "cairn":
		return &chaincfg.CairnParams
	default:
		fmt.Fprintf(os.Stderr, "unknown network %q (use cairn or cairntest)\n", name)
		os.Exit(2)
		return nil
	}
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "keygen":
		cmdKeygen(os.Args[2:])
	case "utxos":
		cmdUtxos(os.Args[2:])
	case "anchor":
		cmdAnchor(os.Args[2:])
	case "send":
		cmdSend(os.Args[2:])
	case "receipt":
		cmdReceipt(os.Args[2:])
	case "scan":
		cmdScan(os.Args[2:])
	case "verify":
		cmdVerify(os.Args[2:])
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `cairn-anchor - commit files to the Cairn chain

  keygen  -out key.json [-net cairn]
  utxos   -key key.json [-net cairn] [-rpc host] [-user u] [-pass p]
  scan    -key key.json [-net cairn] [-from N] [-count N] [-set-next]
          [-rpc host] [-user u] [-pass p]
  anchor  -key key.json -out receipt.json -file a.txt [-file b.txt] ...
          [-net cairn] [-rpc host] [-user u] [-pass p]
  send    -key key.json -to <address> -amount 1.5 [-fee 0.0001] [-nowait]
          [-net cairn] [-rpc host] [-user u] [-pass p]
  receipt -txid <id> -out receipt.json -file a.txt [-file b.txt] ...
          [-net cairn] [-rpc host] [-user u] [-pass p] [-maxscan 2000]
  verify  -receipt receipt.json -file a.txt [-rpc host] [-user u] [-pass p]

Every command works on the live chain. Pass -net cairntest for the
development chain. The RPC address follows the network: port 21002 for
cairn, 21102 for cairntest.
`)
	os.Exit(2)
}

// ------------------------------------------------------------------ keygen

func cmdKeygen(args []string) {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	out := fs.String("out", "key.json", "where to write the key file")
	netName := fs.String("net", "cairn", "network")
	fs.Parse(args)

	params := netParams(*netName)
	seed := make([]byte, 32)
	if _, err := rand.Read(seed); err != nil {
		fatal(err)
	}
	key, err := cairnwallet.FromSeed(seed)
	if err != nil {
		fatal(err)
	}
	addr, err := key.Address(params.Bech32HRPSegwit)
	if err != nil {
		fatal(err)
	}
	kf := keyFile{
		Seed:      hex.EncodeToString(seed),
		Address:   addr,
		Network:   params.Name,
		NextIndex: 1,
	}
	writeJSON(*out, kf)
	fmt.Printf("network  %s\naddress  %s\nkey file %s\n", kf.Network, kf.Address, *out)
}

// loadKeyFile reads the key file without deriving anything.
func loadKeyFile(path string) (keyFile, error) {
	var kf keyFile
	raw, err := os.ReadFile(path)
	if err != nil {
		return kf, err
	}
	err = json.Unmarshal(raw, &kf)
	return kf, err
}

func loadKey(path string, params *chaincfg.Params) (*cairnwallet.Key, []byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	var kf keyFile
	if err := json.Unmarshal(raw, &kf); err != nil {
		return nil, nil, err
	}
	seed, err := hex.DecodeString(kf.Seed)
	if err != nil {
		return nil, nil, err
	}
	key, err := cairnwallet.FromSeed(seed)
	if err != nil {
		return nil, nil, err
	}
	script, err := key.Script()
	if err != nil {
		return nil, nil, err
	}
	return key, script, nil
}

// ownedScripts maps every output script this wallet can spend, as lowercase hex,
// to the key index that owns it. The lookahead lets it see coins paid to a fresh
// index that the wallet has not used yet.
func ownedScripts(path string, params *chaincfg.Params,
	lookahead uint32) (map[string]uint32, error) {

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var kf keyFile
	if err := json.Unmarshal(raw, &kf); err != nil {
		return nil, err
	}
	seed, err := hex.DecodeString(kf.Seed)
	if err != nil {
		return nil, err
	}

	return scriptsInRange(seed, 0, kf.NextIndex+lookahead), nil
}

// defaultGap is how far past the next unused index the tool looks. Twenty is the
// BIP-44 convention: a wallet that receives a payment beyond this would not see
// it, so scan exists for the case where that has already happened.
const defaultGap = 20

// scriptsInRange derives count indexes starting at from and returns their
// scripts, keyed by hex, with the index as the value.
func scriptsInRange(seed []byte, from, count uint32) map[string]uint32 {
	out := make(map[string]uint32, count)
	for i := from; i < from+count; i++ {
		key, err := cairnwallet.Derive(seed, i)
		if err != nil {
			continue
		}
		script, err := key.Script()
		if err != nil {
			continue
		}
		out[hexEncode(script)] = i
	}
	return out
}

// ------------------------------------------------------------------- utxos

// cmdUtxos prints spendable outputs for the key, which is what an anchor needs.
func cmdUtxos(args []string) {
	fs := flag.NewFlagSet("utxos", flag.ExitOnError)
	keyPath := fs.String("key", "key.json", "key file")
	netName := fs.String("net", "cairn", "network")
	rpcHost := fs.String("rpc", "", "rpc address (default: the port for -net)")
	rpcUser := fs.String("user", "u", "rpc user")
	rpcPass := fs.String("pass", "p", "rpc password")
	gap := fs.Uint("gap", defaultGap,
		"indexes to look past the next unused one")
	fs.Parse(args)

	params := netParams(*netName)
	*rpcHost = rpcFor(*rpcHost, params)
	_, _, err := loadKey(*keyPath, params)
	if err != nil {
		fatal(err)
	}
	owned, err := ownedScripts(*keyPath, params, uint32(*gap))
	if err != nil {
		fatal(err)
	}
	c := newRPC(*rpcHost, *rpcUser, *rpcPass)
	height, err := c.BlockCount()
	if err != nil {
		fatal(err)
	}
	coins, err := cairnnode.FindSpendable(c, owned, params, height, 0)
	if err != nil {
		fatal(err)
	}
	if len(coins) == 0 {
		fmt.Printf("no spendable output (chain height %d, coinbase maturity %d)\n",
			height, params.CoinbaseMaturity)
		return
	}
	for _, u := range coins {
		fmt.Printf("%s:%d  index %d  %.8f CRN  from block %d\n",
			u.TxID, u.Vout, u.Index,
			btcutil.Amount(u.Value).ToBTC(), u.Height)
	}
}

// ---------------------------------------------------------------- op return

// commitmentPayload builds OP_RETURN data: "CAIRN" | version | merkle root.
func commitmentPayload(root []byte) []byte {
	out := make([]byte, 0, len(opReturnPrefix)+1+len(root))
	out = append(out, []byte(opReturnPrefix)...)
	out = append(out, opReturnVer)
	out = append(out, root...)
	return out
}

// ------------------------------------------------------------------ anchor

type utxo struct {
	Index  uint32
	TxID   string
	Vout   uint32
	Value  int64
	Height int32
}

func cmdAnchor(args []string) {
	fs := flag.NewFlagSet("anchor", flag.ExitOnError)
	keyPath := fs.String("key", "key.json", "key file")
	outPath := fs.String("out", "receipt.json", "receipt file")
	netName := fs.String("net", "cairn", "network")
	rpcHost := fs.String("rpc", "", "rpc address (default: the port for -net)")
	rpcUser := fs.String("user", "u", "rpc user")
	rpcPass := fs.String("pass", "p", "rpc password")
	gap := fs.Uint("gap", defaultGap,
		"indexes to look past the next unused one")
	var files multiFlag
	fs.Var(&files, "file", "file to anchor (repeatable)")
	fs.Parse(args)

	if len(files) == 0 {
		fatal(fmt.Errorf("at least one -file is required"))
	}
	params := netParams(*netName)
	*rpcHost = rpcFor(*rpcHost, params)
	if _, _, err := loadKey(*keyPath, params); err != nil {
		fatal(err)
	}

	// Leaves, sorted by name so a batch is order-independent.
	sort.Strings(files)
	leaves := make([][]byte, len(files))
	for i, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			fatal(err)
		}
		leaves[i] = merkle.LeafHash(data)
	}
	root := merkle.Root(leaves)

	c := newRPC(*rpcHost, *rpcUser, *rpcPass)
	height, err := c.BlockCount()
	if err != nil {
		fatal(err)
	}

	// Every output the wallet owns, by index. The spend picks the largest; the
	// change goes to an index that has not been used, so spending one output
	// does not publish the keys of any other.
	kf, err := loadKeyFile(*keyPath)
	if err != nil {
		fatal(err)
	}
	seed, err := hex.DecodeString(kf.Seed)
	if err != nil {
		fatal(err)
	}
	owned, err := ownedScripts(*keyPath, params, uint32(*gap))
	if err != nil {
		fatal(err)
	}
	coins, err := findSpendable(c, owned, params, height)
	if err != nil {
		fatal(err)
	}
	if len(coins) == 0 {
		fatal(fmt.Errorf("no spendable output for this key; mine and wait %d confirmations",
			params.CoinbaseMaturity))
	}
	pick := coins[0]

	spendKey, err := cairnwallet.Derive(seed, pick.Index)
	if err != nil {
		fatal(err)
	}
	reserved := kf.NextIndex
	changeKey, err := cairnwallet.Derive(seed, reserved)
	if err != nil {
		fatal(err)
	}

	// Reserve the index before broadcasting. If the process dies after the
	// transaction is in the mempool but before the receipt is written, the next
	// run must not pay change to the same program again: that would publish the
	// same keys twice and link the two anchors. A crash costs one index.
	kf.NextIndex = reserved + 1
	writeJSON(*keyPath, kf)

	tx := wire.NewMsgTx(2)
	prevHash, _ := hexToHash(pick.TxID)
	tx.AddTxIn(&wire.TxIn{
		PreviousOutPoint: wire.OutPoint{Hash: prevHash, Index: pick.Vout},
		Sequence:         wire.MaxTxInSequenceNum,
	})
	payload := commitmentPayload(root)
	if len(payload) > 80 {
		fatal(fmt.Errorf("commitment payload is %d bytes, above the 80 byte relay limit", len(payload)))
	}
	nullData, err := txscript.NullDataScript(payload)
	if err != nil {
		fatal(err)
	}

	spendScript, err := spendKey.Script()
	if err != nil {
		fatal(err)
	}
	pkScript := spendScript
	changeScript, err := changeKey.Script()
	if err != nil {
		fatal(err)
	}
	change := pick.Value - feePebbles
	if change <= 0 {
		fatal(fmt.Errorf("output %s:%d is too small to pay the fee", pick.TxID, pick.Vout))
	}
	tx.AddTxOut(wire.NewTxOut(change, changeScript))
	tx.AddTxOut(wire.NewTxOut(0, nullData))

	// Sign with both schemes.
	if err := cairnwallet.SignHybrid(tx, 0, pkScript, pick.Value, spendKey); err != nil {
		fatal(err)
	}
	if err := cairnwallet.Verify(tx, 0, pkScript, pick.Value); err != nil {
		fatal(fmt.Errorf("signed transaction failed verification: %w", err))
	}

	var buf bytes.Buffer
	if err := tx.Serialize(&buf); err != nil {
		fatal(err)
	}
	txid, err := c.SendRawTransaction(buf.Bytes())
	if err != nil {
		// Nothing was accepted, so the index is free again.
		kf.NextIndex = reserved
		writeJSON(*keyPath, kf)
		fatal(err)
	}
	// Write what is already known before waiting. A process that dies between
	// the broadcast and the block would otherwise leave a spent output and no
	// receipt, and the transaction cannot be rebuilt after the fact.
	r := receipt{TxID: txid, TxHex: hexEncode(buf.Bytes()), Pending: true}
	fillCommitment(&r, params, files, leaves, root, payload)
	writeJSON(*outPath, r)
	fmt.Printf("broadcast %s\nreceipt %s (pending)\n", txid, *outPath)

	blockHash, minedAt, err := waitForTx(c, txid, height)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n%s is a pending receipt for a transaction that is "+
			"still broadcast and valid; rebuild it once it is mined with\n"+
			"  cairn-anchor receipt -txid %s -out %s -file ...\n",
			err, *outPath, txid, *outPath)
		os.Exit(1)
	}

	txIndex, txProof, blockRoot, err := txProofFor(c, blockHash, txid)
	if err != nil {
		fatal(err)
	}
	fillBlock(&r, blockHash, minedAt, txIndex, txProof, blockRoot)
	writeJSON(*outPath, r)

	// The index was reserved before the broadcast, so the next anchor already
	// moves on from it. Only the label is left to update.
	kf.Address, err = changeKey.Address(params.Bech32HRPSegwit)
	if err != nil {
		fatal(err)
	}
	writeJSON(*keyPath, kf)

	fmt.Printf("anchored %d file(s) in block %d\nreceipt %s\nnext index %d\n",
		len(files), minedAt, *outPath, kf.NextIndex)
}

// -------------------------------------------------------------------- send

// cmdSend pays one address from the key's spendable outputs: one output of the
// exact amount, change to the next unused key index, and one hybrid signature
// per input. It takes as many outputs as the amount needs, largest first.
func cmdSend(args []string) {
	fs := flag.NewFlagSet("send", flag.ExitOnError)
	keyPath := fs.String("key", "key.json", "key file")
	to := fs.String("to", "", "destination address")
	amountText := fs.String("amount", "", "amount in CRN, e.g. 1.5")
	feeText := fs.String("fee", "0.0001", "fee in CRN")
	netName := fs.String("net", "cairn", "network")
	rpcHost := fs.String("rpc", "", "rpc address (default: the port for -net)")
	rpcUser := fs.String("user", "u", "rpc user")
	rpcPass := fs.String("pass", "p", "rpc password")
	gap := fs.Uint("gap", defaultGap,
		"indexes to look past the next unused one")
	fromHeight := fs.Int("from", 0, "lowest block height to scan (0 = all)")
	dryRun := fs.Bool("dry", false, "print the transaction without sending it")
	nowait := fs.Bool("nowait", false, "return after the broadcast")
	fs.Parse(args)

	if *to == "" || *amountText == "" {
		fatal(fmt.Errorf("-to and -amount are required"))
	}
	value, err := amount.Parse(*amountText)
	if err != nil {
		fatal(fmt.Errorf("amount: %w", err))
	}
	if value <= 0 {
		fatal(fmt.Errorf("amount must be positive"))
	}
	fee, err := amount.Parse(*feeText)
	if err != nil {
		fatal(fmt.Errorf("fee: %w", err))
	}
	if fee < 0 {
		fatal(fmt.Errorf("fee must not be negative"))
	}
	params := netParams(*netName)
	*rpcHost = rpcFor(*rpcHost, params)
	// Decode the destination before anything is spent, so an address for
	// another network is refused rather than turning into a burn.
	if _, err := txscript.PayToHybridAddressScript(*to, params.Bech32HRPSegwit); err != nil {
		fatal(err)
	}
	destScript, err := txscript.PayToHybridAddressScript(*to, params.Bech32HRPSegwit)
	if err != nil {
		fatal(err)
	}

	kf, err := loadKeyFile(*keyPath)
	if err != nil {
		fatal(err)
	}
	seed, err := hex.DecodeString(kf.Seed)
	if err != nil {
		fatal(err)
	}
	owned, err := ownedScripts(*keyPath, params, uint32(*gap))
	if err != nil {
		fatal(err)
	}
	c := newRPC(*rpcHost, *rpcUser, *rpcPass)
	height, err := c.BlockCount()
	if err != nil {
		fatal(err)
	}
	coins, err := cairnnode.FindSpendable(c, owned, params, height, int32(*fromHeight))
	if err != nil {
		fatal(err)
	}
	if len(coins) == 0 {
		fatal(fmt.Errorf("no spendable output for this key at height %d", height))
	}

	need := value + fee
	var picked []cairnnode.Utxo
	var total int64
	for _, u := range coins {
		picked = append(picked, u)
		total += u.Value
		if total >= need {
			break
		}
	}
	if total < need {
		fatal(fmt.Errorf("insufficient funds: have %s CRN, need %s CRN",
			amount.Format(total), amount.Format(need)))
	}
	change := total - need

	tx := wire.NewMsgTx(2)
	for _, u := range picked {
		prevHash, err := hexToHash(u.TxID)
		if err != nil {
			fatal(err)
		}
		tx.AddTxIn(&wire.TxIn{
			PreviousOutPoint: wire.OutPoint{Hash: prevHash, Index: u.Vout},
			Sequence:         wire.MaxTxInSequenceNum,
		})
	}
	tx.AddTxOut(wire.NewTxOut(value, destScript))

	var changeKey *cairnwallet.Key
	changeIndex := kf.NextIndex
	if change > 0 {
		changeKey, err = cairnwallet.Derive(seed, changeIndex)
		if err != nil {
			fatal(err)
		}
		changeScript, err := changeKey.Script()
		if err != nil {
			fatal(err)
		}
		tx.AddTxOut(wire.NewTxOut(change, changeScript))
	}

	for i, u := range picked {
		key, err := cairnwallet.Derive(seed, u.Index)
		if err != nil {
			fatal(err)
		}
		spendScript, err := key.Script()
		if err != nil {
			fatal(err)
		}
		if err := cairnwallet.SignHybrid(tx, i, spendScript, u.Value, key); err != nil {
			fatal(err)
		}
		if err := cairnwallet.Verify(tx, i, spendScript, u.Value); err != nil {
			fatal(fmt.Errorf("signed input %d failed verification: %w", i, err))
		}
	}

	var buf bytes.Buffer
	if err := tx.Serialize(&buf); err != nil {
		fatal(err)
	}

	if *dryRun {
		fmt.Printf("dry run: %d input(s), %d output(s), %d bytes, height %d\n",
			len(picked), len(tx.TxOut), len(buf.Bytes()), height)
		for _, u := range picked {
			fmt.Printf("  in   %s:%d  %s CRN  (index %d)\n",
				u.TxID, u.Vout, amount.Format(u.Value), u.Index)
		}
		fmt.Printf("  out  %s  %s CRN\n", *to, amount.Format(value))
		if change > 0 {
			fmt.Printf("  chg  index %d  %s CRN\n", changeIndex, amount.Format(change))
		}
		fmt.Printf("  hex  %x\n", buf.Bytes())
		return
	}

	// Reserve the change index before broadcasting, the same way anchor does:
	// a crash after the broadcast must not reuse the program.
	if change > 0 {
		kf.NextIndex = changeIndex + 1
		writeJSON(*keyPath, kf)
	}

	txid, err := c.SendRawTransaction(buf.Bytes())
	if err != nil {
		if change > 0 {
			kf.NextIndex = changeIndex
			writeJSON(*keyPath, kf)
		}
		fatal(err)
	}
	fmt.Printf("broadcast %s\n", txid)
	fmt.Printf("  paid %s CRN to %s\n", amount.Format(value), *to)
	if change > 0 {
		fmt.Printf("  change %s CRN to index %d\n", amount.Format(change), changeIndex)
	}
	if *nowait {
		return
	}

	_, minedAt, err := waitForTx(c, txid, height)
	if err != nil {
		fatal(err)
	}
	if change > 0 && changeKey != nil {
		kf.Address, err = changeKey.Address(params.Bech32HRPSegwit)
		if err != nil {
			fatal(err)
		}
		writeJSON(*keyPath, kf)
	}
	fmt.Printf("mined in block %d\n", minedAt)
}

// ---------------------------------------------------------------- receipt

// fillCommitment sets everything a receipt can know before the transaction is
// mined: the network, the file commitments and the root they fold to.
func fillCommitment(r *receipt, params *chaincfg.Params, files []string,
	leaves [][]byte, root, payload []byte) {

	r.Version = 1
	r.Network = params.Name
	r.MerkleRoot = hexEncode(root)
	r.OPReturn = hexEncode(payload)
	r.CreatedUnix = time.Now().Unix()
	for i, name := range files {
		proof, err := merkle.Proof(leaves, i)
		if err != nil {
			fatal(err)
		}
		enc := make([]string, len(proof))
		for j, p := range proof {
			if p != nil {
				enc[j] = hexEncode(p)
			}
		}
		r.Files = append(r.Files, fileEntry{
			Name:   filepath.Base(name),
			SHA256: hexEncode(leaves[i]),
			Index:  i,
			Proof:  enc,
		})
	}
}

// fillBlock adds the part that only exists once the transaction is in a block.
func fillBlock(r *receipt, blockHash string, height int32, txIndex int,
	txProof [][]byte, blockRoot []byte) {

	r.BlockHash = blockHash
	r.BlockHeight = height
	r.TxIndex = txIndex
	enc := make([]string, len(txProof))
	for i, p := range txProof {
		if p != nil {
			enc[i] = hexEncode(p)
		}
	}
	r.TxProof = enc
	r.BlockMerkleRoot = hexEncode(blockRoot)
	r.Pending = false
}

// cmdReceipt rebuilds a receipt for a transaction that is already in a block.
// anchor writes a pending receipt before it waits; this is how that one gets
// finished, and how a receipt that was never written gets recovered.
func cmdReceipt(args []string) {
	fs := flag.NewFlagSet("receipt", flag.ExitOnError)
	txid := fs.String("txid", "", "transaction id that is already in a block")
	outPath := fs.String("out", "receipt.json", "receipt file")
	netName := fs.String("net", "cairn", "network")
	rpcHost := fs.String("rpc", "", "rpc address (default: the port for -net)")
	rpcUser := fs.String("user", "u", "rpc user")
	rpcPass := fs.String("pass", "p", "rpc password")
	maxScan := fs.Int("maxscan", 2000, "blocks to search back from the tip")
	var files multiFlag
	fs.Var(&files, "file", "file that was anchored (repeatable)")
	fs.Parse(args)

	if *txid == "" || len(files) == 0 {
		fatal(fmt.Errorf("receipt needs -txid and at least one -file"))
	}
	params := netParams(*netName)
	*rpcHost = rpcFor(*rpcHost, params)

	// The same order and the same leaves anchor used, so the root matches.
	sort.Strings(files)
	leaves := make([][]byte, len(files))
	for i, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			fatal(err)
		}
		leaves[i] = merkle.LeafHash(data)
	}
	root := merkle.Root(leaves)
	payload := commitmentPayload(root)

	c := newRPC(*rpcHost, *rpcUser, *rpcPass)
	blockHash, height, txHex, err := findTx(c, *txid, int32(*maxScan))
	if err != nil {
		fatal(err)
	}

	// Refuse to describe a transaction that does not commit to these files.
	// Otherwise the receipt would fold real files to a root the chain never
	// carries, and each later check would pass on the wrong transaction.
	if !blockCarriesPayload(c, blockHash, *txid, payload) {
		fatal(fmt.Errorf("transaction %s does not carry the commitment for these "+
			"files; one of them differs from what was anchored", *txid))
	}

	r := receipt{TxID: *txid, TxHex: txHex}
	fillCommitment(&r, params, files, leaves, root, payload)
	txIndex, txProof, blockRoot, err := txProofFor(c, blockHash, *txid)
	if err != nil {
		fatal(err)
	}
	fillBlock(&r, blockHash, height, txIndex, txProof, blockRoot)
	writeJSON(*outPath, r)
	fmt.Printf("receipt %s\nblock %d %s\n", *outPath, height, blockHash)
}

// findTx walks back from the tip for a transaction, returning the block that
// holds it, its height, and the transaction's serialized bytes.
func findTx(c *rpcClient, txid string, maxScan int32) (string, int32, string, error) {
	tip, err := c.BlockCount()
	if err != nil {
		return "", 0, "", err
	}
	low := tip - maxScan
	if low < 0 {
		low = 0
	}
	for h := tip; h >= low; h-- {
		hash, err := c.BlockHash(h)
		if err != nil {
			return "", 0, "", err
		}
		blk, err := c.BlockVerbose(hash)
		if err != nil {
			return "", 0, "", err
		}
		for _, tx := range blk.Txs() {
			if tx.Txid == txid {
				return hash, h, tx.Hex, nil
			}
		}
	}
	return "", 0, "", fmt.Errorf("transaction %s is not in the last %d blocks; "+
		"raise -maxscan", txid, maxScan)
}

// blockCarriesPayload reports whether txid inside blockHash has an output whose
// script is exactly the commitment for payload.
func blockCarriesPayload(c *rpcClient, blockHash, txid string, payload []byte) bool {
	blk, err := c.BlockVerbose(blockHash)
	if err != nil {
		return false
	}
	want := expectedOpReturnScript(payload)
	for _, tx := range blk.Txs() {
		if tx.Txid != txid {
			continue
		}
		for _, out := range tx.Vout {
			if strings.EqualFold(out.ScriptPubKey.Hex, want) {
				return true
			}
		}
	}
	return false
}

// ------------------------------------------------------------------ verify

// cmdVerify checks a receipt without trusting the tool that produced it, the
// node that served it, or this repository.
//
// Three links have to hold, and each is checked separately:
//
//	file   -> commitment root   (the receipt's own merkle proofs)
//	txid   -> block merkle root (the receipt's tx proof)
//	header -> that block        (the header's own merkle root and hash)
//
// The middle link is what makes the receipt portable: given a block header from
// any source a reader trusts, the whole chain of evidence checks offline. Without
// a header the first two links still prove the receipt is internally consistent,
// which is not the same as proving the commitment is in the chain, so the command
// says so and fails.
// ---------------------------------------------------------------- recovery

// cmdScan walks a range of indexes and reports which of them hold coins, which
// is what recovery from a seed needs. The commitment tool only looks a gap past
// the index it is on; a payment that arrives further out is invisible to it
// until this finds it.
func cmdScan(args []string) {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	keyPath := fs.String("key", "key.json", "key file")
	netName := fs.String("net", "cairn", "network")
	rpcHost := fs.String("rpc", "", "rpc address (default: the port for -net)")
	rpcUser := fs.String("user", "u", "rpc user")
	rpcPass := fs.String("pass", "p", "rpc password")
	from := fs.Uint("from", 0, "first index to look at")
	count := fs.Uint("count", 100, "how many indexes to look at")
	setNext := fs.Bool("set-next", false,
		"write next_index = highest index seen plus one back to the key file")
	fs.Parse(args)

	params := netParams(*netName)
	*rpcHost = rpcFor(*rpcHost, params)
	_, _, err := loadKey(*keyPath, params)
	if err != nil {
		fatal(err)
	}
	raw, err := os.ReadFile(*keyPath)
	if err != nil {
		fatal(err)
	}
	var kf keyFile
	if err := json.Unmarshal(raw, &kf); err != nil {
		fatal(err)
	}
	seed, err := hex.DecodeString(kf.Seed)
	if err != nil {
		fatal(err)
	}

	owned := scriptsInRange(seed, uint32(*from), uint32(*count))
	c := newRPC(*rpcHost, *rpcUser, *rpcPass)
	height, err := c.BlockCount()
	if err != nil {
		fatal(err)
	}
	coins, err := cairnnode.FindSpendable(c, owned, params, height, 0)
	if err != nil {
		fatal(err)
	}
	if len(coins) == 0 {
		fmt.Printf("no output in indexes %d to %d (chain height %d)\n",
			*from, *from+*count-1, height)
		return
	}

	var total int64
	highest := uint32(0)
	for _, u := range coins {
		fmt.Printf("index %-4d %s:%d  %.8f CRN  from block %d\n",
			u.Index, u.TxID, u.Vout, btcutil.Amount(u.Value).ToBTC(), u.Height)
		total += u.Value
		if u.Index > highest {
			highest = u.Index
		}
	}
	fmt.Printf("%d outputs, %.8f CRN in total; highest index %d\n",
		len(coins), btcutil.Amount(total).ToBTC(), highest)

	if *setNext {
		if highest+1 <= kf.NextIndex {
			fmt.Printf("next_index stays at %d\n", kf.NextIndex)
			return
		}
		kf.NextIndex = highest + 1
		writeJSON(*keyPath, kf)
		fmt.Printf("next_index %d -> %d, written to %s\n",
			highest, kf.NextIndex, *keyPath)
	}
}

func cmdVerify(args []string) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	receiptPath := fs.String("receipt", "receipt.json", "receipt file")
	headerHex := fs.String("header", "",
		"80-byte block header in hex; checks the commitment against the block")
	rpcHost := fs.String("rpc", "", "optional rpc address to fetch the header")
	rpcUser := fs.String("user", "u", "rpc user")
	rpcPass := fs.String("pass", "p", "rpc password")
	var files multiFlag
	fs.Var(&files, "file", "file to verify (repeatable)")
	_ = fs.Parse(args)

	raw, err := os.ReadFile(*receiptPath)
	if err != nil {
		fatal(err)
	}
	var r receipt
	if err := json.Unmarshal(raw, &r); err != nil {
		fatal(err)
	}
	if r.Pending {
		fatal(fmt.Errorf("receipt is pending: %s was broadcast but is not in a block "+
			"yet; finish it with \"cairn-anchor receipt -txid %s -out %s -file ...\"",
			r.TxID, r.TxID, *receiptPath))
	}
	root, err := hexDecode(r.MerkleRoot)
	if err != nil {
		fatal(err)
	}
	if len(root) != 32 {
		fatal(fmt.Errorf("receipt merkle root is %d bytes, want 32", len(root)))
	}

	ok := true

	// Link one: each file folds into the commitment root.
	byName := map[string]fileEntry{}
	for _, f := range r.Files {
		byName[f.Name] = f
	}
	for _, path := range files {
		base := filepath.Base(path)
		entry, found := byName[base]
		if !found {
			fmt.Printf("%-28s MISSING in receipt\n", base)
			ok = false
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			fatal(err)
		}
		leaf := merkle.LeafHash(data)
		proof := make([][]byte, len(entry.Proof))
		for i, p := range entry.Proof {
			if p == "" {
				proof[i] = nil
				continue
			}
			b, err := hexDecode(p)
			if err != nil {
				fatal(err)
			}
			proof[i] = b
		}
		got := merkle.Fold(leaf, entry.Index, proof)
		match := bytes.Equal(got, root)
		sumMatch := hexEncode(leaf) == entry.SHA256
		if match && sumMatch {
			fmt.Printf("%-28s OK   (%s)\n", base, short(hexEncode(leaf)))
		} else {
			fmt.Printf("%-28s FAIL (root %s, receipt %s)\n", base,
				yesno(match), yesno(sumMatch))
			ok = false
		}
	}

	// The transaction has to be the one the receipt names, and it has to carry
	// the payload. Without this step a receipt could point at any real
	// transaction in the block and claim a commitment that transaction does not
	// contain: the file would fold to a fabricated root, the fabricated payload
	// would carry that root, and the real transaction would fold to the real
	// block root, so every later check would pass.
	payload, err := hexDecode(r.OPReturn)
	if err != nil {
		fatal(err)
	}

	var tx wire.MsgTx
	if r.TxHex == "" {
		fmt.Printf("%-28s FAIL (receipt carries no transaction)\n", "transaction")
		ok = false
	} else {
		txBytes, err := hexDecode(r.TxHex)
		if err != nil {
			fatal(err)
		}
		if err := tx.BtcDecode(bytes.NewReader(txBytes), wire.ProtocolVersion,
			wire.WitnessEncoding); err != nil {

			fatal(err)
		}
		computed := tx.TxHash().String()
		if computed != r.TxID {
			fmt.Printf("%-28s FAIL (bytes hash to %s, receipt says %s)\n",
				"transaction", short(computed), short(r.TxID))
			ok = false
		} else if !carriesPayload(&tx, payload) {
			fmt.Printf("%-28s FAIL (the transaction does not carry the payload)\n",
				"transaction")
			ok = false
		} else {
			fmt.Printf("%-28s OK   (%s)\n", "transaction", short(computed))
		}
	}

	if len(payload) < 32 || !bytes.Equal(payload[len(payload)-32:], root) {
		fmt.Printf("%-28s FAIL (payload does not carry the root)\n", "op_return")
		ok = false
	} else {
		fmt.Printf("%-28s OK\n", "op_return")
	}

	// Link two: the transaction folds into the block's merkle root.
	txHash, err := chainhash.NewHashFromStr(r.TxID)
	if err != nil {
		fatal(err)
	}
	txProof := make([][]byte, len(r.TxProof))
	for i, p := range r.TxProof {
		if p == "" {
			txProof[i] = nil
			continue
		}
		b, err := hexDecode(p)
		if err != nil {
			fatal(err)
		}
		txProof[i] = b
	}
	wantBlockRoot, err := hexDecode(r.BlockMerkleRoot)
	if err != nil {
		fatal(err)
	}
	gotBlockRoot := merkle.Fold(txHash[:], r.TxIndex, txProof)
	if !bytes.Equal(gotBlockRoot, wantBlockRoot) {
		fmt.Printf("%-28s FAIL (tx proof does not fold to the block root)\n",
			"tx in block")
		ok = false
	} else {
		fmt.Printf("%-28s OK   (%s, tx %d)\n", "tx in block",
			short(hexEncode(gotBlockRoot)), r.TxIndex)
	}

	// Link three: a header commits to that merkle root.
	var header *wire.BlockHeader
	switch {
	case *headerHex != "":
		b, err := hexDecode(*headerHex)
		if err != nil {
			fatal(err)
		}
		if len(b) != 80 {
			fatal(fmt.Errorf("-header is %d bytes, want 80", len(b)))
		}
		var h wire.BlockHeader
		if err := h.Deserialize(bytes.NewReader(b)); err != nil {
			fatal(err)
		}
		header = &h

	case *rpcHost != "":
		c := newRPC(*rpcHost, *rpcUser, *rpcPass)
		hexHeader, err := c.BlockHeaderHex(r.BlockHash)
		if err != nil {
			fatal(err)
		}
		b, err := hexDecode(hexHeader)
		if err != nil {
			fatal(err)
		}
		var h wire.BlockHeader
		if err := h.Deserialize(bytes.NewReader(b)); err != nil {
			fatal(err)
		}
		header = &h
	}

	if header == nil {
		fmt.Printf("%-28s SKIPPED (pass -header or -rpc)\n", "block header")
		fmt.Println("the receipt is internally consistent; whether that block is " +
			"in the chain was not checked")
		os.Exit(1)
	}

	if !bytes.Equal(header.MerkleRoot[:], wantBlockRoot) {
		fmt.Printf("%-28s FAIL (header merkle root differs)\n", "block header")
		ok = false
	} else if hash := header.BlockHash(); r.BlockHash != "" &&
		hash.String() != r.BlockHash {

		fmt.Printf("%-28s FAIL (header hashes to %s, receipt says %s)\n",
			"block header", hash, r.BlockHash)
		ok = false
	} else {
		fmt.Printf("%-28s OK   (block %d, %s)\n", "block header",
			r.BlockHeight, header.BlockHash().String())
	}

	// The header's own work. Without this a header nobody mined passes as well as
	// one that cost a farm a week, and the receipt would say nothing about the
	// chain. This does not prove the block is in the longest chain; it proves the
	// header was mined, which is the part a verifier can check offline.
	target := blockchain.CompactToBig(header.Bits)
	hash := header.BlockHash()
	if blockchain.HashToBig(&hash).Cmp(target) > 0 {
		fmt.Printf("%-28s FAIL (hash does not meet target %x)\n",
			"proof of work", target)
		ok = false
	} else {
		fmt.Printf("%-28s OK   (bits %08x)\n", "proof of work", header.Bits)
	}

	if !ok {
		os.Exit(1)
	}
	fmt.Println("verified: the file existed in block", r.BlockHeight)
}

func yesno(b bool) string {
	if b {
		return "match"
	}
	return "mismatch"
}

func short(s string) string {
	if len(s) <= 16 {
		return s
	}
	return s[:16] + "..."
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func writeJSON(path string, v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		fatal(err)
	}
}

type multiFlag []string

func (m *multiFlag) String() string { return fmt.Sprint(*m) }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

var _ = btcutil.Amount(0)
