package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectTrustIsPerRootAndReplaceable(t *testing.T) {
	db, err := OpenPath(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	if _, ok := db.ProjectTrusted("/a"); ok {
		t.Fatal("trusted before anything was recorded")
	}
	if err := db.TrustProject("/a", "fp1", map[string]string{"skills": "d1"}, nil); err != nil {
		t.Fatal(err)
	}
	if kinds, ok := db.ProjectTrusted("/a"); !ok || kinds["skills"] != "d1" {
		t.Errorf("trusted = %v %v", kinds, ok)
	}
	if _, ok := db.ProjectTrusted("/b"); ok {
		t.Error("trust leaked across roots")
	}
	if err := db.TrustProject("/a", "fp2", map[string]string{"skills": "d2"}, nil); err != nil {
		t.Fatal(err)
	}
	if kinds, _ := db.ProjectTrusted("/a"); kinds["skills"] != "d2" {
		t.Errorf("re-trust did not replace: %v", kinds)
	}
	had, err := db.DistrustProject("/a")
	if err != nil || !had {
		t.Errorf("distrust = %v %v", had, err)
	}
	if had, _ := db.DistrustProject("/a"); had {
		t.Error("distrust of nothing reported a row")
	}
	if _, ok := db.ProjectTrusted("/a"); ok {
		t.Error("still trusted after distrust")
	}
}

// A re-stamp moves an answer to the digests the checkout stands at now, and
// never makes one: a checkout nobody trusted stays untrusted however many
// sessions start in it.
func TestRestampMovesAnAnswerAndNeverMakesOne(t *testing.T) {
	db, err := OpenPath(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	if had, err := db.RestampProject("/a", "fp", map[string]string{"skills": "d"}, nil); err != nil || had {
		t.Fatalf("re-stamp of nothing = %v %v", had, err)
	}
	if _, ok := db.ProjectTrusted("/a"); ok {
		t.Fatal("a re-stamp trusted a checkout nobody answered for")
	}
	must(t, db.TrustProject("/a", "fp1", map[string]string{"skills": "d1"}, nil))
	if had, err := db.RestampProject("/a", "fp2", map[string]string{"skills": "d2"}, nil); err != nil || !had {
		t.Fatalf("re-stamp = %v %v", had, err)
	}
	if kinds, ok := db.ProjectTrusted("/a"); !ok || kinds["skills"] != "d2" {
		t.Errorf("after the re-stamp = %v %v", kinds, ok)
	}
}

// An answer recorded as one digest over everything is carried as trusted,
// with no digests per kind: nothing can say what moved since, so the next
// session reads it as unchanged and stamps it.
func TestMigrationCarriesAOneDigestAnswerAsTrusted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shhh.db")

	back := migrations
	defer func() { migrations = back }()
	for i, m := range migrations {
		if strings.Contains(m, "ALTER TABLE project_trust ADD COLUMN kinds") {
			migrations = back[:i]
			break
		}
	}
	if len(migrations) == len(back) {
		t.Fatal("no migration adds the per-kind digests")
	}
	old, err := OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.sql.Exec(`INSERT INTO project_trust (root, fingerprint) VALUES ('/repo', 'fp-whole')`); err != nil {
		t.Fatal(err)
	}
	must(t, old.Close())

	migrations = back
	db, err := OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	kinds, ok := db.ProjectTrusted("/repo")
	if !ok {
		t.Fatal("the answer was lost in the migration")
	}
	if len(kinds) != 0 {
		t.Errorf("a one-digest answer came back with digests per kind: %v", kinds)
	}
}

// The per-server answers become one per checkout. Nothing a person said is
// dropped on the way: the root is still on record.
func TestMigrationCarriesServerTrustToTheCheckout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shhh.db")

	// The store at the step that still had the per-server table, written
	// the way the build of the day would have written it.
	back := migrations
	defer func() { migrations = back }()
	for i, m := range migrations {
		if !strings.Contains(m, "CREATE TABLE IF NOT EXISTS mcp_trust") {
			continue
		}
		migrations = back[:i+1]
		break
	}
	if len(migrations) == len(back) {
		t.Fatal("no migration creates the per-server table")
	}
	old, err := OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range [][3]string{{"/repo", "gh", "fp-gh"}, {"/repo", "docs", "fp-docs"}, {"/other", "gh", "fp-gh"}} {
		if _, err := old.sql.Exec(
			`INSERT INTO mcp_trust (root, name, fingerprint, trusted_at) VALUES (?, ?, ?, '2026-01-01T00:00:00.000Z')`,
			row[0], row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	migrations = back
	db, err := OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	for _, root := range []string{"/repo", "/other"} {
		if _, ok := db.ProjectTrusted(root); !ok {
			t.Fatalf("%s lost its answer in the migration", root)
		}
	}
	if _, err := db.sql.Exec(`SELECT 1 FROM mcp_trust`); err == nil {
		t.Error("the per-server table survived the migration")
	}
}

func trustDB(t *testing.T) *DB {
	t.Helper()
	db, err := OpenPath(":memory:")
	must(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// The copy is written with the record and replaced with it, and a file kept
// without content reads back as none while an empty file reads back as empty.
func TestTrustedFilesAreKeptWithTheRecordAndReplacedWithIt(t *testing.T) {
	db := trustDB(t)
	must(t, db.TrustProject("/a", "fp1", map[string]string{"hooks": "h"}, []TrustedFile{
		{Path: ".shhh/hooks.json", Digest: "d1", Content: []byte("{}")},
		{Path: ".shhh/skills/x/SKILL.md", Digest: "d2"},
		{Path: ".shhh/skills/y/SKILL.md", Digest: "d3", Content: []byte{}},
	}))
	must(t, db.TrustProject("/b", "fpb", nil, []TrustedFile{{Path: "p", Digest: "b", Content: []byte("b")}}))

	got, err := db.TrustedFiles("/a")
	must(t, err)
	if len(got) != 3 || string(got[".shhh/hooks.json"].Content) != "{}" {
		t.Fatalf("copy = %+v", got)
	}
	if f := got[".shhh/skills/x/SKILL.md"]; f.Content != nil || f.Digest != "d2" {
		t.Errorf("a file kept without content = %+v", f)
	}
	if f := got[".shhh/skills/y/SKILL.md"]; f.Content == nil || len(f.Content) != 0 {
		t.Errorf("an empty file = %#v, want empty and not none", f.Content)
	}

	must(t, db.TrustProject("/a", "fp2", map[string]string{"hooks": "h2"}, []TrustedFile{{Path: ".shhh/hooks.json", Digest: "d9", Content: []byte("[]")}}))
	got, _ = db.TrustedFiles("/a")
	if len(got) != 1 || string(got[".shhh/hooks.json"].Content) != "[]" {
		t.Errorf("re-trust did not replace the copy: %+v", got)
	}
	if other, _ := db.TrustedFiles("/b"); len(other) != 1 {
		t.Errorf("a copy leaked across roots: %+v", other)
	}
}

// Content past the per-file bound is never stored, truncated or not.
func TestTrustedFileContentPastTheBoundIsDropped(t *testing.T) {
	db := trustDB(t)
	big := make([]byte, trustFileMax+1)
	ok := make([]byte, trustFileMax)
	must(t, db.TrustProject("/a", "fp", nil, []TrustedFile{
		{Path: "big", Digest: "1", Content: big},
		{Path: "ok", Digest: "2", Content: ok},
	}))
	got, _ := db.TrustedFiles("/a")
	if got["big"].Content != nil || got["big"].Digest != "1" {
		t.Errorf("over the bound = %d bytes, digest %q", len(got["big"].Content), got["big"].Digest)
	}
	if len(got["ok"].Content) != trustFileMax {
		t.Errorf("at the bound = %d bytes", len(got["ok"].Content))
	}
}

// A re-stamp replaces the copy whole, a one-file re-stamp moves one file's
// copy, and neither writes a copy for an answer nobody gave.
func TestRestampKeepsTheCopyItWasGiven(t *testing.T) {
	db := trustDB(t)
	file := TrustedFile{Path: "a.toml", Digest: "d", Content: []byte("x")}
	if had, _ := db.RestampProject("/a", "fp", nil, []TrustedFile{file}); had {
		t.Fatal("re-stamp made an answer")
	}
	if had, _ := db.RestampProjectFile("/a", "fp", nil, file); had {
		t.Fatal("one-file re-stamp made an answer")
	}
	if got, _ := db.TrustedFiles("/a"); len(got) != 0 {
		t.Fatalf("a copy was written for no answer: %+v", got)
	}

	must(t, db.TrustProject("/a", "fp1", nil, []TrustedFile{
		{Path: "a.toml", Digest: "d1", Content: []byte("one")},
		{Path: "b.json", Digest: "e1", Content: []byte("bee")},
	}))
	had, err := db.RestampProjectFile("/a", "fp2", map[string]string{"k": "2"}, TrustedFile{Path: "a.toml", Digest: "d2", Content: []byte("two")})
	if err != nil || !had {
		t.Fatalf("one-file re-stamp = %v %v", had, err)
	}
	got, _ := db.TrustedFiles("/a")
	if string(got["a.toml"].Content) != "two" || got["a.toml"].Digest != "d2" || string(got["b.json"].Content) != "bee" {
		t.Errorf("only a.toml should have moved: %+v", got)
	}
	if kinds, _ := db.ProjectTrusted("/a"); kinds["k"] != "2" {
		t.Errorf("the record did not move with its copy: %v", kinds)
	}

	had, err = db.RestampProject("/a", "fp3", nil, []TrustedFile{{Path: "c.md", Digest: "c"}})
	if err != nil || !had {
		t.Fatalf("re-stamp = %v %v", had, err)
	}
	if got, _ := db.TrustedFiles("/a"); len(got) != 1 || got["c.md"].Digest != "c" {
		t.Errorf("a re-stamp should replace the copy whole: %+v", got)
	}
}

// A record and its copy are one transaction: a write that fails after the
// record moved leaves both where they were.
func TestARecordAndItsCopyMoveTogether(t *testing.T) {
	db := trustDB(t)
	must(t, db.TrustProject("/a", "fp1", map[string]string{"k": "1"}, []TrustedFile{{Path: "a", Digest: "1", Content: []byte("1")}}))
	err := db.inTrustTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE project_trust SET kinds = '{"k":"2"}' WHERE root = '/a'`); err != nil {
			return err
		}
		if err := replaceTrustedFiles(tx, "/a", "fp1", []TrustedFile{{Path: "b", Digest: "2"}}); err != nil {
			return err
		}
		return errors.New("the write failed")
	})
	if err == nil {
		t.Fatal("the failure was swallowed")
	}
	got, _ := db.TrustedFiles("/a")
	kinds, _ := db.ProjectTrusted("/a")
	if kinds["k"] != "1" || len(got) != 1 || string(got["a"].Content) != "1" {
		t.Errorf("record and copy disagree after a failed write: %v %+v", kinds, got)
	}
}

// A copy is served only for the record it was written with: a build that did
// not know the copy can move the record, and what it left is an earlier answer.
func TestACopyOfAnEarlierRecordIsNotServed(t *testing.T) {
	db := trustDB(t)
	must(t, db.TrustProject("/a", "fp1", nil, []TrustedFile{
		{Path: "a", Digest: "1", Content: []byte("1")},
		{Path: "b", Digest: "2", Content: []byte("2")},
	}))
	// The older build's restamp: the record moves, the copy does not.
	if _, err := db.sql.Exec(`UPDATE project_trust SET fingerprint = 'fp2' WHERE root = '/a'`); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.TrustedFiles("/a"); len(got) != 0 {
		t.Fatalf("a copy of an earlier record was served: %+v", got)
	}

	// A one-file move after that binds the file it wrote and not the rows it
	// never saw.
	had, err := db.RestampProjectFile("/a", "fp3", nil, TrustedFile{Path: "a", Digest: "9", Content: []byte("9")})
	if err != nil || !had {
		t.Fatalf("one-file re-stamp = %v %v", had, err)
	}
	got, _ := db.TrustedFiles("/a")
	if len(got) != 1 || string(got["a"].Content) != "9" {
		t.Errorf("only the file just accepted should be served: %+v", got)
	}

	// While the copy and the record agree, a one-file move keeps the rest.
	must(t, db.TrustProject("/b", "g1", nil, []TrustedFile{{Path: "x", Digest: "1", Content: []byte("1")}, {Path: "y", Digest: "2"}}))
	_, err = db.RestampProjectFile("/b", "g2", nil, TrustedFile{Path: "x", Digest: "3", Content: []byte("3")})
	must(t, err)
	if got, _ := db.TrustedFiles("/b"); len(got) != 2 || got["y"].Digest != "2" {
		t.Errorf("a one-file move dropped its neighbours: %+v", got)
	}
}

// Distrust withdraws the copy and the decline with the answer.
func TestDistrustClearsTheCopyAndTheDecline(t *testing.T) {
	db := trustDB(t)
	must(t, db.TrustProject("/a", "fp", nil, []TrustedFile{{Path: "a", Digest: "1", Content: []byte("1")}}))
	must(t, db.DeclineTrust("/a", "fp-x"))
	must(t, db.TrustProject("/b", "fp", nil, []TrustedFile{{Path: "a", Digest: "1"}}))
	must(t, db.DeclineTrust("/b", "fp-y"))
	if _, err := db.DistrustProject("/a"); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.TrustedFiles("/a"); len(got) != 0 {
		t.Errorf("copy outlived the answer: %+v", got)
	}
	if _, ok := db.DeclinedTrust("/a"); ok {
		t.Error("decline outlived the answer")
	}
	if got, _ := db.TrustedFiles("/b"); len(got) != 1 {
		t.Errorf("distrust of /a touched /b: %+v", got)
	}
	if fp, ok := db.DeclinedTrust("/b"); !ok || fp != "fp-y" {
		t.Errorf("distrust of /a touched /b's decline: %q %v", fp, ok)
	}
}

// A decline is per root, replaced by the next one, and forgotten by a grant.
func TestADeclineIsRememberedPerRootAndForgottenByAGrant(t *testing.T) {
	db := trustDB(t)
	if _, ok := db.DeclinedTrust("/a"); ok {
		t.Fatal("a decline before any was made")
	}
	must(t, db.DeclineTrust("/a", "fp1"))
	must(t, db.DeclineTrust("/a", "fp2"))
	if fp, ok := db.DeclinedTrust("/a"); !ok || fp != "fp2" {
		t.Errorf("decline = %q %v", fp, ok)
	}
	if _, ok := db.DeclinedTrust("/b"); ok {
		t.Error("a decline leaked across roots")
	}
	if _, ok := db.ProjectTrusted("/a"); ok {
		t.Error("a decline trusted the checkout")
	}
	must(t, db.TrustProject("/a", "fp3", nil, nil))
	if _, ok := db.DeclinedTrust("/a"); ok {
		t.Error("a grant left the decline standing")
	}
}

// A store from before the two tables gains them and keeps its answers, and a
// build that predates them still reads and writes the answers it knew.
func TestMigrationAddsTheCopyTablesBesideAnExistingAnswer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shhh.db")
	back := migrations
	defer func() { migrations = back }()
	for i, m := range migrations {
		if strings.Contains(m, "project_trust_files") {
			migrations = back[:i]
			break
		}
	}
	if len(migrations) == len(back) {
		t.Fatal("no migration creates the copy table")
	}
	old, err := OpenPath(path)
	must(t, err)
	if _, err := old.sql.Exec(`INSERT INTO project_trust (root, fingerprint, kinds) VALUES ('/repo', 'fp', '{"hooks":"h"}')`); err != nil {
		t.Fatal(err)
	}
	must(t, old.Close())

	migrations = back
	db, err := OpenPath(path)
	must(t, err)
	if kinds, ok := db.ProjectTrusted("/repo"); !ok || kinds["hooks"] != "h" {
		t.Errorf("the answer was lost: %v %v", kinds, ok)
	}
	if got, err := db.TrustedFiles("/repo"); err != nil || len(got) != 0 {
		t.Errorf("an answer from before the copy has one: %v %v", got, err)
	}
	must(t, db.TrustProject("/repo", "fp2", map[string]string{"hooks": "h2"}, []TrustedFile{{Path: "p", Digest: "d"}}))
	must(t, db.Close())

	// The build before the migration opens the migrated store and still works
	// for what it knew.
	migrations = back[:len(back)-1]
	older, err := OpenPath(path)
	must(t, err)
	defer func() { _ = older.Close() }()
	if kinds, ok := older.ProjectTrusted("/repo"); !ok || kinds["hooks"] != "h2" {
		t.Errorf("the older build lost the answer: %v %v", kinds, ok)
	}
	if _, err := older.DistrustProject("/repo"); err != nil {
		t.Errorf("the older build cannot withdraw an answer: %v", err)
	}
}

// must fails the test on an error from setting it up.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
