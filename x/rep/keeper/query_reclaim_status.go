package keeper

import (
	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"

	"cosmossdk.io/math"
)

// The reclaim status of one escrow contribution, shared by the per-initiative
// queries and the by-funder lists so the two never disagree.

func intOrZero(v math.Int) math.Int {
	if v.IsNil() {
		return math.ZeroInt()
	}
	return v
}

// initiativeBountyReclaimStatus: open is whether the initiative is OPEN.
// Assignment wins over the clock: someone is working on the strength of the
// bounty.
func initiativeBountyReclaimStatus(c types.InitiativeBountyContribution, delay uint64, open bool, height int64) types.InitiativeBountyReclaimStatus {
	matureAt := c.FundedAt + commontypes.Saturate[int64](delay)
	return types.InitiativeBountyReclaimStatus{
		Funder:              c.Funder,
		Amount:              intOrZero(c.Amount),
		ReclaimableAtHeight: matureAt,
		Reclaimable:         open && height >= matureAt,
	}
}

// sponsorshipReclaimStatus: open is whether the initiative is OPEN.
// Assignment wins over the clock: someone is working on the strength of the
// sponsorship.
func sponsorshipReclaimStatus(c types.SponsorshipContribution, delay uint64, open bool, height int64) types.SponsorshipReclaimStatus {
	matureAt := c.FundedAt + commontypes.Saturate[int64](delay)
	return types.SponsorshipReclaimStatus{
		Sponsor:             c.Sponsor,
		Amount:              intOrZero(c.Amount),
		ReclaimableAtHeight: matureAt,
		Reclaimable:         open && height >= matureAt,
	}
}

// reviewBountyReclaimStatus: committed wins over the clock: once a verdict is
// filed the escrow belongs to paying for it, however long it has sat.
func reviewBountyReclaimStatus(c types.ReviewBountyContribution, delay uint64, committed bool, height int64) types.ReviewBountyReclaimStatus {
	matureAt := c.FundedAt + commontypes.Saturate[int64](delay)
	return types.ReviewBountyReclaimStatus{
		Funder:              c.Funder,
		Amount:              intOrZero(c.Amount),
		ReclaimableAtHeight: matureAt,
		Reclaimable:         !committed && height >= matureAt,
	}
}
