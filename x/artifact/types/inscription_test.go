package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/artifact/types"
)

func solidPNG(w, h int) []byte {
	return types.ProfilePNG(w, h, func(x, y int) [3]byte { return [3]byte{byte(x), byte(y), 7} })
}

// profileJPEG is the smallest file the JPEG profile accepts: SOI, a
// quantisation table, a one-component baseline frame of w x h, a Huffman
// table, one scan and EOI. The profile checks structure, not pixel data.
func profileJPEG(w, h uint16) []byte {
	out := []byte{0xFF, 0xD8}
	out = append(out, 0xFF, 0xDB, 0x00, 0x04, 0x00, 0x01) // DQT
	out = append(out, 0xFF, 0xC0, 0x00, 0x0B, 8, byte(h>>8), byte(h), byte(w>>8), byte(w), 1, 1, 0x11, 0)
	out = append(out, 0xFF, 0xC4, 0x00, 0x04, 0x00, 0x00)             // DHT
	out = append(out, 0xFF, 0xDA, 0x00, 0x08, 1, 1, 0, 0, 0x3F, 0x00) // SOS
	out = append(out, 0x12, 0x34, 0xFF, 0x00, 0x56)                   // scan data
	return append(out, 0xFF, 0xD9)
}

func TestParseInscriptionURI(t *testing.T) {
	for raw, want := range map[string]uint64{
		"inscription:1":                    1,
		"inscription:42":                   42,
		"inscription:18446744073709551615": 18446744073709551615,
	} {
		id, ok := types.ParseInscriptionURI(raw)
		require.True(t, ok, raw)
		require.Equal(t, want, id)
		require.Equal(t, raw, types.InscriptionURI(id))
	}
	for _, raw := range []string{
		"", "inscription:", "inscription:0", "inscription:01", "inscription:+1", "inscription:1 ",
		"inscription://1", "inscription:1/2", "inscription:18446744073709551616", "Inscription:1", "ipfs://x",
	} {
		_, ok := types.ParseInscriptionURI(raw)
		require.False(t, ok, raw)
	}
}

func TestValidateURIInscription(t *testing.T) {
	p := types.DefaultParams()
	require.NoError(t, types.ValidateURI("uri", "inscription:7", p))
	// Malformed forms never fall through to the scheme list.
	for _, raw := range []string{"inscription:0", "inscription://7", "inscription:abc"} {
		require.ErrorIs(t, types.ValidateURI("uri", raw, p), types.ErrInvalidMetadata, raw)
	}
	// Governance cannot list the scheme.
	p.AllowedUriSchemes = append(p.AllowedUriSchemes, types.InscriptionURIScheme)
	require.Error(t, p.Validate())
}

func TestCheckInscription(t *testing.T) {
	png := solidPNG(4, 3)
	w, h, err := types.CheckInscription(types.ContentTypePNG, png, 65536)
	require.NoError(t, err)
	require.Equal(t, uint32(4), w)
	require.Equal(t, uint32(3), h)

	jpeg := profileJPEG(20, 10)
	w, h, err = types.CheckInscription(types.ContentTypeJPEG, jpeg, 65536)
	require.NoError(t, err)
	require.Equal(t, uint32(20), w)
	require.Equal(t, uint32(10), h)

	_, _, err = types.CheckInscription(types.ContentTypePNG, nil, 65536)
	require.ErrorIs(t, err, types.ErrInvalidInscription)
	_, _, err = types.CheckInscription("image/gif", png, 65536)
	require.ErrorIs(t, err, types.ErrInvalidInscription)
	_, _, err = types.CheckInscription("image/svg+xml", []byte("<svg/>"), 65536)
	require.ErrorIs(t, err, types.ErrInvalidInscription)
	// The declared type must be the file's type.
	_, _, err = types.CheckInscription(types.ContentTypeJPEG, png, 65536)
	require.ErrorIs(t, err, types.ErrInvalidInscription)
	_, _, err = types.CheckInscription(types.ContentTypePNG, png, uint32(len(png)-1))
	require.ErrorIs(t, err, types.ErrInscriptionTooLarge)

	// A file outside the profile: trailing bytes, a flipped byte (bad CRC).
	_, _, err = types.CheckInscription(types.ContentTypePNG, append(append([]byte{}, png...), 0), 65536)
	require.ErrorIs(t, err, types.ErrInvalidInscription)
	bad := append([]byte{}, png...)
	bad[len(bad)-14] ^= 0xFF
	_, _, err = types.CheckInscription(types.ContentTypePNG, bad, 65536)
	require.ErrorIs(t, err, types.ErrInvalidInscription)

	// Dimensions are bounded before anything is inflated: a header that
	// claims a huge image is refused whatever follows it.
	wide := solidPNG(int(types.MaxInscriptionDimension)+1, 1)
	_, _, err = types.CheckInscription(types.ContentTypePNG, wide, types.HardMaxInscriptionBytes)
	require.ErrorIs(t, err, types.ErrInscriptionTooLarge)
	_, _, err = types.CheckInscription(types.ContentTypeJPEG, profileJPEG(4096, 8), 65536)
	require.ErrorIs(t, err, types.ErrInscriptionTooLarge)

	// Truncated headers are refused, never read past.
	for n := 0; n < 30; n++ {
		_, _, err = types.CheckInscription(types.ContentTypePNG, png[:n], 65536)
		require.Error(t, err)
		if n < len(jpeg) {
			_, _, err = types.CheckInscription(types.ContentTypeJPEG, jpeg[:n], 65536)
			require.Error(t, err)
		}
	}
}

// An image without pixels is malformed, not too large; one past the
// dimension limit is too large.
func TestInscriptionDimensionErrors(t *testing.T) {
	_, _, err := types.CheckInscription(types.ContentTypeJPEG, profileJPEG(0, 8), 65536)
	require.ErrorIs(t, err, types.ErrInvalidInscription)
	_, _, err = types.CheckInscription(types.ContentTypeJPEG, profileJPEG(8, 0), 65536)
	require.ErrorIs(t, err, types.ErrInvalidInscription)
	_, _, err = types.CheckInscription(types.ContentTypeJPEG, profileJPEG(4096, 8), 65536)
	require.ErrorIs(t, err, types.ErrInscriptionTooLarge)

	require.ErrorIs(t, types.CheckInscriptionSize(nil, 1024), types.ErrInvalidInscription)
	require.ErrorIs(t, types.CheckInscriptionSize(make([]byte, 1025), 1024), types.ErrInscriptionTooLarge)
	require.NoError(t, types.CheckInscriptionSize(make([]byte, 1024), 1024))
}

func TestInscriptionParamBounds(t *testing.T) {
	p := types.DefaultParams()
	require.NoError(t, p.Validate())
	require.Equal(t, uint32(1), p.InscriptionMinTrustLevel)

	for name, mut := range map[string]func(*types.Params){
		"fee below floor":   func(p *types.Params) { p.InscriptionFeePerByte = types.MinInscriptionFeePerByte.SubRaw(1) },
		"fee above ceiling": func(p *types.Params) { p.InscriptionFeePerByte = types.MaxInscriptionFeePerByte.AddRaw(1) },
		"size above cap":    func(p *types.Params) { p.MaxInscriptionBytes = types.HardMaxInscriptionBytes + 1 },
		"size below floor":  func(p *types.Params) { p.MaxInscriptionBytes = types.MinMaxInscriptionBytes - 1 },
		"no daily quota":    func(p *types.Params) { p.MaxInscriptionsPerDay = 0 },
		"trust above CORE":  func(p *types.Params) { p.InscriptionMinTrustLevel = types.HardMaxTrustLevel + 1 },
	} {
		q := types.DefaultParams()
		mut(&q)
		require.Error(t, q.Validate(), name)
	}

	// The operational subset carries the fee and the switch, and a full
	// replacement keeps the governance fields.
	op := p.OperationalParams()
	require.True(t, op.InscriptionsEnabled)
	op.InscriptionsEnabled = false
	op.InscriptionFeePerByte = types.MinInscriptionFeePerByte
	q := p.ApplyOperationalParams(op)
	require.False(t, q.InscriptionsEnabled)
	require.Equal(t, types.MinInscriptionFeePerByte, q.InscriptionFeePerByte)
	require.Equal(t, p.MaxInscriptionBytes, q.MaxInscriptionBytes)
}
