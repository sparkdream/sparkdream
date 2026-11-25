package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"sparkdream/tools/arweave"
	servicetypes "sparkdream/x/service/types"
)

// The layout of the archive on Arweave (deploy/docs/archival-strategy.md,
// "Chain archiver"). One transaction per complete range of blocks, each
// naming the one before it, and one for the genesis file. Tags are covered
// by the transaction's signature, so the id of the newest range fixes every
// range behind it.
const (
	tagAppName     = "App-Name"
	tagChainID     = "Chain-ID"
	tagKind        = "Archive-Kind"
	tagFormat      = "Archive-Format"
	tagFrom        = "Block-Range-From"
	tagTo          = "Block-Range-To"
	tagSHA256      = "Content-SHA256"
	tagPrev        = "Prev-Range"
	tagGenesis     = "Genesis"
	tagVersions    = "App-Version"
	tagContentType = "Content-Type"

	appName       = "sparkdream-block-archive"
	archiveFormat = "1"
	kindBlocks    = "blocks"
	kindGenesis   = "genesis"
	kindSource    = "source"

	tagCommit    = "Source-Commit"
	tagBuildTags = "Build-Tags"

	rangeBlocks = servicetypes.ChainArchiverRangeBlocks
)

// rangeFile is one complete range in the vault.
type rangeFile struct {
	From, To int64
	Path     string
	SHA256   string // as pinned in SHA256SUMS
}

var rangeNameRe = regexp.MustCompile(`^blocks_([0-9]+)_to_([0-9]+)\.jsonl\.gz$`)

func rangeName(from, to int64) string {
	return fmt.Sprintf("blocks_%d_to_%d.jsonl.gz", from, to)
}

// vaultRanges returns the complete ranges of a vault that archive-mirror has
// checked and pinned in SHA256SUMS, from block 1 without a gap. A range that
// is not pinned, or that comes after a gap, is not returned: nothing
// unchecked is ever posted.
func vaultRanges(dir string) ([]rangeFile, error) {
	f, err := os.Open(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return nil, fmt.Errorf("vault %s: %w (run archive-mirror sync first)", dir, err)
	}
	defer f.Close()
	var all []rangeFile
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		m := rangeNameRe.FindStringSubmatch(name)
		if m == nil || len(fields[0]) != 64 {
			continue
		}
		from, err1 := strconv.ParseInt(m[1], 10, 64)
		to, err2 := strconv.ParseInt(m[2], 10, 64)
		if err1 != nil || err2 != nil || to < from {
			continue
		}
		all = append(all, rangeFile{From: from, To: to, Path: filepath.Join(dir, name), SHA256: strings.ToLower(fields[0])})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool { return all[i].From < all[j].From })
	var out []rangeFile
	next := int64(1)
	for _, r := range all {
		if r.From != next {
			break
		}
		if _, err := os.Stat(r.Path); err != nil {
			break
		}
		out = append(out, r)
		next = r.To + 1
	}
	return out, nil
}

// version is one line of the vault's VERSIONS file: an app version and the
// height at which a sync first saw the chain report it. The chain switched
// to it at or before that height.
type version struct {
	Name string
	Seen int64
}

func vaultVersions(dir string) ([]version, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "VERSIONS"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []version
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		v := version{Name: fields[0]}
		if len(fields) > 1 {
			v.Seen, _ = strconv.ParseInt(fields[1], 10, 64)
		}
		out = append(out, v)
	}
	return out, nil
}

// versionsFor returns the versions that may have produced blocks of a range,
// oldest first. The switch to a version happened at or before the height it
// was first seen at, and a sync sees it well within one range, so a version
// is left out only when the next one was seen before the range began, or
// when it was itself first seen more than a range after the end. The first
// version listed ran from block 1, whatever height a vault started late
// first saw it at, and a height of 0 (a line added by hand) is unknown and
// leaves nothing out.
func versionsFor(all []version, from, to int64) []string {
	var out []string
	for i, v := range all {
		if i > 0 && v.Seen > to+rangeBlocks {
			continue
		}
		if i+1 < len(all) && all[i+1].Seen <= from && all[i+1].Seen > 0 {
			continue
		}
		out = append(out, v.Name)
	}
	return out
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func baseTags(chainID, kind, sha string) []arweave.Tag {
	return []arweave.Tag{
		arweave.NewTag(tagAppName, appName),
		arweave.NewTag(tagChainID, chainID),
		arweave.NewTag(tagKind, kind),
		arweave.NewTag(tagFormat, archiveFormat),
		arweave.NewTag(tagSHA256, sha),
	}
}

func genesisTags(chainID, sha string) []arweave.Tag {
	return append(baseTags(chainID, kindGenesis, sha), arweave.NewTag(tagContentType, "application/json"))
}

func rangeTags(chainID string, r rangeFile, prev, genesis string, versions []string) []arweave.Tag {
	tags := append(baseTags(chainID, kindBlocks, r.SHA256),
		arweave.NewTag(tagContentType, "application/gzip"),
		arweave.NewTag(tagFrom, strconv.FormatInt(r.From, 10)),
		arweave.NewTag(tagTo, strconv.FormatInt(r.To, 10)),
		arweave.NewTag(tagGenesis, genesis),
	)
	if prev != "" {
		tags = append(tags, arweave.NewTag(tagPrev, prev))
	}
	if len(versions) > 0 {
		tags = append(tags, arweave.NewTag(tagVersions, strings.Join(versions, ",")))
	}
	return tags
}

// A source release is the code of one app version: the output of
// `git archive --format=tar.gz --prefix=sparkdream-<version>/ <tag>`, posted
// by the archiver so that the wallet that vouches for the blocks also
// vouches for the code that replays them. App-Version carries exactly one
// version on these.
func sourceTags(chainID, version, commit, buildTags, sha string) []arweave.Tag {
	tags := append(baseTags(chainID, kindSource, sha),
		arweave.NewTag(tagContentType, "application/gzip"),
		arweave.NewTag(tagVersions, version),
		arweave.NewTag(tagCommit, commit),
	)
	if buildTags != "" {
		tags = append(tags, arweave.NewTag(tagBuildTags, buildTags))
	}
	return tags
}

var versionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,63}$`)

func sourceName(version string) string { return "source-" + version + ".tar.gz" }

// sourcePrefix is the directory a source release unpacks into.
func sourcePrefix(version string) string { return "sparkdream-" + version }

// link is one range of the archive as its Arweave transaction describes it.
type link struct {
	ID       string
	From, To int64
	SHA256   string
	Size     int64
	Prev     string
	Genesis  string
	Versions []string
	Owner    string
}

// reader is what reading the archive needs from an Arweave gateway.
type reader interface {
	Header(ctx context.Context, id string) (*arweave.Transaction, error)
	Confirmations(ctx context.Context, id string) (int64, error)
	DataTo(ctx context.Context, id string, w io.Writer, limit int64) (int64, error)
}

var sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

// readLink fetches one range transaction and checks what it says about
// itself. The header's signature was checked by the gateway client, so the
// tags are the owner's words.
func readLink(ctx context.Context, gw reader, id, chainID string, wallets map[string]bool) (link, error) {
	tx, err := gw.Header(ctx, id)
	if err != nil {
		return link{}, fmt.Errorf("range transaction %s: %w", id, err)
	}
	l := link{ID: id, Owner: tx.OwnerAddress()}
	if len(wallets) > 0 && !wallets[l.Owner] {
		return l, fmt.Errorf("range transaction %s is signed by %s, which is not one of the archiver's wallets", id, l.Owner)
	}
	want := map[string]string{tagAppName: appName, tagChainID: chainID, tagKind: kindBlocks, tagFormat: archiveFormat}
	for name, value := range want {
		if got, _ := tx.TagValue(name); got != value {
			return l, fmt.Errorf("range transaction %s: tag %s is %q, want %q", id, name, got, value)
		}
	}
	num := func(name string) (int64, error) {
		s, _ := tx.TagValue(name)
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 1 {
			return 0, fmt.Errorf("range transaction %s: tag %s is %q", id, name, s)
		}
		return n, nil
	}
	if l.From, err = num(tagFrom); err != nil {
		return l, err
	}
	if l.To, err = num(tagTo); err != nil {
		return l, err
	}
	if l.To < l.From {
		return l, fmt.Errorf("range transaction %s: blocks %d to %d", id, l.From, l.To)
	}
	if l.SHA256, _ = tx.TagValue(tagSHA256); !sha256Re.MatchString(l.SHA256) {
		return l, fmt.Errorf("range transaction %s: no %s tag", id, tagSHA256)
	}
	if l.Size, err = strconv.ParseInt(tx.DataSize, 10, 64); err != nil || l.Size < 1 {
		return l, fmt.Errorf("range transaction %s: data size %q", id, tx.DataSize)
	}
	if l.Genesis, _ = tx.TagValue(tagGenesis); !arweave.ValidID(l.Genesis) {
		return l, fmt.Errorf("range transaction %s: no %s tag", id, tagGenesis)
	}
	l.Prev, _ = tx.TagValue(tagPrev)
	switch {
	case l.From == 1 && l.Prev != "":
		return l, fmt.Errorf("range transaction %s starts at block 1 and names a range before it", id)
	case l.From > 1 && !arweave.ValidID(l.Prev):
		return l, fmt.Errorf("range transaction %s starts at block %d and names no range before it", id, l.From)
	}
	if v, ok := tx.TagValue(tagVersions); ok && v != "" {
		l.Versions = strings.Split(v, ",")
	}
	return l, nil
}

// walk follows the links from the newest range back to block 1 and returns
// the ranges oldest first. It fails unless they cover every block from 1
// through the newest range's end, name one genesis, and (when wallets is not
// empty) are all signed by one of those wallets.
func walk(ctx context.Context, gw reader, newest, chainID string, wallets map[string]bool) ([]link, error) {
	var out []link
	id := newest
	seen := map[string]bool{}
	for {
		if seen[id] {
			return nil, fmt.Errorf("the links loop at %s", id)
		}
		seen[id] = true
		l, err := readLink(ctx, gw, id, chainID, wallets)
		if err != nil {
			return nil, err
		}
		if n := len(out); n > 0 {
			later := out[n-1]
			if l.To != later.From-1 {
				return nil, fmt.Errorf("range %d to %d names %s before it, which ends at block %d", later.From, later.To, id, l.To)
			}
			if l.Genesis != later.Genesis {
				return nil, fmt.Errorf("ranges %s and %s name different genesis transactions", id, later.ID)
			}
		}
		out = append(out, l)
		if l.From == 1 {
			break
		}
		id = l.Prev
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// archiveVersions is the list of app versions the ranges name, oldest first,
// each with the first block of the first range that names it.
func archiveVersions(links []link) []version {
	var out []version
	seen := map[string]bool{}
	for _, l := range links {
		for _, v := range l.Versions {
			if !seen[v] {
				seen[v] = true
				out = append(out, version{Name: v, Seen: l.From})
			}
		}
	}
	return out
}

// download writes a transaction's data to path and checks its length and
// hash. A file already there with the right hash is kept.
func download(ctx context.Context, gw reader, id, path, wantSHA string, size int64) error {
	if got, n, err := fileSHA256(path); err == nil && got == wantSHA && (size == 0 || n == size) {
		return nil
	}
	tmp := path + ".part"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	h := sha256.New()
	limit := size
	if limit == 0 {
		limit = 1 << 30
	}
	n, err := gw.DataTo(ctx, id, io.MultiWriter(f, h), limit)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && size != 0 && n != size {
		err = fmt.Errorf("the gateway served %d bytes of %d", n, size)
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != wantSHA {
		err = errors.New("the gateway serves bytes with another hash")
	}
	if err != nil {
		if rerr := os.Remove(tmp); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			return fmt.Errorf("transaction %s: %w (and %v)", id, err, rerr)
		}
		return fmt.Errorf("transaction %s: %w", id, err)
	}
	return os.Rename(tmp, path)
}

// blockRecord is the part of one archived block (a line of a range file)
// that the checks read.
type blockRecord struct {
	BlockID struct {
		Hash string `json:"hash"`
	} `json:"block_id"`
	Block struct {
		Header struct {
			Height      string `json:"height"`
			ChainID     string `json:"chain_id"`
			LastBlockID struct {
				Hash string `json:"hash"`
			} `json:"last_block_id"`
		} `json:"header"`
	} `json:"block"`
}

// checkRangeFile reads a range file and checks that it holds exactly the
// blocks from..to of the chain, one per line and in order, and that each
// block names the hash of the one before it. prevHash is the hash of block
// from-1 ("" when unknown or from is 1). It returns the hash of block to.
//
// This is a check of structure and of the chain of hashes as the file states
// them. It does not recompute a block's hash from its contents; replaying
// the archive (archive-mirror rebuild) is what proves the contents.
func checkRangeFile(path, chainID string, from, to int64, prevHash string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("%s: not gzip: %w", filepath.Base(path), err)
	}
	dec := json.NewDecoder(zr)
	want := from
	for {
		var rec blockRecord
		err := dec.Decode(&rec)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("%s: at block %d: %w", filepath.Base(path), want, err)
		}
		height, err := strconv.ParseInt(rec.Block.Header.Height, 10, 64)
		if err != nil || height != want {
			return "", fmt.Errorf("%s: holds block %q where block %d belongs", filepath.Base(path), rec.Block.Header.Height, want)
		}
		if want > to {
			return "", fmt.Errorf("%s: holds blocks past %d", filepath.Base(path), to)
		}
		if rec.Block.Header.ChainID != chainID {
			return "", fmt.Errorf("%s: block %d is of chain %q", filepath.Base(path), want, rec.Block.Header.ChainID)
		}
		if rec.BlockID.Hash == "" {
			return "", fmt.Errorf("%s: block %d has no hash", filepath.Base(path), want)
		}
		if prevHash != "" && !strings.EqualFold(rec.Block.Header.LastBlockID.Hash, prevHash) {
			return "", fmt.Errorf("%s: block %d does not follow block %d", filepath.Base(path), want, want-1)
		}
		prevHash = rec.BlockID.Hash
		want++
	}
	if want != to+1 {
		return "", fmt.Errorf("%s: ends at block %d, not %d", filepath.Base(path), want-1, to)
	}
	return prevHash, nil
}

// latestQuery lists the newest archive ranges a wallet posted.
const latestQuery = `query($owners: [String!], $tags: [TagFilter!]) {
  transactions(owners: $owners, tags: $tags, first: 100, sort: HEIGHT_DESC) {
    edges { node { id block { height } tags { name value } } }
  }
}`

type graph interface {
	GraphQL(ctx context.Context, query string, variables map[string]any, out any) error
}

// index is a gateway's transaction index and its status endpoint.
type index interface {
	graph
	Confirmations(ctx context.Context, id string) (int64, error)
}

// latestByOwner asks the gateway's index for the newest range a wallet
// posted for a chain and that is mined (the index also lists transactions
// still waiting for a block). This is how an archive is found when the
// chain that pointed to it is gone. The index is only a hint: the caller walks and
// checks the links from the id returned.
func latestByOwner(ctx context.Context, gw index, owner, chainID string, minConfirmations int64) (string, error) {
	var out struct {
		Transactions struct {
			Edges []struct {
				Node struct {
					ID    string `json:"id"`
					Block *struct {
						Height int64 `json:"height"`
					} `json:"block"`
					Tags []struct {
						Name  string `json:"name"`
						Value string `json:"value"`
					} `json:"tags"`
				} `json:"node"`
			} `json:"edges"`
		} `json:"transactions"`
	}
	tag := func(name, value string) map[string]any {
		return map[string]any{"name": name, "values": []string{value}}
	}
	vars := map[string]any{
		"owners": []string{owner},
		"tags":   []any{tag(tagAppName, appName), tag(tagChainID, chainID), tag(tagKind, kindBlocks), tag(tagFormat, archiveFormat)},
	}
	if err := gw.GraphQL(ctx, latestQuery, vars, &out); err != nil {
		return "", err
	}
	type candidate struct {
		id string
		to int64
	}
	var found []candidate
	for _, e := range out.Transactions.Edges {
		if e.Node.Block == nil || !arweave.ValidID(e.Node.ID) {
			continue // not mined yet
		}
		for _, t := range e.Node.Tags {
			if t.Name != tagTo {
				continue
			}
			if to, err := strconv.ParseInt(t.Value, 10, 64); err == nil && to > 0 {
				found = append(found, candidate{e.Node.ID, to})
			}
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].to > found[j].to })
	// The newest range may have been mined a moment ago: its data is not
	// served yet, and the archiver itself does not count it before it has
	// its confirmations. Take the newest one that has them.
	for _, c := range found {
		if n, err := gw.Confirmations(ctx, c.id); err == nil && n >= minConfirmations {
			return c.id, nil
		}
	}
	return "", fmt.Errorf("the gateway lists no archive range of %s posted by %s with %d confirmations", chainID, owner, minConfirmations)
}

// sourceLink is one source release as its transaction describes it.
type sourceLink struct {
	ID        string
	Version   string
	SHA256    string
	Size      int64
	Commit    string
	BuildTags string
	Owner     string
}

const sourcesQuery = `query($owners: [String!], $tags: [TagFilter!]) {
  transactions(owners: $owners, tags: $tags, first: 100, sort: HEIGHT_ASC) {
    edges { node { id } }
  }
}`

// readSource fetches one source release and checks what it says about
// itself: signed by one of the wallets, for this chain and this version.
func readSource(ctx context.Context, gw reader, id, chainID, version string, wallets map[string]bool) (sourceLink, error) {
	tx, err := gw.Header(ctx, id)
	if err != nil {
		return sourceLink{}, err
	}
	s := sourceLink{ID: id, Version: version, Owner: tx.OwnerAddress()}
	if !wallets[s.Owner] {
		return s, fmt.Errorf("signed by %s, not one of the archiver's wallets", s.Owner)
	}
	want := map[string]string{tagAppName: appName, tagChainID: chainID, tagKind: kindSource, tagFormat: archiveFormat, tagVersions: version}
	for name, value := range want {
		if got, _ := tx.TagValue(name); got != value {
			return s, fmt.Errorf("tag %s is %q, want %q", name, got, value)
		}
	}
	if s.SHA256, _ = tx.TagValue(tagSHA256); !sha256Re.MatchString(s.SHA256) {
		return s, fmt.Errorf("no %s tag", tagSHA256)
	}
	if s.Size, err = strconv.ParseInt(tx.DataSize, 10, 64); err != nil || s.Size < 1 {
		return s, fmt.Errorf("data size %q", tx.DataSize)
	}
	s.Commit, _ = tx.TagValue(tagCommit)
	s.BuildTags, _ = tx.TagValue(tagBuildTags)
	n, err := gw.Confirmations(ctx, id)
	if err != nil {
		return s, err
	}
	if n < 1 {
		return s, errors.New("not mined")
	}
	return s, nil
}

// findSources asks the gateway's index for the source releases the wallets
// posted for a chain and returns, per version, the first one that checks
// out. The index only proposes ids: every release returned was fetched and
// its signature verified. A version with no release is absent from the
// result.
func findSources(ctx context.Context, gw interface {
	reader
	graph
}, chainID string, versions []string, wallets map[string]bool) (map[string]sourceLink, error) {
	out := map[string]sourceLink{}
	if len(versions) == 0 || len(wallets) == 0 {
		return out, nil
	}
	owners := make([]string, 0, len(wallets))
	for w := range wallets {
		owners = append(owners, w)
	}
	sort.Strings(owners)
	tag := func(name string, values ...string) map[string]any {
		return map[string]any{"name": name, "values": values}
	}
	for _, v := range versions {
		if !versionRe.MatchString(v) {
			return nil, fmt.Errorf("the archive names a version %q that is not a version", v)
		}
		var resp struct {
			Transactions struct {
				Edges []struct {
					Node struct {
						ID string `json:"id"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"transactions"`
		}
		vars := map[string]any{
			"owners": owners,
			"tags": []any{tag(tagAppName, appName), tag(tagChainID, chainID), tag(tagKind, kindSource),
				tag(tagFormat, archiveFormat), tag(tagVersions, v)},
		}
		if err := gw.GraphQL(ctx, sourcesQuery, vars, &resp); err != nil {
			return nil, err
		}
		for _, e := range resp.Transactions.Edges {
			if !arweave.ValidID(e.Node.ID) {
				continue
			}
			s, err := readSource(ctx, gw, e.Node.ID, chainID, v, wallets)
			if err != nil {
				continue // another candidate may check out
			}
			out[v] = s
			break
		}
	}
	return out, nil
}
