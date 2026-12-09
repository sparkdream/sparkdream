package keeper

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The list is read again when the file changes, and a file that stops being
// readable leaves the last list in force.
func TestInscriptionTakedownReload(t *testing.T) {
	old := takedownRecheck
	takedownRecheck = 0
	t.Cleanup(func() { takedownRecheck = old })

	first, second := strings.Repeat("a", 64), strings.Repeat("b", 64)
	path := filepath.Join(t.TempDir(), "list.txt")
	require.NoError(t, os.WriteFile(path, []byte(first+"\n"), 0o600))
	k := Keeper{late: &lateKeepers{takedown: &inscriptionTakedown{}}}
	require.NoError(t, k.SetInscriptionTakedownFile(path))
	td := k.late.takedown

	listed, err := td.withholds(first)
	require.NoError(t, err)
	require.True(t, listed)
	listed, err = td.withholds(second)
	require.NoError(t, err)
	require.False(t, listed)

	// The file gains an entry: the size changes, so it is read again.
	require.NoError(t, os.WriteFile(path, []byte(first+"\n"+second+"\n"), 0o600))
	listed, err = td.withholds(second)
	require.NoError(t, err)
	require.True(t, listed)

	// Same size, later modification time.
	require.NoError(t, os.WriteFile(path, []byte(second+"\n"+second+"\n"), 0o600))
	require.NoError(t, os.Chtimes(path, time.Now().Add(time.Hour), time.Now().Add(time.Hour)))
	listed, err = td.withholds(first)
	require.NoError(t, err)
	require.False(t, listed)

	// The file disappears: the last list stays, the error is reported once.
	require.NoError(t, os.Remove(path))
	listed, err = td.withholds(second)
	require.Error(t, err)
	require.True(t, listed)
	listed, err = td.withholds(second)
	require.NoError(t, err)
	require.True(t, listed)

	// It comes back and is read again.
	require.NoError(t, os.WriteFile(path, []byte(first+"\n"), 0o600))
	listed, err = td.withholds(first)
	require.NoError(t, err)
	require.True(t, listed)
	listed, err = td.withholds(second)
	require.NoError(t, err)
	require.False(t, listed)

	// Pointing the filter at a file that cannot be read fails and leaves
	// the list in force as it was.
	require.Error(t, k.SetInscriptionTakedownFile(filepath.Join(t.TempDir(), "missing.txt")))
	listed, err = td.withholds(first)
	require.NoError(t, err)
	require.True(t, listed)

	// Without a file nothing is withheld.
	require.NoError(t, k.SetInscriptionTakedownFile(""))
	listed, err = td.withholds(first)
	require.NoError(t, err)
	require.False(t, listed)
}
