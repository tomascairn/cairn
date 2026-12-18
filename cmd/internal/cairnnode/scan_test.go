// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package cairnnode

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
)

// spentFrom picks the outpoint block 2 spends: the coinbase the scan owns when
// the test is about spending, an unrelated one otherwise.
func spentFrom(spendCoinbase bool) string {
	if spendCoinbase {
		return "aaaa000000000000000000000000000000000000000000000000000000000001"
	}
	return "bbbb000000000000000000000000000000000000000000000000000000000000"
}

// cannedChain serves two blocks over JSON-RPC so the scan can be tested without
// a node. Block 1 pays the script once through a coinbase; block 2 pays it again
// in an ordinary transaction and spends nothing.
func cannedChain(t *testing.T, spendCoinbase bool) *httptest.Server {
	t.Helper()

	const script = "5220" + "1111111111111111111111111111111111111111111111111111111111111111"

	blocks := map[string]any{
		// Height 0 stands in for the genesis block, which has no transactions
		// the scan can use.
		"0000000000000000000000000000000000000000000000000000000000000000": map[string]any{
			"height": 0,
			"hash":   "0000000000000000000000000000000000000000000000000000000000000000",
			"rawtx":  []any{},
		},
		"0000000000000000000000000000000000000000000000000000000000000001": map[string]any{
			"height": 1,
			"hash":   "0000000000000000000000000000000000000000000000000000000000000001",
			"rawtx": []any{map[string]any{
				"txid": "aaaa000000000000000000000000000000000000000000000000000000000001",
				"vin":  []any{map[string]any{"coinbase": "01"}},
				"vout": []any{map[string]any{
					// Deliberately a value whose float64 cast loses a unit: the
					// scan must keep 0.29 CRN as 29,000,000 exactly.
					"value": json.Number("0.29"), "n": 0,
					"scriptPubKey": map[string]any{"hex": script},
				}},
			}},
		},
		"0000000000000000000000000000000000000000000000000000000000000002": map[string]any{
			"height": 2,
			"hash":   "0000000000000000000000000000000000000000000000000000000000000002",
			"rawtx": []any{map[string]any{
				"txid": "aaaa000000000000000000000000000000000000000000000000000000000002",
				"vin": []any{map[string]any{
					"txid": spentFrom(spendCoinbase),
					"vout": 0,
				}},
				"vout": []any{map[string]any{
					"value": json.Number("1.13"), "n": 1,
					"scriptPubKey": map[string]any{"hex": script},
				}},
			}},
		},
	}

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string            `json:"method"`
			Params []json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("bad request: %v", err)
			return
		}

		var result any
		switch req.Method {
		case "getblockcount":
			result = 2
		case "getblockhash":
			var height int
			if err := json.Unmarshal(req.Params[0], &height); err != nil {
				t.Errorf("bad height: %v", err)
				return
			}
			if height < 0 || height > 2 {
				fmt.Fprint(w, `{"result":null,"error":{"code":-8,"message":"out of range"}}`)
				return
			}
			result = fmt.Sprintf("000000000000000000000000000000000000000000000000000000000000000%d", height)
		case "getblock":
			var hash string
			if err := json.Unmarshal(req.Params[0], &hash); err != nil {
				t.Errorf("bad hash: %v", err)
				return
			}
			result = blocks[hash]
		default:
			t.Errorf("unexpected method %q", req.Method)
			return
		}

		blob, err := json.Marshal(map[string]any{"result": result, "error": nil, "id": 1})
		if err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(blob)
	}))
}

// TestFindSpendableKeepsAmountsExact is the reason the scanner lives in Go: the
// node reports amounts as text, and a scan that goes through float64 returns
// 28,999,999 where the chain says 29,000,000.
func TestFindSpendableKeepsAmountsExact(t *testing.T) {
	srv := cannedChain(t, false)
	defer srv.Close()

	params := chaincfg.CairnTestParams
	params.CoinbaseMaturity = 1

	client := New(srv.URL, "u", "p")
	scripts := map[string]uint32{
		"5220" + "1111111111111111111111111111111111111111111111111111111111111111": 7,
	}

	coins, err := FindSpendable(client, scripts, &params, 2, 0)
	if err != nil {
		t.Fatal(err)
	}

	byVout := map[uint32]int64{}
	for _, c := range coins {
		if c.Index != 7 {
			t.Errorf("output %s:%d attributed to key index %d, want 7", c.TxID, c.Vout, c.Index)
		}
		byVout[c.Vout] = c.Value
	}

	if got, want := byVout[0], int64(29_000_000); got != want {
		t.Fatalf("the 0.29 CRN output scanned as %d, want %d", got, want)
	}
	if got, want := byVout[1], int64(113_000_000); got != want {
		t.Fatalf("the 1.13 CRN output scanned as %d, want %d", got, want)
	}
}

// TestFindSpendableSkipsImmatureCoinbase covers the rule that keeps a scan from
// offering coins the node would refuse to spend.
func TestFindSpendableSkipsImmatureCoinbase(t *testing.T) {
	srv := cannedChain(t, false)
	defer srv.Close()

	params := chaincfg.CairnTestParams
	params.CoinbaseMaturity = 100

	client := New(srv.URL, "u", "p")
	scripts := map[string]uint32{
		"5220" + "1111111111111111111111111111111111111111111111111111111111111111": 0,
	}

	coins, err := FindSpendable(client, scripts, &params, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range coins {
		if c.Vout == 0 {
			t.Fatalf("an immature coinbase output was offered at height %d", c.Height)
		}
	}
	if len(coins) != 1 {
		t.Fatalf("scan returned %d outputs, want only the ordinary payment", len(coins))
	}
}

// TestFindSpendableSkipsSpentOutput is the bug that started this package: a scan
// that ignores later spends offers coins twice, and the second spend is rejected
// by consensus after the transaction has already been built.
func TestFindSpendableSkipsSpentOutput(t *testing.T) {
	srv := cannedChain(t, true)
	defer srv.Close()

	params := chaincfg.CairnTestParams
	params.CoinbaseMaturity = 1

	client := New(srv.URL, "u", "p")
	scripts := map[string]uint32{
		"5220" + "1111111111111111111111111111111111111111111111111111111111111111": 0,
	}

	coins, err := FindSpendable(client, scripts, &params, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range coins {
		if c.Vout == 0 {
			t.Fatalf("output %s:%d is spent but was offered", c.TxID, c.Vout)
		}
	}
	if len(coins) != 1 {
		t.Fatalf("scan returned %d outputs, want only the unspent payment", len(coins))
	}
}
