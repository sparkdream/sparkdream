package keeper_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commontypes "sparkdream/x/common/types"
	reptypes "sparkdream/x/rep/types"

	"sparkdream/x/artifact/keeper"
	"sparkdream/x/artifact/types"
)

// testPNG is a small profile PNG; seed makes the bytes (and hash) distinct.
func testPNG(seed byte) []byte {
	return types.ProfilePNG(6, 5, func(x, y int) [3]byte { return [3]byte{seed, byte(x), byte(y)} })
}

func inscribeMsg(creator string, data []byte) *types.MsgInscribe {
	return &types.MsgInscribe{
		Creator: creator, ContentType: types.ContentTypePNG, Data: data,
		AcceptedContentLicense: types.ContentLicense,
	}
}

func (f *fixture) inscribe(creator string, seed byte) uint64 {
	f.t.Helper()
	resp, err := f.msg.Inscribe(f.ctx, inscribeMsg(creator, testPNG(seed)))
	require.NoError(f.t, err)
	return resp.Id
}

func (f *fixture) inscription(id uint64) types.Inscription {
	f.t.Helper()
	resp, err := f.query.Inscription(f.ctx, &types.QueryInscriptionRequest{Id: id})
	require.NoError(f.t, err)
	return resp.Inscription
}

func TestInscribe(t *testing.T) {
	f := initFixture(t)
	data := testPNG(1)
	before := f.bank.bal(f.carol)

	// carol is PROVISIONAL, the default gate.
	resp, err := f.msg.Inscribe(f.ctx, inscribeMsg(f.carol.String(), data))
	require.NoError(t, err)
	require.Equal(t, uint64(1), resp.Id)
	require.Equal(t, types.InscriptionHash(data), resp.Hash)
	fee := f.params().InscriptionFeePerByte.MulRaw(int64(len(data)))
	require.Equal(t, fee, resp.Fee)
	// The fee is burned, not held.
	require.Equal(t, before.Sub(fee), f.bank.bal(f.carol))
	require.True(t, f.moduleBalance().IsZero())
	require.Equal(t, fee, f.bank.burned.AmountOf(bond))

	ins := f.inscription(1)
	require.Equal(t, f.carol.String(), ins.Inscriber)
	require.Equal(t, types.ContentTypePNG, ins.ContentType)
	require.Equal(t, uint64(len(data)), ins.ByteSize)
	require.Equal(t, uint32(6), ins.Width)
	require.Equal(t, uint32(5), ins.Height)

	body, err := f.query.InscriptionBody(f.ctx, &types.QueryInscriptionBodyRequest{Id: 1})
	require.NoError(t, err)
	require.Equal(t, data, body.Data)
	require.Equal(t, types.ContentTypePNG, body.ContentType)
	require.Equal(t, resp.Hash, body.Hash)
	require.False(t, body.Withheld)

	byHash, err := f.query.InscriptionByHash(f.ctx, &types.QueryInscriptionByHashRequest{Hash: resp.Hash})
	require.NoError(t, err)
	require.Equal(t, uint64(1), byHash.Inscription.Id)

	f.inscribe(f.alice.String(), 2)
	mine, err := f.query.InscriptionsByInscriber(f.ctx, &types.QueryInscriptionsByInscriberRequest{Inscriber: f.carol.String()})
	require.NoError(t, err)
	require.Len(t, mine.Inscriptions, 1)
	all, err := f.query.Inscriptions(f.ctx, &types.QueryInscriptionsRequest{})
	require.NoError(t, err)
	require.Len(t, all.Inscriptions, 2)

	_, err = f.query.Inscription(f.ctx, &types.QueryInscriptionRequest{Id: 9})
	require.Equal(t, codes.NotFound, status.Code(err))
	_, err = f.query.InscriptionBody(f.ctx, &types.QueryInscriptionBodyRequest{Id: 9})
	require.Equal(t, codes.NotFound, status.Code(err))
	_, err = f.query.InscriptionByHash(f.ctx, &types.QueryInscriptionByHashRequest{Hash: "00"})
	require.Equal(t, codes.NotFound, status.Code(err))
	f.checkInvariants()
}

func TestInscribeRefusals(t *testing.T) {
	f := initFixture(t)
	data := testPNG(1)

	// Not a member; a member below the gate; a council body passes it.
	_, err := f.msg.Inscribe(f.ctx, inscribeMsg(f.dave.String(), data))
	require.ErrorIs(t, err, types.ErrInsufficientTrust)
	f.rep.members[f.dave.String()] = reptypes.TrustLevel_TRUST_LEVEL_NEW
	_, err = f.msg.Inscribe(f.ctx, inscribeMsg(f.dave.String(), data))
	require.ErrorIs(t, err, types.ErrInsufficientTrust)
	f.setParams(func(p *types.Params) { p.InscriptionMinTrustLevel = 2 })
	_, err = f.msg.Inscribe(f.ctx, inscribeMsg(f.carol.String(), data))
	require.ErrorIs(t, err, types.ErrInsufficientTrust)
	_, err = f.msg.Inscribe(f.ctx, inscribeMsg(f.council.String(), testPNG(9)))
	require.NoError(t, err)

	// The license must be affirmed.
	msg := inscribeMsg(f.alice.String(), data)
	msg.AcceptedContentLicense = ""
	_, err = f.msg.Inscribe(f.ctx, msg)
	require.ErrorIs(t, err, types.ErrContentLicenseNotAccepted)

	// Content rules.
	msg = inscribeMsg(f.alice.String(), data)
	msg.ContentType = "image/gif"
	_, err = f.msg.Inscribe(f.ctx, msg)
	require.ErrorIs(t, err, types.ErrInvalidInscription)
	_, err = f.msg.Inscribe(f.ctx, inscribeMsg(f.alice.String(), []byte("not an image")))
	require.ErrorIs(t, err, types.ErrInvalidInscription)
	f.setParams(func(p *types.Params) { p.MaxInscriptionBytes = types.MinMaxInscriptionBytes })
	big := types.ProfilePNG(64, 64, func(x, y int) [3]byte { return [3]byte{byte(x * 7), byte(y * 13), byte(x ^ y)} })
	require.Greater(t, len(big), int(types.MinMaxInscriptionBytes))
	_, err = f.msg.Inscribe(f.ctx, inscribeMsg(f.alice.String(), big))
	require.ErrorIs(t, err, types.ErrInscriptionTooLarge)

	// One inscription per file, whoever sends it.
	f.inscribe(f.alice.String(), 1)
	_, err = f.msg.Inscribe(f.ctx, inscribeMsg(f.bob.String(), data))
	require.ErrorIs(t, err, types.ErrInscriptionExists)

	// A payer who cannot cover the fee.
	f.bank.balances[f.bob.String()] = nil
	_, err = f.msg.Inscribe(f.ctx, inscribeMsg(f.bob.String(), testPNG(3)))
	require.ErrorIs(t, err, types.ErrInsufficientFunds)

	// The switch.
	f.setParams(func(p *types.Params) { p.InscriptionsEnabled = false })
	_, err = f.msg.Inscribe(f.ctx, inscribeMsg(f.alice.String(), testPNG(4)))
	require.ErrorIs(t, err, types.ErrInscriptionsDisabled)
	f.checkInvariants()
}

func TestInscriptionDailyQuota(t *testing.T) {
	f := initFixture(t)
	f.setParams(func(p *types.Params) { p.MaxInscriptionsPerDay = 2 })
	f.inscribe(f.alice.String(), 1)
	f.inscribe(f.alice.String(), 2)
	_, err := f.msg.Inscribe(f.ctx, inscribeMsg(f.alice.String(), testPNG(3)))
	require.ErrorIs(t, err, types.ErrInscriptionQuota)
	// Another address has its own count.
	f.inscribe(f.bob.String(), 3)
	// A refused inscription costs no quota, and the next day starts over.
	f.advance(86400, types.InscriptionDayBlocks)
	f.inscribe(f.alice.String(), 4)
	f.inscribe(f.alice.String(), 5)
	_, err = f.msg.Inscribe(f.ctx, inscribeMsg(f.alice.String(), testPNG(6)))
	require.ErrorIs(t, err, types.ErrInscriptionQuota)
}

// A key migration does not start a new daily allowance: the count follows
// the member, not the address.
func TestInscriptionQuotaFollowsMigration(t *testing.T) {
	f := initFixture(t)
	f.setParams(func(p *types.Params) { p.MaxInscriptionsPerDay = 2 })
	f.inscribe(f.alice.String(), 1)
	f.inscribe(f.alice.String(), 2)
	// Alice moves to bob's address the same day.
	f.rep.migrated[f.alice.String()] = f.bob.String()
	_, err := f.msg.Inscribe(f.ctx, inscribeMsg(f.bob.String(), testPNG(3)))
	require.ErrorIs(t, err, types.ErrInscriptionQuota)
	// Somebody else is not affected, and the next day starts over.
	f.inscribe(f.carol.String(), 4)
	f.advance(86400, types.InscriptionDayBlocks)
	f.inscribe(f.bob.String(), 5)
	f.inscribe(f.bob.String(), 6)
	_, err = f.msg.Inscribe(f.ctx, inscribeMsg(f.bob.String(), testPNG(7)))
	require.ErrorIs(t, err, types.ErrInscriptionQuota)
}

// testJPEG is the smallest file the JPEG profile accepts, w x h pixels as
// its frame header says. The profile checks structure, not pixel data.
func testJPEG(w, h uint16, seed byte) []byte {
	out := []byte{0xFF, 0xD8}
	out = append(out, 0xFF, 0xDB, 0x00, 0x04, 0x00, 0x01)
	out = append(out, 0xFF, 0xC0, 0x00, 0x0B, 8, byte(h>>8), byte(h), byte(w>>8), byte(w), 1, 1, 0x11, 0)
	out = append(out, 0xFF, 0xC4, 0x00, 0x04, 0x00, 0x00)
	out = append(out, 0xFF, 0xDA, 0x00, 0x08, 1, 1, 0, 0, 0x3F, 0x00)
	out = append(out, 0x12, seed, 0xFF, 0x00, 0x56)
	return append(out, 0xFF, 0xD9)
}

// The pixel count is charged in gas only where the check inflates pixels:
// a JPEG as large as the dimension limit costs what a tiny one does, a
// file past the size limit is refused before any of it is charged, and a
// large PNG pays for its pixels.
func TestInscribeGas(t *testing.T) {
	f := initFixture(t)
	gasFor := func(msg *types.MsgInscribe) (uint64, error) {
		ctx := f.ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
		_, err := f.msg.Inscribe(ctx, msg)
		return ctx.GasMeter().GasConsumed(), err
	}
	jpeg := func(w, h uint16, seed byte) *types.MsgInscribe {
		m := inscribeMsg(f.alice.String(), testJPEG(w, h, seed))
		m.ContentType = types.ContentTypeJPEG
		return m
	}
	small, err := gasFor(jpeg(8, 8, 1))
	require.NoError(t, err)
	max := uint16(types.MaxInscriptionDimension)
	large, err := gasFor(jpeg(max, max, 2))
	require.NoError(t, err)
	require.Less(t, large, small+1000, "a JPEG's dimensions add no gas")

	pixels := uint64(types.MaxInscriptionDimension) * uint64(types.MaxInscriptionDimension) / 16
	smallPNG, err := gasFor(inscribeMsg(f.alice.String(), testPNG(3)))
	require.NoError(t, err)
	require.Less(t, smallPNG, pixels, "a small PNG pays for few pixels")

	f.setParams(func(p *types.Params) { p.MaxInscriptionBytes = types.MinMaxInscriptionBytes })
	spent, err := gasFor(inscribeMsg(f.alice.String(), make([]byte, types.MinMaxInscriptionBytes+1)))
	require.ErrorIs(t, err, types.ErrInscriptionTooLarge)
	more, err := gasFor(inscribeMsg(f.alice.String(), make([]byte, 50*types.MinMaxInscriptionBytes)))
	require.ErrorIs(t, err, types.ErrInscriptionTooLarge)
	require.Equal(t, spent, more, "an oversized file is refused before its bytes are charged")
}

func TestInscriptionURIReferences(t *testing.T) {
	f := initFixture(t)
	id := f.inscribe(f.alice.String(), 1)
	uri := types.InscriptionURI(id)
	hash := f.inscription(id).Hash

	// A class cover and a token image may name it, with or without its hash.
	classID := f.createClass(f.alice, func(m *types.MsgCreateClass) { m.Uri, m.UriHash = uri, hash })
	require.Equal(t, uri, f.class(classID).Uri)
	mint := func(m types.TokenMetadata) error {
		_, err := f.msg.Mint(f.ctx, &types.MsgMint{
			Minter: f.alice.String(), ClassId: classID, AcceptedContentLicense: types.ContentLicense,
			Entries: []types.MintEntry{{Recipient: f.bob.String(), Metadata: m}},
		})
		return err
	}
	require.NoError(t, mint(types.TokenMetadata{Name: "aurora", Uri: uri}))
	require.NoError(t, mint(types.TokenMetadata{Name: "zenith", Uri: uri, UriHash: hash}))
	// Anyone may name anyone's inscription: it is CC0 and nobody owns it.
	other := f.createClass(f.bob, func(m *types.MsgCreateClass) { m.Uri = uri })
	require.Equal(t, uri, f.class(other).Uri)

	require.ErrorIs(t, mint(types.TokenMetadata{Name: "x", Uri: "inscription:99"}), types.ErrInscriptionNotFound)
	require.ErrorIs(t, mint(types.TokenMetadata{Name: "x", Uri: "inscription:01"}), types.ErrInvalidMetadata)
	wrong := types.InscriptionHash([]byte("other"))
	require.ErrorIs(t, mint(types.TokenMetadata{Name: "x", Uri: uri, UriHash: wrong}), types.ErrInvalidMetadata)

	// A schedule is written at mint and fixed from then on, so its stages are
	// checked like the token's own metadata.
	later := f.ctx.BlockTime().Unix() + 3600
	staged := func(m types.TokenMetadata) error {
		_, err := f.msg.Mint(f.ctx, &types.MsgMint{
			Minter: f.alice.String(), ClassId: classID, AcceptedContentLicense: types.ContentLicense,
			Entries: []types.MintEntry{{Recipient: f.bob.String(), Metadata: types.TokenMetadata{Name: "phoenix"},
				Schedule: []types.MetadataStage{{FromTime: later, Metadata: m}}}},
		})
		return err
	}
	require.NoError(t, staged(types.TokenMetadata{Name: "later", Uri: uri, UriHash: hash}))
	require.ErrorIs(t, staged(types.TokenMetadata{Name: "later", Uri: "inscription:99"}), types.ErrInscriptionNotFound)
	require.ErrorIs(t, staged(types.TokenMetadata{Name: "later", Uri: uri, UriHash: wrong}), types.ErrInvalidMetadata)

	// A token uri base is completed with a token id; an inscription is not.
	_, err := f.msg.CreateClass(f.ctx, &types.MsgCreateClass{
		Creator: f.alice.String(), Name: "Phoenix", TokenUriBase: uri,
		Flags: types.ClassFlags{Transferable: true}, AcceptedContentLicense: types.ContentLicense,
	})
	require.ErrorIs(t, err, types.ErrInvalidMetadata)

	// The token query returns the uri as stored.
	q, err := f.query.Token(f.ctx, &types.QueryTokenRequest{ClassId: classID, TokenId: 1})
	require.NoError(t, err)
	require.Equal(t, uri, q.Token.DisplayedMetadata.Uri)
	f.checkInvariants()
}

// The chain never withholds an inscription. A node's operator may refuse to
// serve a file through the body query; nothing else changes, on that node or
// any other.
func TestInscriptionTakedownList(t *testing.T) {
	f := initFixture(t)
	id := f.inscribe(f.alice.String(), 1)
	other := f.inscribe(f.alice.String(), 2)
	hash := f.inscription(id).Hash
	body := func(id uint64) *types.QueryInscriptionBodyResponse {
		t.Helper()
		resp, err := f.query.InscriptionBody(f.ctx, &types.QueryInscriptionBodyRequest{Id: id})
		require.NoError(t, err)
		return resp
	}
	t.Cleanup(func() { require.NoError(t, f.keeper.SetInscriptionTakedownFile("")) })

	// A list that cannot be read is refused when it is set.
	dir := t.TempDir()
	require.Error(t, f.keeper.SetInscriptionTakedownFile(filepath.Join(dir, "missing")))
	require.False(t, body(id).Withheld)

	// Plain lines of hex, any case, with comments.
	plain := filepath.Join(dir, "plain.txt")
	require.NoError(t, os.WriteFile(plain, []byte("# refused here\n"+strings.ToUpper(hash)+"\n"), 0o600))
	require.NoError(t, f.keeper.SetInscriptionTakedownFile(plain))
	resp := body(id)
	require.True(t, resp.Withheld)
	require.Empty(t, resp.Data)
	require.Equal(t, hash, resp.Hash)
	require.Equal(t, testPNG(2), body(other).Data)

	// The chain is untouched: the record, its bytes, and what a signer may
	// do with the inscription.
	require.Equal(t, hash, f.inscription(id).Hash)
	data, err := f.keeper.InscriptionData.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, testPNG(1), data)
	classID := f.createClass(f.alice)
	_, err = f.msg.Mint(f.ctx, &types.MsgMint{
		Minter: f.alice.String(), ClassId: classID, AcceptedContentLicense: types.ContentLicense,
		Entries: []types.MintEntry{{Recipient: f.bob.String(), Metadata: types.TokenMetadata{Name: "aurora", Uri: types.InscriptionURI(id), UriHash: hash}}},
	})
	require.NoError(t, err)
	f.checkInvariants()

	// A scanner's takedown-hashes.json.
	feed := filepath.Join(dir, "takedown-hashes.json")
	require.NoError(t, os.WriteFile(feed, []byte(`{"v":1,"entries":[{"sha256":"`+f.inscription(other).Hash+`","category":"illegal"}]}`), 0o600))
	require.NoError(t, f.keeper.SetInscriptionTakedownFile(feed))
	require.False(t, body(id).Withheld)
	require.True(t, body(other).Withheld)

	// Turned off, the node serves everything again.
	require.NoError(t, f.keeper.SetInscriptionTakedownFile(""))
	require.Equal(t, testPNG(1), body(id).Data)
	require.Equal(t, testPNG(2), body(other).Data)
}

func TestInscriptionGenesisRoundTrip(t *testing.T) {
	f := initFixture(t)
	f.inscribe(f.alice.String(), 1)
	f.inscribe(f.carol.String(), 2)
	exported, err := f.keeper.ExportGenesis(f.ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	require.Equal(t, uint64(2), exported.InscriptionSeq)
	require.Len(t, exported.Inscriptions, 2)
	require.Len(t, exported.InscriptionBodies, 2)
	require.Len(t, exported.InscriptionQuotas, 2)

	g := initFixture(t)
	require.NoError(t, g.keeper.InitGenesis(g.ctx, *exported))
	g.checkInvariants()
	reexported, err := g.keeper.ExportGenesis(g.ctx)
	require.NoError(t, err)
	require.Equal(t, exported, reexported)
	// The sequence and the hash index were restored.
	require.Equal(t, uint64(3), g.inscribe(g.bob.String(), 3))
	_, err = g.msg.Inscribe(g.ctx, inscribeMsg(g.bob.String(), testPNG(1)))
	require.ErrorIs(t, err, types.ErrInscriptionExists)

	// Validation refuses bytes that do not match their record.
	bad := *exported
	bad.InscriptionBodies = append([]types.InscriptionBody{}, exported.InscriptionBodies...)
	bad.InscriptionBodies[0].Data = testPNG(7)
	require.Error(t, bad.Validate())
	bad = *exported
	bad.InscriptionBodies = exported.InscriptionBodies[:1]
	require.Error(t, bad.Validate())
	bad = *exported
	bad.InscriptionSeq = 1
	require.Error(t, bad.Validate())
	// A record must carry the dimensions of its file, and plausible ones.
	bad = *exported
	bad.Inscriptions = append([]types.Inscription{}, exported.Inscriptions...)
	bad.Inscriptions[0].Width++
	require.ErrorContains(t, bad.Validate(), "recorded as")
	bad.Inscriptions[0].Width = 0
	require.ErrorIs(t, bad.Validate(), types.ErrInvalidInscription)
	bad.Inscriptions[0].Width = types.MaxInscriptionDimension + 1
	require.ErrorIs(t, bad.Validate(), types.ErrInvalidInscription)
	// A quota is kept for an address.
	bad = *exported
	bad.InscriptionQuotas = append([]types.InscriptionQuota{}, exported.InscriptionQuotas...)
	bad.InscriptionQuotas[0].Address = "phoenix"
	require.ErrorContains(t, bad.Validate(), "inscription quota")

	// The invariant notices a record past the sequence.
	ins := f.inscription(1)
	ins.Id = 9
	require.NoError(t, f.keeper.Inscriptions.Set(f.ctx, 9, ins))
	msg, broken := keeper.InscriptionInvariant(f.keeper)(f.ctx)
	require.True(t, broken)
	require.Contains(t, msg, "past inscription_seq")
}

func TestMigrateInscriptionParams(t *testing.T) {
	f := initFixture(t)
	// Params as a network stored them before the upgrade: the new fields
	// decode as zero, which would not validate.
	f.setParams(func(p *types.Params) {
		p.InscriptionMinTrustLevel, p.MaxInscriptionBytes, p.MaxInscriptionsPerDay = 0, 0, 0
		p.InscriptionFeePerByte = types.Params{}.InscriptionFeePerByte
		p.InscriptionsEnabled = false
		p.ClassCreationFee = p.ClassCreationFee.AddRaw(1) // a value governance changed
		// A scheme governance could list before it became compiled.
		p.AllowedUriSchemes = append(p.AllowedUriSchemes, types.InscriptionURIScheme)
	})
	require.Error(t, f.params().Validate())
	before := f.params()

	require.NoError(t, f.keeper.MigrateInscriptionParams(f.ctx))
	got := f.params()
	require.NoError(t, got.Validate())
	d := types.DefaultParams()
	require.Equal(t, d.InscriptionMinTrustLevel, got.InscriptionMinTrustLevel)
	require.Equal(t, d.MaxInscriptionBytes, got.MaxInscriptionBytes)
	require.Equal(t, d.MaxInscriptionsPerDay, got.MaxInscriptionsPerDay)
	require.Equal(t, d.InscriptionFeePerByte, got.InscriptionFeePerByte)
	require.True(t, got.InscriptionsEnabled)
	require.Equal(t, before.ClassCreationFee, got.ClassCreationFee)
	require.Equal(t, d.AllowedUriSchemes, got.AllowedUriSchemes, "the compiled scheme leaves the list, the rest stays")
}

// sparkBudget stands in for the session key's SPARK budget MsgExecSession
// puts on the context.
type sparkBudget struct{ left math.Int }

var errBudget = errors.New("session budget exceeded")

func (b *sparkBudget) ConsumeSpark(amount math.Int) error {
	if amount.GT(b.left) {
		return errBudget
	}
	b.left = b.left.Sub(amount)
	return nil
}

func (b *sparkBudget) ConsumeDream(math.Int) error { return nil }

// Under a session key the burned fee counts against the key's SPARK budget:
// an inscription the budget does not cover is refused with nothing burned or
// stored, and one it covers debits it.
func TestInscribeCountsAgainstSessionBudget(t *testing.T) {
	f := initFixture(t)
	data := testPNG(1)
	fee := keeper.InscriptionFee(len(data), f.params())
	before := f.bank.bal(f.carol)

	short := &sparkBudget{left: fee.SubRaw(1)}
	ctx := sdk.UnwrapSDKContext(f.ctx).WithValue(commontypes.ContextKeySessionBudget, short)
	_, err := f.msg.Inscribe(ctx, inscribeMsg(f.carol.String(), data))
	require.ErrorIs(t, err, errBudget)
	require.Equal(t, before, f.bank.bal(f.carol))
	require.Equal(t, fee.SubRaw(1), short.left)
	// Not counted against carol's daily quota either.
	has, err := f.keeper.InscriptionQuotas.Has(f.ctx, f.carol.String())
	require.NoError(t, err)
	require.False(t, has)

	enough := &sparkBudget{left: fee}
	ctx = sdk.UnwrapSDKContext(f.ctx).WithValue(commontypes.ContextKeySessionBudget, enough)
	resp, err := f.msg.Inscribe(ctx, inscribeMsg(f.carol.String(), data))
	require.NoError(t, err)
	require.Equal(t, fee, resp.Fee)
	require.True(t, enough.left.IsZero())
	require.Equal(t, before.Sub(fee), f.bank.bal(f.carol))
}
