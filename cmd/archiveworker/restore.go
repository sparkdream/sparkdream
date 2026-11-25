package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// fetchSources downloads the source release of every version the ranges
// name into dir, as source-<version>.tar.gz, and returns them by version. A
// version the archiver posted no release for is absent from the result.
func fetchSources(ctx context.Context, gw interface {
	reader
	graph
}, r *resolved, chainID, dir string, links []link, logf func(string, ...any)) (map[string]sourceLink, error) {
	wallets := r.wallets
	if len(wallets) == 0 {
		// No wallet was given: the one that signed the ranges vouches for
		// the code too.
		wallets = map[string]bool{links[len(links)-1].Owner: true}
	}
	var versions []string
	for _, v := range archiveVersions(links) {
		versions = append(versions, v.Name)
	}
	found, err := findSources(ctx, gw, chainID, versions, wallets)
	if err != nil {
		return nil, fmt.Errorf("looking for source releases: %w", err)
	}
	for _, v := range versions {
		s, ok := found[v]
		if !ok {
			logf("no source release for %s", v)
			continue
		}
		if err := download(ctx, gw, s.ID, filepath.Join(dir, sourceName(v)), s.SHA256, s.Size); err != nil {
			return nil, fmt.Errorf("source of %s: %w", v, err)
		}
		logf("ok: source of %s, commit %s (%s)", v, s.Commit, s.ID)
	}
	return found, nil
}

// mkdirPlain creates dir and its missing parents below root, refusing to
// pass through a symbolic link: every component must be a real directory.
func mkdirPlain(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s is outside %s", dir, root)
	}
	if rel == "." {
		return nil
	}
	at := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		switch {
		case errors.Is(err, os.ErrNotExist):
			if err := os.Mkdir(at, 0o755); err != nil {
				return err
			}
		case err != nil:
			return err
		case !info.IsDir():
			return fmt.Errorf("%s is not a directory", at)
		}
	}
	return nil
}

// unpack extracts a source release into dest. Every entry must sit under
// the release's own directory, and nothing is written through a symbolic
// link: no directory on an entry's path may be one, and an entry replaces a
// link of the same name instead of following it.
func unpack(tarball, dest, prefix string) error {
	f, err := os.Open(tarball)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(dest)
	if err != nil {
		return err
	}
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeXHeader {
			continue
		}
		name := filepath.Clean(filepath.FromSlash(hdr.Name))
		if filepath.IsAbs(name) || (name != prefix && !strings.HasPrefix(name, prefix+string(filepath.Separator))) {
			return fmt.Errorf("%s: entry %q is outside %s/", filepath.Base(tarball), hdr.Name, prefix)
		}
		target := filepath.Join(root, name)
		if err := mkdirPlain(root, filepath.Dir(target)); err != nil {
			return fmt.Errorf("%s: entry %q: %w", filepath.Base(tarball), hdr.Name, err)
		}
		if hdr.Typeflag != tar.TypeDir {
			if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
				if err := os.Remove(target); err != nil {
					return err
				}
			}
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := mkdirPlain(root, target); err != nil {
				return fmt.Errorf("%s: entry %q: %w", filepath.Base(tarball), hdr.Name, err)
			}
		case tar.TypeReg:
			mode := os.FileMode(0o644)
			if hdr.Mode&0o111 != 0 {
				mode = 0o755
			}
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, tr)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%s: entry %q has an unsupported type", filepath.Base(tarball), hdr.Name)
		}
	}
}

// build compiles the chain binary of one version from its unpacked source.
func build(ctx context.Context, goBin, srcDir, out string, s sourceLink, logFile io.Writer) error {
	const pkg = "github.com/cosmos/cosmos-sdk/version"
	ldflags := fmt.Sprintf("-X %s.Name=sparkdream -X %s.AppName=sparkdreamd -X %s.Version=%s -X %s.Commit=%s -X %s.BuildTags=%s",
		pkg, pkg, pkg, s.Version, pkg, s.Commit, pkg, s.BuildTags)
	args := []string{"build", "-mod=readonly"}
	if s.BuildTags != "" {
		args = append(args, "-tags", s.BuildTags)
	}
	args = append(args, "-ldflags", ldflags, "-o", out+".tmp", "./cmd/sparkdreamd")
	cmd := exec.CommandContext(ctx, goBin, args...)
	cmd.Dir = srcDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Run(); err != nil {
		return err
	}
	return os.Rename(out+".tmp", out)
}

var committedRe = regexp.MustCompile(`committed state.*\bheight=([0-9]+)`)
var upgradeRe = regexp.MustCompile(`UPGRADE .* NEEDED at height: ([0-9]+)`)
var completeRe = regexp.MustCompile(`Replay complete.*\bend_height=([0-9]+).*\bfinal_app_hash=([0-9A-Fa-f]+)`)

// replayResult is how one run of replay-from-archive ended.
type replayResult struct {
	ok       bool
	reached  int64 // the last block committed by this run, 0 if none
	endHash  string
	lastLine string
	// upgrade is the height this run said an upgrade is needed at, 0 if it
	// said no such thing.
	upgrade int64
}

// replayOnce runs one version's binary over the archive until it finishes
// or stops, copying its output to the log.
func replayOnce(ctx context.Context, binary, home, archive string, logFile io.Writer) (replayResult, error) {
	cmd := exec.CommandContext(ctx, binary, "replay-from-archive", "--home", home, "--archive-dir", archive, "--validate")
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return replayResult{}, err
	}
	var res replayResult
	done := make(chan struct{})
	go func() {
		defer close(done)
		rd := bufio.NewReaderSize(pr, 1<<20)
		for {
			line, err := rd.ReadString('\n')
			if strings.TrimSpace(line) != "" {
				if !strings.Contains(line, " DBG ") {
					_, _ = io.WriteString(logFile, line)
				}
				res.lastLine = strings.TrimSpace(line)
				if m := committedRe.FindStringSubmatch(line); m != nil {
					res.reached, _ = strconv.ParseInt(m[1], 10, 64)
				}
				if m := upgradeRe.FindStringSubmatch(line); m != nil {
					res.upgrade, _ = strconv.ParseInt(m[1], 10, 64)
				}
				if m := completeRe.FindStringSubmatch(line); m != nil {
					res.reached, _ = strconv.ParseInt(m[1], 10, 64)
					res.endHash = strings.ToUpper(m[2])
				}
			}
			if err != nil {
				return
			}
		}
	}()
	err := cmd.Wait()
	_ = pw.Close()
	<-done
	res.ok = err == nil
	return res, nil
}

// restoreNote is what restore keeps in its directory between runs, so that
// an interrupted restore goes on with the right binary.
type restoreNote struct {
	Version string `json:"version"` // the version replaying now
	Height  int64  `json:"height"`  // the last block known committed
	// Upgrade is the height of the last upgrade halt already passed on to
	// the next version. The file that announces a halt stays in the home,
	// so on its own it proves a halt only the first time; after that the
	// version has to say so itself.
	Upgrade int64 `json:"upgrade,omitempty"`
}

func restoreCmd(args []string) error {
	var src source
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	src.register(fs)
	dir := fs.String("dir", "", "working directory (required): the archive, the sources, the binaries built and the log go here")
	home := fs.String("home", "", "node home to rebuild (default: <dir>/home)")
	goBin := fs.String("go", "go", "the go command used to build the binaries")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *dir == "" {
		return errors.New("-dir is required")
	}
	work, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	if *home == "" {
		*home = filepath.Join(work, "home")
	}
	nodeHome, err := filepath.Abs(*home)
	if err != nil {
		return err
	}
	for _, d := range []string{work, filepath.Join(work, "bin"), filepath.Join(work, "src")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	say := func(f string, a ...any) { fmt.Printf(f+"\n", a...) }
	ctx := context.Background()
	r, err := src.resolve(ctx)
	if err != nil {
		return err
	}

	// 1. The blocks and the genesis.
	say("1/4 fetching the archive of %s", src.chainID)
	links, err := retrieve(ctx, r, src.chainID, work, say)
	if err != nil {
		return err
	}
	top := links[len(links)-1].To
	versions := archiveVersions(links)
	if len(versions) == 0 {
		return errors.New("the archive names no app version: it cannot say which code to replay with")
	}

	// 2. The code.
	say("2/4 fetching the source of %d version(s)", len(versions))
	sources, err := fetchSources(ctx, r.gw, r, src.chainID, work, links, say)
	if err != nil {
		return err
	}
	binary := func(v string) string { return filepath.Join(work, "bin", "sparkdreamd-"+v) }
	for _, v := range versions {
		if _, err := os.Stat(binary(v.Name)); err == nil {
			continue // built already, or put there by hand
		}
		if _, ok := sources[v.Name]; !ok {
			return fmt.Errorf("the archiver posted no source release for %s: build that version yourself and put the binary at %s",
				v.Name, filepath.Join(work, "bin", "sparkdreamd-"+v.Name))
		}
	}

	logPath := filepath.Join(work, "restore.log")
	logFile, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer logFile.Close()

	// 3. The binaries.
	say("3/4 building the binaries (log: %s)", logPath)
	for _, v := range versions {
		if _, err := os.Stat(binary(v.Name)); err == nil {
			say("ok: %s is already built", filepath.Base(binary(v.Name)))
			continue
		}
		srcRoot := filepath.Join(work, "src", v.Name)
		if err := unpack(filepath.Join(work, sourceName(v.Name)), srcRoot, sourcePrefix(v.Name)); err != nil {
			return err
		}
		fmt.Fprintf(logFile, "=== build %s ===\n", v.Name)
		if err := build(ctx, *goBin, filepath.Join(srcRoot, sourcePrefix(v.Name)), binary(v.Name), sources[v.Name], logFile); err != nil {
			return fmt.Errorf("building %s: %w (see %s)", v.Name, err, logPath)
		}
		say("ok: built %s", filepath.Base(binary(v.Name)))
	}

	// 4. The replay, each stretch of blocks with the version that produced it.
	notePath := filepath.Join(work, "restore.json")
	var note restoreNote
	if raw, err := os.ReadFile(notePath); err == nil {
		if err := json.Unmarshal(raw, &note); err != nil {
			return fmt.Errorf("%s: %w", notePath, err)
		}
	}
	saveNote := func() error {
		raw, err := json.Marshal(note)
		if err != nil {
			return err
		}
		return os.WriteFile(notePath, raw, 0o644)
	}
	idx := 0
	if _, err := os.Stat(filepath.Join(nodeHome, "data")); err == nil && note.Version != "" {
		idx = -1
		for i, v := range versions {
			if v.Name == note.Version {
				idx = i
			}
		}
		if idx < 0 {
			return fmt.Errorf("%s was being rebuilt with %s, which the archive does not name; remove it to start over", nodeHome, note.Version)
		}
		say("4/4 going on from block %d with %s", note.Height+1, note.Version)
	} else {
		if _, err := os.Stat(filepath.Join(nodeHome, "data")); err == nil {
			return fmt.Errorf("%s already holds a node this restore did not start; give an empty -home", nodeHome)
		}
		say("4/4 replaying blocks 1 to %d into %s", top, nodeHome)
		init := exec.CommandContext(ctx, binary(versions[0].Name), "init", "restore", "--chain-id", src.chainID, "--home", nodeHome)
		init.Stdout, init.Stderr = logFile, logFile
		if err := init.Run(); err != nil {
			return fmt.Errorf("init: %w (see %s)", err, logPath)
		}
		genesis, err := os.ReadFile(filepath.Join(work, "genesis.json"))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(nodeHome, "config", "genesis.json"), genesis, 0o644); err != nil {
			return err
		}
		note = restoreNote{Version: versions[0].Name}
		if err := saveNote(); err != nil {
			return err
		}
	}

	for {
		v := versions[idx].Name
		say("    replaying with %s ...", v)
		fmt.Fprintf(logFile, "=== replay with %s ===\n", v)
		res, err := replayOnce(ctx, binary(v), nodeHome, work, logFile)
		if err != nil {
			return err
		}
		if res.reached > note.Height {
			note.Height = res.reached
		}
		if res.ok {
			if err := saveNote(); err != nil {
				return err
			}
			if note.Height != top {
				return fmt.Errorf("the replay ended at block %d, the archive reaches %d (see %s)", note.Height, top, logPath)
			}
			say("")
			say("rebuilt %s through block %d, app hash %s", src.chainID, top, res.endHash)
			say("  node home: %s", nodeHome)
			say("  binary:    %s", binary(v))
			say("")
			say("If the network is running, add its peers to %s/config/config.toml and start the node:", nodeHome)
			say("  %s start --home %s", binary(v), nodeHome)
			say("It syncs the blocks after %d from them. If the network is gone, this state can only", top)
			say("continue under a new validator set (in-place-testnet, or export and a new genesis).")
			return nil
		}
		// A halt at an upgrade height: the next version carries on from it.
		var halt struct {
			Name   string `json:"name"`
			Height int64  `json:"height"`
		}
		raw, rerr := os.ReadFile(filepath.Join(nodeHome, "data", "upgrade-info.json"))
		halted := rerr == nil && json.Unmarshal(raw, &halt) == nil && note.Height == halt.Height-1 &&
			// A version that is not the one the upgrade waits for (a patch
			// release between two upgrades) halts at the same height
			// again: the next one is tried, as long as this one said so.
			(halt.Height > note.Upgrade || res.upgrade == halt.Height)
		if halted {
			if idx+1 >= len(versions) {
				return fmt.Errorf("the chain upgraded at block %d (%q) and the archive names no version after %s", halt.Height, halt.Name, v)
			}
			idx++
			note.Version, note.Upgrade = versions[idx].Name, halt.Height
			if err := saveNote(); err != nil {
				return err
			}
			say("    upgrade %q at block %d: %s stops here", halt.Name, halt.Height, v)
			continue
		}
		if err := saveNote(); err != nil {
			return err
		}
		return fmt.Errorf("replay with %s failed after block %d: %s (see %s)", v, note.Height, res.lastLine, logPath)
	}
}
