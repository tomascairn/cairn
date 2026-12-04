package main

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/ecdsa"
	"github.com/btcsuite/btcd/crypto/mldsa"
)

func bench(name string, n int, fn func()) time.Duration {
	// Warm up so the first call does not dominate a small run.
	fn()
	start := time.Now()
	for i := 0; i < n; i++ {
		fn()
	}
	d := time.Since(start) / time.Duration(n)
	fmt.Printf("%-26s %8.3f ms\n", name, float64(d.Microseconds())/1000)
	return d
}

func main() {
	msg := sha256.Sum256([]byte("cairn"))

	priv, _ := btcec.NewPrivateKey()
	pub := priv.PubKey()
	ecSig := ecdsa.Sign(priv, msg[:])

	pqPub, pqPriv, err := mldsa.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	pqSig, err := mldsa.Sign(pqPriv, msg[:])
	if err != nil {
		panic(err)
	}

	fmt.Println("per operation, one core:")
	bench("ecdsa sign", 2000, func() { ecdsa.Sign(priv, msg[:]) })
	bench("ecdsa verify", 2000, func() { ecSig.Verify(msg[:], pub) })
	bench("mldsa sign", 500, func() { _, _ = mldsa.Sign(pqPriv, msg[:]) })
	bench("mldsa verify", 500, func() { mldsa.Verify(pqPub, msg[:], pqSig) })

	// What a node does for one hybrid input: both verifications.
	bench("hybrid verify (both)", 500, func() {
		ecSig.Verify(msg[:], pub)
		mldsa.Verify(pqPub, msg[:], pqSig)
	})
}
