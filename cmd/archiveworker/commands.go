package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// lcdReader reads the chain's REST endpoint without a key, for the commands
// that only look.
type lcdReader struct {
	base string
	http *http.Client
}

func (c *lcdReader) GetJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("get %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("get %s: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		msg := string(raw)
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Errorf("get %s: status %d: %s", path, resp.StatusCode, msg)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("get %s: decode: %w", path, err)
	}
	return nil
}

func parse(fs *flag.FlagSet, args []string) error {
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return nil
}

// against checks a walked archive against the operator's checkpoint, when
// the walk started from one: the newest range must end at the checkpoint's
// height.
func (r *resolved) against(links []link) error {
	if r.checkpoint == nil {
		return nil
	}
	if top := links[len(links)-1]; top.To != r.checkpoint.Height {
		return fmt.Errorf("the checkpoint says the copy reaches block %d, but its transaction %s is the range ending at block %d",
			r.checkpoint.Height, top.ID, top.To)
	}
	return nil
}

func listCmd(args []string) error {
	var src source
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	src.register(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	ctx := context.Background()
	r, err := src.resolve(ctx)
	if err != nil {
		return err
	}
	links, err := walk(ctx, r.gw, r.newest, src.chainID, r.wallets)
	if err != nil {
		return err
	}
	if err := r.against(links); err != nil {
		return err
	}
	fmt.Printf("genesis  %s\n", links[0].Genesis)
	for _, l := range links {
		fmt.Printf("%d %d %s %s %d %s\n", l.From, l.To, l.ID, l.SHA256, l.Size, strings.Join(l.Versions, ","))
	}
	return nil
}

// checkGenesis reads the genesis transaction the ranges name and returns
// the hash its owner tagged it with.
func checkGenesis(ctx context.Context, gw reader, id, chainID string, wallets map[string]bool) (string, error) {
	tx, err := gw.Header(ctx, id)
	if err != nil {
		return "", fmt.Errorf("genesis transaction %s: %w", id, err)
	}
	if owner := tx.OwnerAddress(); len(wallets) > 0 && !wallets[owner] {
		return "", fmt.Errorf("genesis transaction %s is signed by %s, which is not one of the archiver's wallets", id, owner)
	}
	want := map[string]string{tagAppName: appName, tagChainID: chainID, tagKind: kindGenesis}
	for name, value := range want {
		if got, _ := tx.TagValue(name); got != value {
			return "", fmt.Errorf("genesis transaction %s: tag %s is %q, want %q", id, name, got, value)
		}
	}
	sum, _ := tx.TagValue(tagSHA256)
	if !sha256Re.MatchString(sum) {
		return "", fmt.Errorf("genesis transaction %s: no %s tag", id, tagSHA256)
	}
	return sum, nil
}

// retrieve downloads the whole archive into dir, laid out as a vault, and
// checks every range. With chain set, the last block of every range is also
// compared with the chain's. It returns the ranges.
func retrieve(ctx context.Context, r *resolved, chainID, dir string, logf func(string, ...any)) ([]link, error) {
	return retrieveFrom(ctx, r.gw, r, chainID, dir, logf)
}

// retrieveWith is retrieve over any gateway, without a log.
func retrieveWith(ctx context.Context, gw reader, r *resolved, chainID, dir string) ([]link, error) {
	return retrieveFrom(ctx, gw, r, chainID, dir, func(string, ...any) {})
}

func retrieveFrom(ctx context.Context, gw reader, r *resolved, chainID, dir string, logf func(string, ...any)) ([]link, error) {
	links, err := walk(ctx, gw, r.newest, chainID, r.wallets)
	if err != nil {
		return nil, err
	}
	if err := r.against(links); err != nil {
		return nil, err
	}
	logf("%d ranges, blocks 1 to %d, every link signed and in order", len(links), links[len(links)-1].To)

	genesisSum, err := checkGenesis(ctx, gw, links[0].Genesis, chainID, r.wallets)
	if err != nil {
		return nil, err
	}
	if err := download(ctx, gw, links[0].Genesis, filepath.Join(dir, "genesis.json"), genesisSum, 0); err != nil {
		return nil, fmt.Errorf("genesis: %w", err)
	}

	var sums strings.Builder
	prevHash := ""
	for _, l := range links {
		n, err := gw.Confirmations(ctx, l.ID)
		if err != nil {
			return nil, fmt.Errorf("range %d to %d (%s): %w", l.From, l.To, l.ID, err)
		}
		if n < 1 {
			return nil, fmt.Errorf("range %d to %d (%s) is not mined", l.From, l.To, l.ID)
		}
		path := filepath.Join(dir, rangeName(l.From, l.To))
		if err := download(ctx, gw, l.ID, path, l.SHA256, l.Size); err != nil {
			return nil, fmt.Errorf("range %d to %d: %w", l.From, l.To, err)
		}
		last, err := checkRangeFile(path, chainID, l.From, l.To, prevHash)
		if err != nil {
			return nil, err
		}
		if r.chain != nil {
			want, err := chainBlockHash(ctx, r.chain, l.To)
			if err != nil {
				return nil, err
			}
			if !strings.EqualFold(want, last) {
				return nil, fmt.Errorf("range %d to %d (%s): block %d has hash %s, the chain has %s", l.From, l.To, l.ID, l.To, last, want)
			}
		}
		prevHash = last
		fmt.Fprintf(&sums, "%s  %s\n", l.SHA256, rangeName(l.From, l.To))
		logf("ok: blocks %d to %d (%s)", l.From, l.To, l.ID)
	}

	// The two files archive-mirror reads beside the ranges.
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums.String()), 0o644); err != nil {
		return nil, err
	}
	var versions strings.Builder
	for _, v := range archiveVersions(links) {
		fmt.Fprintf(&versions, "%s %d\n", v.Name, v.Seen)
	}
	if versions.Len() > 0 {
		if err := os.WriteFile(filepath.Join(dir, "VERSIONS"), []byte(versions.String()), 0o644); err != nil {
			return nil, err
		}
	}
	return links, nil
}

func fetchCmd(args []string) error {
	var src source
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	src.register(fs)
	dir := fs.String("dir", "", "directory to download into (required); files already there with the right hash are kept")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *dir == "" {
		return errors.New("-dir is required")
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	ctx := context.Background()
	r, err := src.resolve(ctx)
	if err != nil {
		return err
	}
	say := func(f string, a ...any) { fmt.Printf(f+"\n", a...) }
	links, err := retrieve(ctx, r, src.chainID, *dir, say)
	if err != nil {
		return err
	}
	if _, err := fetchSources(ctx, r.gw, r, src.chainID, *dir, links, say); err != nil {
		return err
	}
	fmt.Printf("fetched blocks 1 to %d into %s\n", links[len(links)-1].To, *dir)
	return nil
}

func verifyCmd(args []string) error {
	var src source
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	src.register(fs)
	vault := fs.String("vault", "", "also compare every range's hash with this vault's SHA256SUMS, and the genesis with its genesis.json")
	keep := fs.String("dir", "", "keep the downloaded files here (default: a temporary directory, removed afterwards)")
	if err := parse(fs, args); err != nil {
		return err
	}
	ctx := context.Background()
	r, err := src.resolve(ctx)
	if err != nil {
		return err
	}
	dir := *keep
	if dir == "" {
		tmp, err := os.MkdirTemp("", "archiveworker-verify-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		dir = tmp
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	links, err := retrieve(ctx, r, src.chainID, dir, func(f string, a ...any) { fmt.Printf(f+"\n", a...) })
	if err != nil {
		return err
	}
	if *vault != "" {
		ranges, err := vaultRanges(*vault)
		if err != nil {
			return err
		}
		for i, l := range links {
			if i >= len(ranges) {
				return fmt.Errorf("the vault ends before range %d to %d", l.From, l.To)
			}
			if ranges[i].From != l.From || ranges[i].To != l.To || ranges[i].SHA256 != l.SHA256 {
				return fmt.Errorf("range %d to %d (%s) is not the vault's %s", l.From, l.To, l.ID, filepath.Base(ranges[i].Path))
			}
		}
		mine, _, err := fileSHA256(filepath.Join(*vault, "genesis.json"))
		if err != nil {
			return err
		}
		theirs, _, err := fileSHA256(filepath.Join(dir, "genesis.json"))
		if err != nil {
			return err
		}
		if mine != theirs {
			return errors.New("the archive's genesis is not the vault's")
		}
		fmt.Println("ok: every range and the genesis are the vault's")
	}
	what := "structure and block hashes as archived"
	if r.chain != nil {
		what = "structure, block hashes as archived, and the last block of every range against the chain"
	}
	fmt.Printf("verified blocks 1 to %d: %s. Replaying them (archive-mirror rebuild) is the full proof.\n", links[len(links)-1].To, what)
	return nil
}
