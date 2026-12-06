package keeper

import (
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/name/types"
)

// MigrateV1ToV2 retires the x/name display name (OwnerInfo field 4, an
// unmoderated free-form label any address could set). A member's display
// name is the moderated one on their x/season profile.
//
// Every owner record is written back, which drops the stored value: the
// field is gone from the message, and re-encoding a decoded record keeps no
// unknown fields.
//
// A record that is left saying nothing is deleted: no primary name, not
// marked scavengeable, and an address that owns no name. That is what a
// record made only to hold a display name becomes. The removed message
// stamped last_active_time on it, so the time alone does not keep a record:
// it is only ever read for the owner of a name.
func (k Keeper) MigrateV1ToV2(ctx context.Context) error {
	type entry struct {
		addr string
		info types.OwnerInfo
	}
	var all []entry
	err := k.Owners.Walk(ctx, nil, func(addr string, info types.OwnerInfo) (bool, error) {
		all = append(all, entry{addr, info})
		return false, nil
	})
	if err != nil {
		return err
	}
	for _, e := range all {
		empty := false
		if e.info.PrimaryName == "" && !e.info.Scavengeable {
			owner, err := sdk.AccAddressFromBech32(e.addr)
			if err != nil {
				// Not an address the module could have written: keep the
				// record as it is rather than fail the upgrade on it.
				continue
			}
			owned, err := k.GetOwnedNamesCount(ctx, owner)
			if err != nil {
				return err
			}
			empty = owned == 0
		}
		if empty {
			if err := k.Owners.Remove(ctx, e.addr); err != nil {
				return err
			}
			continue
		}
		if err := k.Owners.Set(ctx, e.addr, e.info); err != nil {
			return err
		}
	}
	return nil
}
