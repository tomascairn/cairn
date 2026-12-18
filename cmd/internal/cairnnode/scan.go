// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package cairnnode

import (
	"fmt"
	"sort"
	"strings"
	"sync"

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

// scanBlock reads one block and returns the outpoints it spends and the
// outputs paying an owned script that are mature enough to spend.
func scanBlock(c *Client, height, tip int32, scripts map[string]uint32,
	maturity int32) ([]string, []Utxo, error) {

	hash, err := c.BlockHash(height)
	if err != nil {
		return nil, nil, err
	}
	blk, err := c.BlockVerbose(hash)
	if err != nil {
		return nil, nil, err
	}

	var spent []string
	var found []Utxo
	for _, tx := range blk.Txs() {
		// Only a coinbase output needs maturity. Applying the rule to every
		// output hides a payment that arrived in a recent block.
		isCoinbase := len(tx.Vin) == 1 && tx.Vin[0].Coinbase != ""
		for _, in := range tx.Vin {
			if in.Txid != "" {
				spent = append(spent, fmt.Sprintf("%s:%d", in.Txid, in.Vout))
			}
		}
		for _, out := range tx.Vout {
			scriptHex := strings.ToLower(out.ScriptPubKey.Hex)
			index, owned := scripts[scriptHex]
			if !owned {
				continue
			}
			confirmations := tip - height + 1
			if isCoinbase && confirmations < maturity {
				continue
			}
			value, err := amount.ParseJSON(out.Value)
			if err != nil {
				return nil, nil, fmt.Errorf("%s:%d: %w", tx.Txid, out.N, err)
			}
			found = append(found, Utxo{
				Index:  index,
				TxID:   tx.Txid,
				Vout:   out.N,
				Value:  value,
				Height: height,
			})
		}
	}
	return spent, found, nil
}

// FindSpendable walks blocks from tip down to from (inclusive) for outputs
// paying any of the given scripts, subtracting whatever a transaction already
// spent, and returns them largest first.
//
// The node does not implement listunspent, so the walk is the only way to learn
// what a key owns without a wallet. The whole chain is walked because an output
// from a thousand blocks ago is spent the same way as one from yesterday: a
// bounded window silently hides old coins, which is how a wallet comes to
// believe it has nothing. Blocks are fetched by a small pool of workers because
// the walk is latency-bound (two RPC round trips per block), and each worker
// uses its own client so the request counter stays race-free.
func FindSpendable(c *Client, scripts map[string]uint32,
	params *chaincfg.Params, tip, from int32) ([]Utxo, error) {

	if from < 0 {
		from = 0
	}
	if from > tip {
		return nil, nil
	}

	const workers = 8
	type blockResult struct {
		spent []string
		found []Utxo
		err   error
	}

	heights := make(chan int32)
	results := make(chan blockResult, 64)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		worker := &Client{url: c.url, user: c.user, pass: c.pass}
		go func() {
			defer wg.Done()
			for h := range heights {
				spent, found, err := scanBlock(worker, h, tip, scripts,
					int32(params.CoinbaseMaturity))
				results <- blockResult{spent, found, err}
			}
		}()
	}
	go func() {
		for h := tip; h >= from; h-- {
			heights <- h
		}
		close(heights)
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	spent := map[string]bool{}
	var candidates []Utxo
	var firstErr error
	for r := range results {
		if r.err != nil {
			if firstErr == nil {
				firstErr = r.err
			}
			continue
		}
		for _, key := range r.spent {
			spent[key] = true
		}
		candidates = append(candidates, r.found...)
	}
	if firstErr != nil {
		return nil, firstErr
	}

	var found []Utxo
	for _, u := range candidates {
		if spent[fmt.Sprintf("%s:%d", u.TxID, u.Vout)] {
			continue
		}
		found = append(found, u)
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Value > found[j].Value })
	return found, nil
}
