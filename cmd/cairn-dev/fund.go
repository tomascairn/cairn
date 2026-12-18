// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/btcsuite/btcd/blockchain"
	"github.com/btcsuite/btcd/btcutil/v2"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/chainhash/v2"
	"github.com/btcsuite/btcd/cmd/internal/amount"
	"github.com/btcsuite/btcd/cmd/internal/cairnnode"
	"github.com/btcsuite/btcd/cmd/internal/cairnwallet"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/btcsuite/btcd/wire/v2"
)

// ---------------------------------------------------------------- key files

type keyFile struct {
	Seed      string `json:"seed"`
	Address   string `json:"address"`
	Network   string `json:"network"`
	NextIndex uint32 `json:"next_index"`
}

func loadKeyFile(path string) (keyFile, error) {
	var kf keyFile
	raw, err := os.ReadFile(path)
	if err != nil {
		return kf, err
	}
	err = json.Unmarshal(raw, &kf)
	return kf, err
}

// -------------------------------------------------------------- coin pieces

// coin is one unspent output, already converted to the chain's integer unit.
type coin struct {
	TxID   string
	Vout   uint32
	Value  int64
	Script string // output script, lowercase hex
	Index  uint32 // key index that owns it
}

// payment is one address and one exact amount, both already parsed.
type payment struct {
	Address string
	Amount  int64
}

// selectCoins returns the coins to spend for a given amount, largest first.
//
// Largest first is not a fee optimisation; it is a predictability rule. The tool
// is used to set up known states, so the same balance and the same request have
// to produce the same inputs.
func selectCoins(coins []coin, need int64) ([]coin, int64, error) {
	if need <= 0 {
		return nil, 0, fmt.Errorf("nothing to pay")
	}
	ordered := make([]coin, len(coins))
	copy(ordered, coins)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Value != ordered[j].Value {
			return ordered[i].Value > ordered[j].Value
		}
		if ordered[i].TxID != ordered[j].TxID {
			return ordered[i].TxID < ordered[j].TxID
		}
		return ordered[i].Vout < ordered[j].Vout
	})

	var picked []coin
	var total int64
	for _, c := range ordered {
		picked = append(picked, c)
		total += c.Value
		if total >= need {
			return picked, total - need, nil
		}
	}
	return nil, 0, fmt.Errorf("insufficient funds: have %s CRN, need %s CRN",
		amount.Format(total), amount.Format(need))
}

// buildSpend assembles, signs and checks a transaction. It refuses to return a
// transaction the node would reject, so a payment that leaves this function has
// already been through the same verification path the chain uses.
func buildSpend(picked []coin, pays []payment, changeScript []byte,
	change int64, keys map[uint32]*cairnwallet.Key) (*wire.MsgTx, error) {

	tx := wire.NewMsgTx(2)
	for _, c := range picked {
		h, err := chainhash.NewHashFromStr(c.TxID)
		if err != nil {
			return nil, fmt.Errorf("input %s: %w", c.TxID, err)
		}
		tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(h, c.Vout), nil, nil))
	}

	for _, p := range pays {
		script, err := txscript.PayToHybridAddressScript(p.Address, currentHRP)
		if err != nil {
			return nil, fmt.Errorf("address %q: %w", p.Address, err)
		}
		tx.AddTxOut(wire.NewTxOut(p.Amount, script))
	}
	if change > 0 {
		tx.AddTxOut(wire.NewTxOut(change, changeScript))
	}

	for i, c := range picked {
		key, ok := keys[c.Index]
		if !ok {
			return nil, fmt.Errorf("no key for index %d", c.Index)
		}
		prevScript, err := hex.DecodeString(c.Script)
		if err != nil {
			return nil, err
		}
		if err := cairnwallet.SignHybrid(tx, i, prevScript, c.Value, key); err != nil {
			return nil, fmt.Errorf("signing input %d: %w", i, err)
		}
		if err := cairnwallet.Verify(tx, i, prevScript, c.Value); err != nil {
			return nil, fmt.Errorf("input %d does not verify: %w", i, err)
		}
	}
	return tx, nil
}

// --------------------------------------------------------------------- fund

// currentHRP is the bech32 prefix of the network being funded. Addresses are
// decoded against it so a cairntest address cannot be paid on cairn by mistake.
var currentHRP string

func cmdFund(args []string) {
	fs := flag.NewFlagSet("fund", flag.ExitOnError)
	keyPath := fs.String("key", "key.json", "key file")
	netName := fs.String("net", "cairntest", "network")
	rpcHost := fs.String("rpc", "127.0.0.1:21102", "rpc address")
	rpcUser := fs.String("user", "u", "rpc user")
	rpcPass := fs.String("pass", "p", "rpc password")
	feeText := fs.String("fee", "0.0001", "fee in CRN, decimal text")
	gap := fs.Int("gap", 4, "key indexes to scan past the first")
	dryRun := fs.Bool("dry-run", false, "print the transaction without sending it")
	var targets stringList
	fs.Var(&targets, "to", "address=amount in CRN, repeated once per payment")
	fs.Parse(args)

	if len(targets) == 0 {
		fatal(fmt.Errorf("fund needs at least one -to address=amount"))
	}

	params := netParams(*netName)
	currentHRP = params.Bech32HRPSegwit

	fee, err := amount.Parse(*feeText)
	if err != nil {
		fatal(fmt.Errorf("fee: %w", err))
	}

	pays := make([]payment, 0, len(targets))
	var need int64
	for _, t := range targets {
		addr, amtText, ok := strings.Cut(t, "=")
		if !ok {
			fatal(fmt.Errorf("payment %q is not address=amount", t))
		}
		amt, err := amount.Parse(amtText)
		if err != nil {
			fatal(fmt.Errorf("payment %q: %w", t, err))
		}
		if amt <= 0 {
			fatal(fmt.Errorf("payment %q is not a positive amount", t))
		}
		// Reject an address for another network before anything is spent.
		if _, err := txscript.PayToHybridAddressScript(addr, params.Bech32HRPSegwit); err != nil {
			fatal(fmt.Errorf("payment %q: %w", t, err))
		}
		pays = append(pays, payment{Address: addr, Amount: amt})
		need += amt
	}
	need += fee

	kf, err := loadKeyFile(*keyPath)
	if err != nil {
		fatal(err)
	}
	seed, err := hex.DecodeString(kf.Seed)
	if err != nil {
		fatal(fmt.Errorf("key file seed: %w", err))
	}

	keys := map[uint32]*cairnwallet.Key{}
	byScript := map[string]uint32{}
	for i := 0; i <= *gap; i++ {
		key, err := cairnwallet.Derive(seed, uint32(i))
		if err != nil {
			fatal(err)
		}
		script, err := key.Script()
		if err != nil {
			fatal(err)
		}
		keys[uint32(i)] = key
		byScript[hex.EncodeToString(script)] = uint32(i)
	}

	changeIndex := uint32(*gap) + 1
	changeKey, err := cairnwallet.Derive(seed, changeIndex)
	if err != nil {
		fatal(err)
	}
	changeScript, err := changeKey.Script()
	if err != nil {
		fatal(err)
	}
	keys[changeIndex] = changeKey

	c := cairnnode.New(*rpcHost, *rpcUser, *rpcPass)
	height, err := c.BlockCount()
	if err != nil {
		fatal(err)
	}
	spendable, err := cairnnode.FindSpendable(c, byScript, params, height, 0)
	if err != nil {
		fatal(err)
	}

	coins := make([]coin, 0, len(spendable))
	for _, u := range spendable {
		key := keys[u.Index]
		script, err := key.Script()
		if err != nil {
			fatal(err)
		}
		coins = append(coins, coin{
			TxID: u.TxID, Vout: u.Vout, Value: u.Value,
			Script: hex.EncodeToString(script), Index: u.Index,
		})
	}

	picked, change, err := selectCoins(coins, need)
	if err != nil {
		fatal(err)
	}

	tx, err := buildSpend(picked, pays, changeScript, change, keys)
	if err != nil {
		fatal(err)
	}

	var in, out int64
	var b strings.Builder
	for _, p := range picked {
		in += p.Value
		fmt.Fprintf(&b, "  in   %s:%d  %s CRN\n", p.TxID, p.Vout, amount.Format(p.Value))
	}
	for _, p := range pays {
		out += p.Amount
		fmt.Fprintf(&b, "  out  %s  %s CRN\n", p.Address, amount.Format(p.Amount))
	}
	if change > 0 {
		fmt.Fprintf(&b, "  chg  %s  %s CRN (index %d)\n",
			mustAddress(changeKey, params), amount.Format(change), changeIndex)
	}
	fmt.Fprintf(&b, "  fee  %s CRN\n", amount.Format(fee))
	fmt.Fprintf(&b, "  sums %s in, %s out, %s fee, %d vB\n",
		amount.Format(in), amount.Format(out+change), amount.Format(fee),
		(blockchain.GetTransactionWeight(btcutil.NewTx(tx))+3)/4)

	if *dryRun {
		fmt.Print(b.String())
		fmt.Printf("  hex  %x\n", rawTx(tx))
		return
	}

	txid, err := c.SendRawTransaction(rawTx(tx))
	if err != nil {
		fatal(err)
	}
	fmt.Print(b.String())
	fmt.Printf("  txid %s\n", txid)
}

func mustAddress(k *cairnwallet.Key, params *chaincfg.Params) string {
	a, err := k.Address(params.Bech32HRPSegwit)
	if err != nil {
		fatal(err)
	}
	return a
}

// stringList collects a repeated flag.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// rawTx returns the transaction as the node expects it: witness serialization,
// the same bytes the signature commits to.
func rawTx(tx *wire.MsgTx) []byte {
	var buf bytes.Buffer
	if err := tx.Serialize(&buf); err != nil {
		fatal(fmt.Errorf("serializing transaction: %w", err))
	}
	return buf.Bytes()
}
