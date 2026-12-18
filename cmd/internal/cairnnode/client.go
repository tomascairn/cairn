// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// Package cairnnode is the JSON-RPC surface the command line tools share.
//
// There is one client and one scanner here because the alternative is what this
// project already had: two copies of the same block walk, one of which read
// amounts as float64 and was therefore one unit short on values like 0.29.
// Amounts arrive as json.Number and leave as int64 through amount.ParseJSON;
// nothing in this package multiplies a float.
package cairnnode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// httpClient is shared by every request so that the transport keeps its
// connections to the node alive. A fresh client per call opens (and closes) a
// TCP connection for every block of a chain walk, which turns a full scan from
// seconds into a minute. The per-host idle limit has to match the scan's worker
// pool: at the default of two, six of the eight connections were discarded
// after every response, and a full scan churned thousands of sockets per run.
var httpClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 32,
		MaxConnsPerHost:     32,
	},
}

// Client talks to one node.
type Client struct {
	url  string
	user string
	pass string
	id   int
}

// New returns a client for host, which may or may not carry a scheme.
func New(host, user, pass string) *Client {
	if !strings.HasPrefix(host, "http") {
		host = "http://" + host
	}
	return &Client{url: host, user: user, pass: pass}
}

// Call performs one JSON-RPC request and decodes the result into out. Numbers in
// the result are kept as json.Number so no caller loses digits by accident.
func (c *Client) Call(method string, params []any, out any) error {
	c.id++
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "1.0", "id": c.id, "method": method, "params": params,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.user, c.pass)
	req.Header.Set("Content-Type", "application/json")

	client := httpClient
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return fmt.Errorf("%s: read: %w", method, err)
	}

	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&envelope); err != nil {
		return fmt.Errorf("%s: bad response: %w", method, err)
	}
	if envelope.Error != nil {
		return fmt.Errorf("%s: %s", method, envelope.Error.Message)
	}
	if out == nil {
		return nil
	}
	dec = json.NewDecoder(bytes.NewReader(envelope.Result))
	dec.UseNumber()
	return dec.Decode(out)
}

// BlockCount returns the height of the tip.
func (c *Client) BlockCount() (int32, error) {
	var n int32
	err := c.Call("getblockcount", nil, &n)
	return n, err
}

// BlockHash returns the hash at a height.
func (c *Client) BlockHash(height int32) (string, error) {
	var h string
	err := c.Call("getblockhash", []any{height}, &h)
	return h, err
}

// BlockHeaderHex returns the serialized 80-byte header, which is what a reader
// needs to check a merkle root without asking the node anything else.
func (c *Client) BlockHeaderHex(hash string) (string, error) {
	var out string
	err := c.Call("getblockheader", []any{hash, false}, &out)
	return out, err
}

// SendRawTransaction broadcasts a signed transaction.
func (c *Client) SendRawTransaction(raw []byte) (string, error) {
	var txid string
	err := c.Call("sendrawtransaction", []any{fmt.Sprintf("%x", raw)}, &txid)
	return txid, err
}

// Vout is one transaction output as the node reports it.
type Vout struct {
	// Value stays text until amount.ParseJSON has seen it.
	Value        json.Number `json:"value"`
	N            uint32      `json:"n"`
	ScriptPubKey struct {
		Hex string `json:"hex"`
		Asm string `json:"asm"`
	} `json:"scriptPubKey"`
}

// Vin is one transaction input as the node reports it.
type Vin struct {
	Txid     string `json:"txid"`
	Vout     uint32 `json:"vout"`
	Coinbase string `json:"coinbase"`
}

// Tx is a transaction as the node reports it.
type Tx struct {
	Txid string `json:"txid"`
	Hex  string `json:"hex"`
	Vout []Vout `json:"vout"`
	Vin  []Vin  `json:"vin"`
}

// Block is a block as the node reports it.
type Block struct {
	Height int32  `json:"height"`
	Hash   string `json:"hash"`
	Tx     []Tx   `json:"tx"`
	RawTx  []Tx   `json:"rawtx"`
}

// Txs returns the block's transactions. btcd reports them under "rawtx" at
// verbosity 2 and under "tx" at verbosity 1, so accept either.
func (b *Block) Txs() []Tx {
	if len(b.RawTx) > 0 {
		return b.RawTx
	}
	return b.Tx
}

// BlockVerbose returns a block with its transactions.
func (c *Client) BlockVerbose(hash string) (*Block, error) {
	var b Block
	if err := c.Call("getblock", []any{hash, 2}, &b); err != nil {
		return nil, err
	}
	return &b, nil
}
