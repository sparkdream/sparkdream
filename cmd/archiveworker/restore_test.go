package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sparkdream/tools/arweave"
)

func clientFor(url string) *arweave.Client { return arweave.NewClient(url) }

// newStranger posts a source release for a version, mined, signed by a
// wallet that is not the archiver's, and returns that wallet's address.
func newStranger(t *testing.T, r *rig, version string) (string, error) {
	t.Helper()
	w, err := arweave.GenerateWallet(2048)
	if err != nil {
		return "", err
	}
	tags := sourceTags(testChainID, version, strings.Repeat("c", 40), "", strings.Repeat("a", 64))
	tx, err := arweave.NewDataTx([]byte("not the code"), tags, base64.RawURLEncoding.EncodeToString(make([]byte, 48)), "1")
	if err != nil {
		return "", err
	}
	if err := w.Sign(tx); err != nil {
		return "", err
	}
	if err := r.gw.Submit(context.Background(), tx); err != nil {
		return "", err
	}
	r.gw.confs[tx.ID] = 10
	return w.Address(), nil
}

type tarEntry struct{ name, body, link string }

func writeTarGz(t *testing.T, path string, entries []tarEntry) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := gzip.NewWriter(f)
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if e.link != "" {
			hdr.Typeflag, hdr.Linkname, hdr.Size = tar.TypeSymlink, e.link, 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// stubNode is a stand-in for sparkdreamd that behaves as the real one does
// where restore looks: init, and replay-from-archive resuming from the
// home's height, halting at an upgrade height with data/upgrade-info.json
// written, and failing on the app hash when it replays blocks older than
// itself. first is the first height it can replay, halt the upgrade height
// it stops at (0: none).
func stubNode(version string, first, halt int) string {
	return fmt.Sprintf(`#!/bin/bash
VERSION=%s; FIRST=%d; HALT=%d
cmd="$1"; shift
home=""; dir=""
while [ $# -gt 0 ]; do
    case "$1" in
        --home) home="$2"; shift 2 ;;
        --archive-dir) dir="$2"; shift 2 ;;
        *) shift ;;
    esac
done
case "$cmd" in
    init) mkdir -p "$home/config" "$home/data"; echo 0 > "$home/data/height" ;;
    replay-from-archive)
        h=$(cat "$home/data/height")
        last=$(ls "$dir" | sed -n 's/^blocks_[0-9]*_to_\([0-9]*\)\.jsonl\.gz$/\1/p' | sort -n | tail -n 1)
        while [ "$h" -lt "$last" ]; do
            next=$(( h + 1 ))
            if [ "$next" -lt "$FIRST" ]; then
                echo "failed to apply block $next: wrong Block.Header.AppHash.  Expected AA, got BB"
                exit 1
            fi
            if [ "$HALT" -gt 0 ] && [ "$next" -ge "$HALT" ]; then
                echo "{\"name\":\"test-upgrade\",\"height\":$HALT}" > "$home/data/upgrade-info.json"
                echo "ERR UPGRADE \"test-upgrade\" NEEDED at height: $HALT"
                exit 1
            fi
            h=$next
            echo "$h" > "$home/data/height"
            echo "INF committed state block_app_hash=AB$h height=$h module=state"
        done
        echo "INF Replay complete end_height=$h final_app_hash=AB$h"
        ;;
esac
`, version, first, halt)
}

// fakeGo stands in for the go command: "building" a version copies the stub
// its source carries to the output path, and records the arguments.
const fakeGo = `#!/bin/bash
out=""
echo "$PWD :: $*" >> "$FAKE_GO_LOG"
while [ $# -gt 0 ]; do
    if [ "$1" = "-o" ]; then out="$2"; fi
    shift
done
cp ./cmd/sparkdreamd/stub.sh "$out" && chmod +x "$out"
`

func run(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=phoenix", "GIT_AUTHOR_EMAIL=phoenix@example.invalid",
		"GIT_COMMITTER_NAME=phoenix", "GIT_COMMITTER_EMAIL=phoenix@example.invalid")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
}

// sourceRepo is a git repository whose tags v1, v1b and v2 each carry the
// stub node of that version: v1 replays up to an upgrade at block 6, v2
// from it; v1b is a patch release of v1, which halts at that upgrade too.
func sourceRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q")
	stub := filepath.Join(repo, "cmd", "sparkdreamd", "stub.sh")
	if err := os.MkdirAll(filepath.Dir(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		name        string
		first, halt int
	}{{"v1", 1, 6}, {"v1b", 1, 6}, {"v2", 6, 0}} {
		if err := os.WriteFile(stub, []byte(stubNode(v.name, v.first, v.halt)), 0o755); err != nil {
			t.Fatal(err)
		}
		run(t, repo, "git", "add", "-A")
		run(t, repo, "git", "commit", "-q", "-m", v.name)
		run(t, repo, "git", "tag", v.name)
	}
	return repo
}

// The whole way, as someone with nothing but the wallet address does it: the
// worker posts the blocks and the source of both versions; restore finds
// them by owner, builds each version from its source and replays the blocks
// across the upgrade into a node home.
func TestRestoreFromTheWalletAddressAlone(t *testing.T) {
	repo := sourceRepo(t)
	r := newRig(t, 3, 4)
	if err := os.WriteFile(filepath.Join(r.vault, "VERSIONS"), []byte("v1 0\nv2 6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.w.cfg.SrcRepo, r.w.cfg.BuildTags = repo, "testnet"
	r.settle()
	if len(r.w.state.Sources) != 2 || !r.w.state.Sources["v1"].Confirmed || !r.w.state.Sources["v2"].Confirmed {
		t.Fatalf("source releases: %+v", r.w.state.Sources)
	}
	// Two sources, the genesis, three ranges; a second pass posts nothing more.
	if r.gw.submits != 6 {
		t.Fatalf("%d transactions", r.gw.submits)
	}
	src := r.gw.headers[r.w.state.Sources["v2"].Tx.ID]
	if v, _ := src.TagValue(tagVersions); v != "v2" {
		t.Fatalf("source tagged for %q", v)
	}
	if c, _ := src.TagValue(tagCommit); len(c) != 40 {
		t.Fatalf("source commit %q", c)
	}
	if b, _ := src.TagValue(tagBuildTags); b != "testnet" {
		t.Fatalf("build tags %q", b)
	}

	url := r.gw.serve(t)
	owner := testWallet(t).Address()
	work := t.TempDir()
	goBin := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(goBin, []byte(fakeGo), 0o755); err != nil {
		t.Fatal(err)
	}
	goLog := filepath.Join(t.TempDir(), "go.log")
	t.Setenv("FAKE_GO_LOG", goLog)
	args := []string{"-gateway", url, "-chain-id", testChainID, "-owner", owner, "-dir", work, "-go", goBin}
	if err := restoreCmd(args); err != nil {
		logs, _ := os.ReadFile(filepath.Join(work, "restore.log"))
		t.Fatalf("restore: %v\n%s", err, logs)
	}
	height, err := os.ReadFile(filepath.Join(work, "home", "data", "height"))
	if err != nil || strings.TrimSpace(string(height)) != "12" {
		t.Fatalf("rebuilt to block %q (%v)", height, err)
	}
	genesis, err := os.ReadFile(filepath.Join(work, "home", "config", "genesis.json"))
	want, _ := os.ReadFile(filepath.Join(r.vault, "genesis.json"))
	if err != nil || string(genesis) != string(want) {
		t.Fatal("the node home does not hold the archive's genesis")
	}
	built, err := os.ReadFile(goLog)
	if err != nil {
		t.Fatal(err)
	}
	// Each version built once, in its own source, with the network's tag
	// and its commit.
	lines := strings.Split(strings.TrimSpace(string(built)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "src/v1/sparkdream-v1 ::") || !strings.Contains(lines[1], "src/v2/sparkdream-v2 ::") {
		t.Fatalf("builds: %q", lines)
	}
	commit, _ := src.TagValue(tagCommit)
	if !strings.Contains(lines[1], "-tags testnet") || !strings.Contains(lines[1], "version.Commit="+commit) || !strings.Contains(lines[1], "./cmd/sparkdreamd") {
		t.Fatalf("build arguments: %s", lines[1])
	}
	logs, err := os.ReadFile(filepath.Join(work, "restore.log"))
	if err != nil || !strings.Contains(string(logs), "=== replay with v1 ===") || !strings.Contains(string(logs), "=== replay with v2 ===") {
		t.Fatalf("log: %v\n%s", err, logs)
	}

	// Running it again changes nothing: nothing is built or replayed twice.
	if err := restoreCmd(args); err != nil {
		t.Fatalf("second run: %v", err)
	}
	again, _ := os.ReadFile(goLog)
	if string(again) != string(built) {
		t.Fatal("a second run built the binaries again")
	}

	// fetch brings the sources too.
	out := t.TempDir()
	if err := fetchCmd([]string{"-gateway", url, "-chain-id", testChainID, "-owner", owner, "-dir", out}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"v1", "v2"} {
		a, _, err1 := fileSHA256(filepath.Join(out, sourceName(v)))
		b, _, err2 := fileSHA256(filepath.Join(r.vault, sourceName(v)))
		if err1 != nil || err2 != nil || a != b {
			t.Fatalf("fetched source of %s differs (%v, %v)", v, err1, err2)
		}
	}
}

// An interrupted restore goes on from where it stopped, with the version it
// had reached.
func TestRestoreResumes(t *testing.T) {
	repo := sourceRepo(t)
	r := newRig(t, 3, 4)
	if err := os.WriteFile(filepath.Join(r.vault, "VERSIONS"), []byte("v1 0\nv2 6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.w.cfg.SrcRepo = repo
	r.settle()
	url := r.gw.serve(t)
	work := t.TempDir()
	goBin := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(goBin, []byte(fakeGo), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_GO_LOG", filepath.Join(t.TempDir(), "go.log"))
	args := []string{"-gateway", url, "-chain-id", testChainID, "-owner", testWallet(t).Address(), "-dir", work, "-go", goBin}

	// The v2 binary is broken on the first run: the restore stops at the
	// upgrade, after v1 did its part.
	if err := os.MkdirAll(filepath.Join(work, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	broken := "#!/bin/bash\necho 'panic: broken build'\nexit 2\n"
	if err := os.WriteFile(filepath.Join(work, "bin", "sparkdreamd-v2"), []byte(broken), 0o755); err != nil {
		t.Fatal(err)
	}
	err := restoreCmd(args)
	if err == nil || !strings.Contains(err.Error(), "failed after block 5") || !strings.Contains(err.Error(), "broken build") {
		t.Fatalf("err = %v", err)
	}
	// With a working v2 it carries on from block 6, not from genesis.
	if err := os.Remove(filepath.Join(work, "bin", "sparkdreamd-v2")); err != nil {
		t.Fatal(err)
	}
	if err := restoreCmd(args); err != nil {
		t.Fatalf("resume: %v", err)
	}
	height, _ := os.ReadFile(filepath.Join(work, "home", "data", "height"))
	if strings.TrimSpace(string(height)) != "12" {
		t.Fatalf("rebuilt to block %q", height)
	}
	logs, _ := os.ReadFile(filepath.Join(work, "restore.log"))
	if strings.Count(string(logs), "=== replay with v1 ===") != 1 {
		t.Fatal("the resumed restore replayed with v1 again")
	}
}

// Without a source release for a version the archive names, restore says
// which one and where to put a binary built by hand, and takes that binary.
func TestRestoreWithoutSource(t *testing.T) {
	r := newRig(t, 2, 4)
	r.settle()
	url := r.gw.serve(t)
	work := t.TempDir()
	args := []string{"-gateway", url, "-chain-id", testChainID, "-owner", testWallet(t).Address(), "-dir", work}
	err := restoreCmd(args)
	if err == nil || !strings.Contains(err.Error(), "no source release for v1.0.0") {
		t.Fatalf("err = %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, "bin", "sparkdreamd-v1.0.0"), []byte(stubNode("v1.0.0", 1, 0)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := restoreCmd(args); err != nil {
		t.Fatalf("with the binary put there by hand: %v", err)
	}
	height, _ := os.ReadFile(filepath.Join(work, "home", "data", "height"))
	if strings.TrimSpace(string(height)) != "8" {
		t.Fatalf("rebuilt to block %q", height)
	}
}

// A release that is not an upgrade boundary (a patch between two upgrades)
// halts at the same upgrade height as the version before it: restore moves
// on to the next one.
func TestRestoreAcrossAPatchRelease(t *testing.T) {
	repo := sourceRepo(t)
	r := newRig(t, 3, 4)
	if err := os.WriteFile(filepath.Join(r.vault, "VERSIONS"), []byte("v1 0\nv1b 3\nv2 6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.w.cfg.SrcRepo = repo
	r.settle()
	url := r.gw.serve(t)
	work := t.TempDir()
	goBin := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(goBin, []byte(fakeGo), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_GO_LOG", filepath.Join(t.TempDir(), "go.log"))
	err := restoreCmd([]string{"-gateway", url, "-chain-id", testChainID, "-owner", testWallet(t).Address(), "-dir", work, "-go", goBin})
	if err != nil {
		logs, _ := os.ReadFile(filepath.Join(work, "restore.log"))
		t.Fatalf("restore: %v\n%s", err, logs)
	}
	height, _ := os.ReadFile(filepath.Join(work, "home", "data", "height"))
	if strings.TrimSpace(string(height)) != "12" {
		t.Fatalf("rebuilt to block %q", height)
	}
	logs, _ := os.ReadFile(filepath.Join(work, "restore.log"))
	for _, v := range []string{"v1", "v1b", "v2"} {
		if strings.Count(string(logs), "=== replay with "+v+" ===") != 1 {
			t.Fatalf("%s did not replay exactly once", v)
		}
	}
}

// A source release signed by another wallet is not used.
func TestSourceOfAnotherWalletIsIgnored(t *testing.T) {
	r := newRig(t, 1, 4)
	r.settle()
	ctx := context.Background()
	stranger, err := newStranger(t, r, "v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	url := r.gw.serve(t)
	found, err := findSources(ctx, clientFor(url), testChainID, []string{"v1.0.0"}, map[string]bool{testWallet(t).Address(): true})
	if err != nil || len(found) != 0 {
		t.Fatalf("found %v, %v", found, err)
	}
	// Asked for by the stranger's own address it is found: the check is
	// the owner, not the tags.
	found, err = findSources(ctx, clientFor(url), testChainID, []string{"v1.0.0"}, map[string]bool{stranger: true})
	if err != nil || len(found) != 1 {
		t.Fatalf("found %v, %v", found, err)
	}
}

func TestUnpackRefusesEscapes(t *testing.T) {
	for name, entries := range map[string][]tarEntry{
		"outside the prefix": {{name: "elsewhere/file", body: "x"}},
		"parent directory":   {{name: "sparkdream-v1/../../file", body: "x"}},
		"through a link":     {{name: "sparkdream-v1/out", link: "/"}, {name: "sparkdream-v1/out/tmp/escaped", body: "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			tarball := filepath.Join(t.TempDir(), "source.tar.gz")
			writeTarGz(t, tarball, entries)
			if err := unpack(tarball, t.TempDir(), "sparkdream-v1"); err == nil {
				t.Fatal("unpacked")
			}
		})
	}
	// A file entry with the name of an earlier link replaces the link: it
	// is not written through it.
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	over := filepath.Join(t.TempDir(), "source.tar.gz")
	writeTarGz(t, over, []tarEntry{{name: "sparkdream-v1/x", link: victim}, {name: "sparkdream-v1/x", body: "new"}})
	overDest := t.TempDir()
	if err := unpack(over, overDest, "sparkdream-v1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "untouched" {
		t.Fatalf("a file outside the directory was overwritten: %q", got)
	}
	if info, err := os.Lstat(filepath.Join(overDest, "sparkdream-v1", "x")); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("the entry did not replace the link: %v", err)
	}

	tarball := filepath.Join(t.TempDir(), "source.tar.gz")
	writeTarGz(t, tarball, []tarEntry{{name: "sparkdream-v1/cmd/main.go", body: "package main"}, {name: "sparkdream-v1/link", link: "cmd/main.go"}})
	dest := t.TempDir()
	if err := unpack(tarball, dest, "sparkdream-v1"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dest, "sparkdream-v1", "link")); err != nil || string(got) != "package main" {
		t.Fatalf("unpacked %q, %v", got, err)
	}
}
