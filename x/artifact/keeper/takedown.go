package keeper

import (
	"fmt"
	"os"
	"sync"
	"time"

	"sparkdream/tools/contentscan"
)

// takedownRecheck is how often a body query looks at the list file again.
var takedownRecheck = 10 * time.Second

// inscriptionTakedown is one node's own list of files it does not serve.
//
// It is not chain state and never part of consensus: no transaction reads
// it, the record of an inscription and every token that shows it stay as
// they are, and another node may serve the same bytes. It only decides what
// this node's Query/InscriptionBody answers, so an operator can follow the
// law where the node runs. The file is a scanner's takedown-hashes.json or
// plain lines of hex sha256 (contentscan.LoadHashList), read again when it
// changes on disk.
type inscriptionTakedown struct {
	mu      sync.Mutex
	path    string
	list    *contentscan.HashList
	modTime time.Time
	size    int64
	checked time.Time
	lastErr string
}

// SetInscriptionTakedownFile makes this node withhold, in
// Query/InscriptionBody, every inscription whose hash is in the file at
// path. An empty path turns the filter off. A file that cannot be read at
// start is an error, so a node never runs believing it filters when it does
// not. A failed call changes nothing: the filter that was in force stays.
func (k Keeper) SetInscriptionTakedownFile(path string) error {
	t := k.late.takedown
	t.mu.Lock()
	defer t.mu.Unlock()
	if path == "" {
		t.path, t.list, t.lastErr = "", nil, ""
		return nil
	}
	if err := t.load(path); err != nil {
		return fmt.Errorf("inscription takedown file: %w", err)
	}
	t.path, t.lastErr = path, ""
	t.checked = time.Now() //nolint:forbidigo // node-local query filter, never read in consensus execution
	return nil
}

// load reads the file at path and, only when that succeeds, makes it the
// list in force. The caller holds the lock.
func (t *inscriptionTakedown) load(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	list, err := contentscan.LoadHashList(path, "")
	if err != nil {
		return err
	}
	t.list, t.modTime, t.size = list, info.ModTime(), info.Size()
	return nil
}

// withholds reports whether this node does not serve the file with this
// hash. When the file changed and can no longer be read, the last list that
// loaded stays in force; the error is returned once per distinct failure so
// the caller can log it.
func (t *inscriptionTakedown) withholds(hash string) (bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.path == "" {
		return false, nil
	}
	var reloadErr error
	now := time.Now() //nolint:forbidigo // node-local query filter, never read in consensus execution
	if now.Sub(t.checked) >= takedownRecheck {
		t.checked = now
		info, err := os.Stat(t.path)
		if err == nil && (!info.ModTime().Equal(t.modTime) || info.Size() != t.size) {
			err = t.load(t.path)
		}
		switch {
		case err == nil:
			t.lastErr = ""
		case err.Error() != t.lastErr:
			t.lastErr = err.Error()
			reloadErr = err
		}
	}
	_, listed := t.list.Lookup(hash)
	return listed, reloadErr
}
