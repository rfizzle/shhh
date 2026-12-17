package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/quality"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/trust"
)

// keptCopy is the copy the store holds for the checkout under root.
func keptCopy(t *testing.T, root string) map[string]storage.TrustedFile {
	t.Helper()
	db, err := openStore()
	must(t, err)
	defer db.Close()
	got, err := db.TrustedFiles(root)
	must(t, err)
	return got
}

// wantKept fails unless the copy holds exactly body for rel, with the digest
// the record holds for it.
func wantKept(t *testing.T, root, rel, body string) {
	t.Helper()
	f, ok := keptCopy(t, root)[rel]
	if !ok {
		t.Fatalf("no copy of %s", rel)
	}
	if string(f.Content) != body {
		t.Errorf("copy of %s = %q, want %q", rel, f.Content, body)
	}
	path := filepath.Join(root, filepath.FromSlash(rel))
	if want := trust.ContentDigest(path, []byte(body)); f.Digest != want {
		t.Errorf("digest of %s = %q, want %q", rel, f.Digest, want)
	}
}

// trustedRoot is a checkout trusted as it stands, with the store in a temp
// data directory.
func trustedRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Cleanup(forgetProjectTrust)
	root := t.TempDir()
	for rel, body := range files {
		writeFile(t, root, rel, body)
	}
	db, err := openStore()
	must(t, err)
	_, err = setProjectTrust(db, readTrustAt(t, root), true)
	must(t, err)
	_ = db.Close()
	return root
}

// A grant keeps every covered file as it stood, in a directory kind too, and
// takes a link as the link: listed, never followed, no content.
func TestAGrantKeepsEachCoveredFileAsAccepted(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.txt")
	must(t, os.WriteFile(outside, []byte("not the checkout's"), 0o644))
	root := trustedRoot(t, map[string]string{
		quality.ConfigRelPath:           trustedSuites,
		project.HooksFile:               `{}`,
		".shhh/skills/a/SKILL.md":       "---\nname: a\n---\nbody",
		".shhh/skills/empty/SKILL.md":   "",
		"unrelated/not-covered/file.md": "never kept",
	})
	must(t, os.Symlink(outside, filepath.Join(root, ".shhh", "skills", "a", "link.md")))
	// Granted again so the link is part of what was accepted.
	db, err := openStore()
	must(t, err)
	_, err = setProjectTrust(db, readTrustAt(t, root), true)
	must(t, err)
	_ = db.Close()

	wantKept(t, root, quality.ConfigRelPath, trustedSuites)
	wantKept(t, root, project.HooksFile, `{}`)
	wantKept(t, root, ".shhh/skills/a/SKILL.md", "---\nname: a\n---\nbody")
	got := keptCopy(t, root)
	if f, ok := got[".shhh/skills/empty/SKILL.md"]; !ok || f.Content == nil || len(f.Content) != 0 {
		t.Errorf("an empty file = %+v, want kept as empty", f)
	}
	if f, ok := got[".shhh/skills/a/link.md"]; !ok || f.Content != nil {
		t.Errorf("a link = %+v, want listed with no content", f)
	}
	for rel, f := range got {
		if strings.Contains(string(f.Content), "not the checkout's") {
			t.Errorf("%s holds what a link pointed at", rel)
		}
		if strings.HasPrefix(rel, "unrelated/") {
			t.Errorf("%s is not covered and was kept", rel)
		}
	}
}

// A file past a bound keeps its digest and no content, never a part of it,
// and the checkout's total is bounded the same way.
func TestTheCopyIsBoundedAndNeverTruncated(t *testing.T) {
	big := strings.Repeat("x", trustFileMax+1)
	atCap := strings.Repeat("y", trustFileMax)
	files := map[string]string{".shhh/skills/big/SKILL.md": big}
	// Nine files at the per-file cap are more than the checkout's allowance.
	for i := range 9 {
		files[fmt.Sprintf(".shhh/skills/f%d/SKILL.md", i)] = atCap
	}
	root := trustedRoot(t, files)
	got := keptCopy(t, root)

	f := got[".shhh/skills/big/SKILL.md"]
	if f.Content != nil {
		t.Errorf("a file past the cap kept %d bytes", len(f.Content))
	}
	if want := trust.ContentDigest(filepath.Join(root, ".shhh/skills/big/SKILL.md"), []byte(big)); f.Digest != want {
		t.Errorf("a file past the cap lost its digest: %q, want %q", f.Digest, want)
	}
	total, kept := 0, 0
	for _, f := range got {
		total += len(f.Content)
		if len(f.Content) == trustFileMax {
			kept++
		} else if f.Content != nil && len(f.Content) != trustFileMax {
			t.Errorf("%s holds a part of its file: %d bytes", f.Path, len(f.Content))
		}
	}
	if total > trustCheckoutMax {
		t.Errorf("the copy holds %d bytes, past the checkout's %d", total, trustCheckoutMax)
	}
	if kept != trustCheckoutMax/trustFileMax || len(got) != 10 {
		t.Errorf("kept %d whole files of %d listed, want %d of 10", kept, len(got), trustCheckoutMax/trustFileMax)
	}
}

// The walk lists at most the bound's worth of files.
func TestTheCopyListsNoMoreThanTheFileBound(t *testing.T) {
	root := t.TempDir()
	for i := range trustFilesMax + 5 {
		writeFile(t, root, fmt.Sprintf(".shhh/skills/s/%05d.md", i), "")
	}
	if n := len(walkCovered(root)); n != trustFilesMax {
		t.Errorf("listed %d files, want %d", n, trustFilesMax)
	}
}

// The digest of a copied file is the digest the record holds for a file.
func TestACopiedFilesDigestIsTheRecordsDigest(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, quality.ConfigRelPath, trustedSuites)
	files := walkCovered(root)
	if len(files) != 1 {
		t.Fatalf("walked %d files", len(files))
	}
	if want := trust.ReadTrust(root, nil).PathDigests[quality.ConfigRelPath]; files[0].Digest != want {
		t.Errorf("digest = %q, record's = %q", files[0].Digest, want)
	}
}

// A tree that moves between the reading the record is made from and the walk
// leaves a record with no copy rather than one that disagrees with it.
func TestACopyThatCouldDisagreeWithItsRecordIsNotKept(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, project.HooksFile, `{}`)
	read := trust.ReadTrust(root, nil)
	writeFile(t, root, project.HooksFile, `{"changed":true}`)
	if got := coveredCopy(read); got != nil {
		t.Errorf("a copy was kept of a tree that moved: %+v", got)
	}
}

// A session's start fills in the digests an old record lacked and keeps the
// copy with them.
func TestARestampKeepsTheCopy(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Cleanup(forgetProjectTrust)
	root := t.TempDir()
	writeFile(t, root, project.HooksFile, `{}`)
	db, err := openStore()
	must(t, err)
	// A record from before digests were kept per path: the kinds, no paths, and
	// no copy.
	read := trust.ReadTrust(root, nil)
	kinds := map[string]string{}
	for k, d := range read.Digests {
		kinds[string(k)] = d
	}
	must(t, db.TrustProject(root, read.Fingerprint, kinds, nil))
	_ = db.Close()
	readingAt(t, root)
	if tr := projectTrust(); !tr.Granted || !tr.Outdated {
		t.Fatalf("the old record was not read as outdated: %+v", tr)
	}
	restampProjectTrust()
	wantKept(t, root, project.HooksFile, `{}`)
}

// The person's own settings write moves one file's copy and leaves the rest
// as they were accepted.
func TestTheOwnSettingsWriteMovesOnlyItsFilesCopy(t *testing.T) {
	root := trustedRoot(t, map[string]string{
		".shhh/config.toml": "[behavior]\n",
		project.HooksFile:   `{}`,
	})
	settings := filepath.Join(root, ".shhh", "config.toml")
	must(t, ownSettingsWrite(root, func() error { return os.WriteFile(settings, []byte("[behavior]\nmode = \"manual\"\n"), 0o644) }))
	wantKept(t, root, ".shhh/config.toml", "[behavior]\nmode = \"manual\"\n")
	wantKept(t, root, project.HooksFile, `{}`)

	// A write beside a hook nobody accepted moves neither the record nor a copy.
	writeFile(t, root, project.HooksFile, `{"x":1}`)
	must(t, ownSettingsWrite(root, func() error { return os.WriteFile(settings, []byte("[behavior]\nmode = \"auto\"\n"), 0o644) }))
	wantKept(t, root, ".shhh/config.toml", "[behavior]\nmode = \"manual\"\n")
	wantKept(t, root, project.HooksFile, `{}`)
}

// The yes on a card keeps the bytes the card showed, and a write of other
// bytes keeps nothing.
func TestAYesOnTheCardKeepsWhatItShowed(t *testing.T) {
	root := trustedRoot(t, map[string]string{quality.ConfigRelPath: trustedSuites, project.HooksFile: `{}`})
	readingAt(t, root)
	ct := chatTrust(nil, "", nil)
	suites := filepath.Join(root, filepath.FromSlash(quality.ConfigRelPath))
	shown := []byte(`{"suites":{"default":{"checks":[{"name":"t","exe":"./checks/all.sh"}]}}}`)
	ct.AcceptWrite(suites, shown, func() { writeFile(t, root, quality.ConfigRelPath, string(shown)) })
	wantKept(t, root, quality.ConfigRelPath, string(shown))
	wantKept(t, root, project.HooksFile, `{}`)

	other := []byte(`{"suites":{"default":{"checks":[{"name":"t","exe":"./checks/other.sh"}]}}}`)
	ct.AcceptWrite(suites, shown, func() { writeFile(t, root, quality.ConfigRelPath, string(other)) })
	wantKept(t, root, quality.ConfigRelPath, string(shown))
}

// A profile save keeps the one file it wrote and no other file of the
// directory, whose copy stays as it was accepted.
func TestAProfileSaveKeepsOnlyTheFileItWrote(t *testing.T) {
	root := trustedRoot(t, map[string]string{".shhh/agents/a.toml": "description = \"a\"\n"})
	dir := filepath.Join(root, ".shhh", "agents")
	b := filepath.Join(dir, "b.toml")
	must(t, ownProfileWrite(root, func() (string, error) { return b, os.WriteFile(b, []byte("description = \"b\"\n"), 0o644) }))
	wantKept(t, root, ".shhh/agents/b.toml", "description = \"b\"\n")
	wantKept(t, root, ".shhh/agents/a.toml", "description = \"a\"\n")

	// A file that landed beside the save is accepted by no one, and the save
	// is not kept either.
	c := filepath.Join(dir, "c.toml")
	must(t, ownProfileWrite(root, func() (string, error) {
		must(t, os.WriteFile(filepath.Join(dir, "intruder.toml"), []byte("x = 1\n"), 0o644))
		return c, os.WriteFile(c, []byte("description = \"c\"\n"), 0o644)
	}))
	got := keptCopy(t, root)
	if _, ok := got[".shhh/agents/c.toml"]; ok {
		t.Error("a save beside an unaccepted file was kept")
	}
	if _, ok := got[".shhh/agents/intruder.toml"]; ok {
		t.Error("an unaccepted file was kept")
	}
}

// Withdrawing the answer deletes the copy.
func TestTrustOffDeletesTheCopy(t *testing.T) {
	root := trustedRoot(t, map[string]string{project.HooksFile: `{}`})
	if len(keptCopy(t, root)) == 0 {
		t.Fatal("no copy to delete")
	}
	db, err := openStore()
	must(t, err)
	_, err = setProjectTrust(db, readTrustAt(t, root), false)
	must(t, err)
	_ = db.Close()
	if got := keptCopy(t, root); len(got) != 0 {
		t.Errorf("the copy outlived the answer: %+v", got)
	}
}

// The streamed digest and content are the bytes' own: a file of any size below
// the cap comes back byte for byte.
func TestACopiedFileIsByteForByte(t *testing.T) {
	root := t.TempDir()
	body := bytes.Repeat([]byte("ab\x00\xff\n"), 1000)
	writeFile(t, root, project.HooksFile, string(body))
	files := walkCovered(root)
	if len(files) != 1 || !bytes.Equal(files[0].Content, body) {
		t.Fatalf("copy = %+v", files)
	}
}
