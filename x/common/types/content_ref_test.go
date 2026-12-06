package types

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseContentRef(t *testing.T) {
	ref, err := ParseContentRef("artifact/token/3/17")
	require.NoError(t, err)
	require.Equal(t, "artifact/token", ref.KindKey())
	require.Equal(t, []uint64{3, 17}, ref.IDs)
	require.Equal(t, "artifact/token/3/17", ref.String())

	for _, bad := range []string{
		"", "blog", "blog/post", "blog/post/", "blog/post/01", "blog/post/+1", "blog/post/-1",
		"blog/post/1 ", "Blog/post/1", "blog/Post/1", "blog//1", "/post/1", "blog/post/1/",
		"blog/post/x", "blog/post/18446744073709551616", "rep/jury/sprkdrm1abc",
		"blog/post/" + strings.Repeat("1", MaxContentRefLength),
	} {
		_, err := ParseContentRef(bad)
		require.Error(t, err, bad)
	}
}

func TestParseCanonicalID(t *testing.T) {
	id, ok := ParseCanonicalID("0")
	require.True(t, ok)
	require.Zero(t, id)
	for _, bad := range []string{"", "00", "007", "+7", " 7", "7 ", "0x7"} {
		_, ok := ParseCanonicalID(bad)
		require.False(t, ok, bad)
	}
}
