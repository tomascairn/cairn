package main

import (
	"fmt"

	"github.com/btcsuite/btcd/chaincfg/v2"
)

func dump(name string, p *chaincfg.Params) {
	fmt.Printf("== %s ==\n", name)
	fmt.Printf("  TargetTimePerBlock   %v\n", p.TargetTimePerBlock)
	fmt.Printf("  CoinbaseMaturity     %d\n", p.CoinbaseMaturity)
	fmt.Printf("  PowLimit             %064x\n", p.PowLimit)
	fmt.Printf("  ReduceMinDifficulty  %v\n", p.ReduceMinDifficulty)
	fmt.Printf("  MinDiffReductionTime %v\n", p.MinDiffReductionTime)
	fmt.Printf("  MinerConfirmWindow   %d\n", p.MinerConfirmationWindow)
	fmt.Printf("  GenerateSupported    %v\n", p.GenerateSupported)
	fmt.Printf("  RelayNonStdTxs       %v\n", p.RelayNonStdTxs)
	fmt.Printf("  BIP0034Height        %d\n", p.BIP0034Height)
	fmt.Printf("  BIP0065Height        %d\n", p.BIP0065Height)
	fmt.Printf("  BIP0066Height        %d\n", p.BIP0066Height)
	fmt.Printf("  Net                  %08x\n", uint32(p.Net))
	fmt.Printf("  DefaultPort          %s\n", p.DefaultPort)
	fmt.Printf("  Bech32HRPSegwit      %s\n", p.Bech32HRPSegwit)
	fmt.Printf("  PubKeyHashAddrID     %02x\n", p.PubKeyHashAddrID)
	fmt.Printf("  PrivateKeyID         %02x\n", p.PrivateKeyID)
	fmt.Printf("  GenesisHash          %v\n", p.GenesisHash)
	fmt.Printf("  Genesis bits         %08x  time %v\n",
		p.GenesisBlock.Header.Bits, p.GenesisBlock.Header.Timestamp.UTC())
	fmt.Printf("  Segwit AlwaysActive  %d\n",
		p.Deployments[chaincfg.DeploymentSegwit].AlwaysActiveHeight)
	fmt.Printf("  Segwit BitNumber     %d\n",
		p.Deployments[chaincfg.DeploymentSegwit].BitNumber)
	fmt.Println()
}

func main() {
	dump("CairnParams", &chaincfg.CairnParams)
	dump("CairnTestParams", &chaincfg.CairnTestParams)
}
