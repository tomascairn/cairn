// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package cairnnode

import (
	"fmt"
	"sort"
	"strings"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/cmd/internal/amount"
)

// Utxo is one unspent output paying a script we own. Value is already in the
// chain's integer unit; it never passed through a float.
type Utxo struct {
	Index  uint32
	TxID   string
	Vout   uint32
	Value  int64
	Height int32
}

// FindSpendable walks recent blocks for outputs paying any of the given scripts,
// subtracting whatever a later transaction already spent, and returns them
// largest first.
//
// The node does not implement listunspent, so the walk is the only way to learn
// what a key owns without a wallet. Scanning newest first and stopping after a
// bounded number of blocks keeps it usable as the chain grows.
func FindSpendable(c *Client, scripts map[string]uint32,
	params *chaincfg.Params, tip int32) ([]Utxo, error) {

	const maxScan = 2000
	spent := map[string]bool{}
	var found []Utxo

	low := tip - maxScan
	if low < 0 {
		low = 0
	}
	for h := tip; h >= low; h-- {
		hash, err := c.BlockHash(h)
		if err != nil {
			return nil, err
		}
		blk, err := c.BlockVerbose(hash)
		if err != nil {
			return nil, err
		}
		for _, tx := range blk.Txs() {
			// Only a coinbase output needs maturity. Applying the rule to every
			// output hides a payment that arrived in a recent block.
			isCoinbase := len(tx.Vin) == 1 && tx.Vin[0].Coinbase != ""
			for _, in := range tx.Vin {
				if in.Txid != "" {
					spent[fmt.Sprintf("%s:%d", in.Txid, in.Vout)] = true
				}
			}
			for _, out := range tx.Vout {
				scriptHex := strings.ToLower(out.ScriptPubKey.Hex)
				index, owned := scripts[scriptHex]
				if !owned {
					continue
				}
				key := fmt.Sprintf("%s:%d", tx.Txid, out.N)
				if spent[key] {
					continue
				}
				confirmations := tip - h + 1
				if isCoinbase && confirmations < int32(params.CoinbaseMaturity) {
					continue
				}
				value, err := amount.ParseJSON(out.Value)
				if err != nil {
					return nil, fmt.Errorf("%s:%d: %w", tx.Txid, out.N, err)
				}
				found = append(found, Utxo{
					Index:  index,
					TxID:   tx.Txid,
					Vout:   out.N,
					Value:  value,
					Height: h,
				})
			}
		}
	}

	sort.Slice(found, func(i, j int) bool { return found[i].Value > found[j].Value })
	return found, nil
}
