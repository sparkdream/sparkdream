package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/artifact/types"
)

func TestInscribeMsg(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, data, 0o600))
		return p
	}
	png := types.ProfilePNG(6, 5, func(x, y int) [3]byte { return [3]byte{byte(x), byte(y), 7} })
	const creator = "sprkdrm1aurora"

	// The content type comes from the extension, or from the flag.
	msg, err := inscribeMsg(creator, write("aurora.png", png), "", types.ContentLicense)
	require.NoError(t, err)
	require.Equal(t, types.ContentTypePNG, msg.ContentType)
	require.Equal(t, png, msg.Data)
	require.Equal(t, creator, msg.Creator)
	require.Equal(t, types.ContentLicense, msg.AcceptedContentLicense)
	msg, err = inscribeMsg(creator, write("zenith.bin", png), types.ContentTypePNG, types.ContentLicense)
	require.NoError(t, err)
	require.Equal(t, types.ContentTypePNG, msg.ContentType)
	_, err = inscribeMsg(creator, write("phoenix.bin", png), "", types.ContentLicense)
	require.ErrorContains(t, err, "content type")

	// The license is the sender's to state: nothing is filled in for them.
	for _, license := range []string{"", "cc0-1.0", "CC-BY-4.0"} {
		_, err = inscribeMsg(creator, write("aurora.png", png), "", license)
		require.ErrorContains(t, err, "accepted-content-license", license)
	}

	// A file the chain would refuse is refused here, and one past the
	// compiled ceiling is not read whole.
	_, err = inscribeMsg(creator, write("bad.png", []byte("not an image")), "", types.ContentLicense)
	require.ErrorContains(t, err, "cannot be inscribed")
	_, err = inscribeMsg(creator, write("huge.png", make([]byte, 4*int(types.HardMaxInscriptionBytes))), "", types.ContentLicense)
	require.ErrorIs(t, err, types.ErrInscriptionTooLarge)
	_, err = inscribeMsg(creator, filepath.Join(dir, "missing.png"), "", types.ContentLicense)
	require.Error(t, err)
}
