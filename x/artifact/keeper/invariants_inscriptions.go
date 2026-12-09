package keeper

import (
	"fmt"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/artifact/types"
)

// InscriptionInvariant (docs/x-artifact-spec.md §13): every inscription has
// its hash and inscriber index entries; its bytes are stored and hash to the
// recorded hash at the recorded size; no index entry or byte entry is
// orphaned.
func InscriptionInvariant(k Keeper) sdk.Invariant {
	return func(ctx sdk.Context) (string, bool) {
		var problems []string
		count := 0
		seq, err := k.InscriptionSeq.Peek(ctx)
		if err != nil {
			return fmt.Sprintf("InscriptionSeq.Peek failed: %v", err), true
		}
		if err := k.Inscriptions.Walk(ctx, nil, func(id uint64, ins types.Inscription) (bool, error) {
			count++
			if err := ins.ValidateBasic(); err != nil || ins.Id != id {
				problems = append(problems, fmt.Sprintf("inscription %d: malformed record", id))
				return false, nil
			}
			if id > seq {
				problems = append(problems, fmt.Sprintf("inscription %d is past inscription_seq %d", id, seq))
			}
			if got, err := k.InscriptionByHash.Get(ctx, ins.Hash); err != nil || got != id {
				problems = append(problems, fmt.Sprintf("inscription %d: hash index missing or pointing elsewhere", id))
			}
			if has, _ := k.InscriptionsByInscriber.Has(ctx, collections.Join(ins.Inscriber, id)); !has {
				problems = append(problems, fmt.Sprintf("inscription %d: inscriber index missing", id))
			}
			data, err := k.InscriptionData.Get(ctx, id)
			switch {
			case err != nil:
				problems = append(problems, fmt.Sprintf("inscription %d: bytes missing", id))
			case uint64(len(data)) != ins.ByteSize || types.InscriptionHash(data) != ins.Hash:
				problems = append(problems, fmt.Sprintf("inscription %d: bytes do not match the record", id))
			}
			return false, nil
		}); err != nil {
			return fmt.Sprintf("Inscriptions.Walk failed: %v", err), true
		}
		for name, n := range map[string]func() (int, error){
			"hash index": func() (int, error) {
				n := 0
				return n, k.InscriptionByHash.Walk(ctx, nil, func(string, uint64) (bool, error) { n++; return false, nil })
			},
			"inscriber index": func() (int, error) {
				n := 0
				return n, k.InscriptionsByInscriber.Walk(ctx, nil, func(collections.Pair[string, uint64]) (bool, error) { n++; return false, nil })
			},
		} {
			got, err := n()
			if err != nil {
				return fmt.Sprintf("%s walk failed: %v", name, err), true
			}
			if got != count {
				problems = append(problems, fmt.Sprintf("%s has %d entries for %d inscriptions", name, got, count))
			}
		}
		if err := k.InscriptionData.Walk(ctx, nil, func(id uint64, _ []byte) (bool, error) {
			if has, _ := k.Inscriptions.Has(ctx, id); !has {
				problems = append(problems, fmt.Sprintf("bytes stored for unknown inscription %d", id))
			}
			return false, nil
		}); err != nil {
			return fmt.Sprintf("InscriptionData.Walk failed: %v", err), true
		}
		return report("inscriptions", problems)
	}
}
