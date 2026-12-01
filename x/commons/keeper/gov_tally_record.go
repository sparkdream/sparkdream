package keeper

import (
	"context"

	"sparkdream/x/commons/types"
)

// SetGovTallyRecord stores what an x/gov proposal was measured against when
// its voting period ended. A record is history: the first one written for a
// proposal stands, and a later call for the same proposal changes nothing.
//
// The callers are the x/gov tally (app/gov_tally_record.go) and nothing else.
// There is no message that writes or removes a record.
func (k Keeper) SetGovTallyRecord(ctx context.Context, record types.GovTallyRecord) error {
	has, err := k.GovTallyRecords.Has(ctx, record.ProposalId)
	if err != nil {
		return err
	}
	if has {
		return nil
	}
	return k.GovTallyRecords.Set(ctx, record.ProposalId, record)
}

// ReplaceGovTallyRecord stores the record of the tally that concluded a
// proposal, over the one an earlier tally of the same proposal left.
//
// There is one such case. x/gov converts an expedited proposal that fails
// into a regular one and tallies it again at the regular deadline, against
// another threshold and whatever the stake and the params have become. The
// record of the first tally describes a vote that decided nothing, so the
// regular tally, which is always the last one, replaces it. The x/gov tally
// calls this for a proposal that is not expedited and SetGovTallyRecord for
// one that is.
func (k Keeper) ReplaceGovTallyRecord(ctx context.Context, record types.GovTallyRecord) error {
	return k.GovTallyRecords.Set(ctx, record.ProposalId, record)
}
