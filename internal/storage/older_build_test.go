package storage

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// olderBuildFloor is the first migration the older-build rule is held to.
// Migration 21 drops the table of per-server answers after moving them into the
// project answer, so a build before it cannot read what the later store holds;
// every migration after it holds the rule.
const olderBuildFloor = 22

// olderBuildRule is what a failure says: the promise and where it is written.
const olderBuildRule = "an older build must keep working on a store a newer one migrated: a migration only adds " +
	"(a new table, or a new column that is nullable or has a default) and never drops, renames or retypes what an " +
	"earlier build reads or writes. A change that cannot be additive goes in a new table beside the old one, or waits " +
	"for a major version. See docs/capabilities/sessions-and-memory.md#an-older-build-opens-a-newer-store"

// columnLine splits a schemaOf line into its table and the rest after the
// table's dot, and reports the column's name.
func columnLine(line string) (table, column, attrs string) {
	table, rest, _ := strings.Cut(line, ".")
	column, attrs, _ = strings.Cut(rest, " ")
	return table, column, attrs
}

// An older build opens a store a newer one migrated and works for what it
// knew. The list is walked, so a migration added later is held to the rule
// with no edit here.
func TestAnOlderBuildOpensANewerStoreAndWorks(t *testing.T) {
	back := migrations
	defer func() { migrations = back }()

	// Build the store one migration at a time, as releases did, and hold each
	// step to adding only: nothing an earlier step defined is lost or changed,
	// and a column added to a table that already existed can be left out of
	// an older build's INSERT.
	path := filepath.Join(t.TempDir(), "shhh.db")
	var before []string
	for n := 1; n <= len(back); n++ {
		migrations = back[:n]
		db, err := OpenPath(path)
		must(t, err)
		after := schemaOf(t, db)
		must(t, db.Close())
		if n >= olderBuildFloor {
			held := map[string]bool{}
			tables := map[string]bool{}
			old := map[string]bool{}
			for _, l := range after {
				held[l] = true
			}
			for _, l := range before {
				old[l] = true
				tables[strings.SplitN(l, ".", 2)[0]] = true
				if !held[l] {
					t.Errorf("migration %d changed or removed %q — %s", n, l, olderBuildRule)
				}
			}
			for _, l := range after {
				table, column, attrs := columnLine(l)
				if old[l] || !tables[table] {
					continue
				}
				if strings.Contains(attrs, "notnull=1 default= pk=") {
					t.Errorf("migration %d adds %s.%s as NOT NULL without a default, which an older build's insert leaves out — %s",
						n, table, column, olderBuildRule)
				}
			}
		}
		before = after
	}

	// The fully migrated store, opened by the build before each migration.
	migrations = back
	seed, err := OpenPath(path)
	must(t, err)
	must(t, seed.Close())
	for n := max(olderBuildFloor, 1); n <= len(back); n++ {
		migrations = back[:n-1]
		db, err := OpenPath(path)
		if err != nil {
			t.Fatalf("the build before migration %d cannot open the migrated store: %v — %s", n, err, olderBuildRule)
		}
		if recorded, known, err := db.Versions(); err != nil || recorded != len(back) || known != n-1 {
			t.Errorf("the build before migration %d reads versions %d and %d: %v", n, recorded, known, err)
		}
		if err := olderBuildWorks(db); err != nil {
			t.Errorf("the build before migration %d: %v — %s", n, err, olderBuildRule)
		}
		must(t, db.Close())
	}
}

// olderBuildWorks runs what every build has done: a request written, a
// session written and read, a chat saved and loaded, a trust answer read and
// withdrawn, and the observe record written.
func olderBuildWorks(db *DB) error {
	if _, err := db.RecordRequest(RequestRecord{Provider: "p", Model: "m", Prompt: "list", Command: "ls", Action: "run", Success: true}); err != nil {
		return wrap("a request cannot be written", err)
	}
	id, err := db.StartAgentSession("code", "p", "m")
	if err != nil {
		return wrap("a session cannot be started", err)
	}
	if err := db.UpdateAgentSession(id, 1, 2, 3, 0.5); err != nil {
		return wrap("a session cannot be updated", err)
	}
	if _, ok, err := db.AgentSession(id); err != nil || !ok {
		return wrap("a session cannot be read back", err)
	}
	if err := db.RecordAgentEvent(id, AgentEvent{Kind: "tool", Tool: "read_file", Outcome: "ok", Turn: 1, Round: 1}); err != nil {
		return wrap("an observe event cannot be written", err)
	}
	if err := db.EndAgentSession(id, ""); err != nil {
		return wrap("a session cannot be ended", err)
	}
	if err := db.SaveChat("older-build", nil); err != nil {
		return wrap("a chat cannot be saved", err)
	}
	if _, err := db.LoadChat("older-build"); err != nil {
		return wrap("a chat cannot be loaded", err)
	}
	if err := db.TrustProject("/older", "fp", map[string]string{"hooks": "h"}, nil); err != nil {
		return wrap("a trust answer cannot be written", err)
	}
	if _, ok := db.ProjectTrusted("/older"); !ok {
		return wrap("a trust answer cannot be read", nil)
	}
	if _, err := db.DistrustProject("/older"); err != nil {
		return wrap("a trust answer cannot be withdrawn", err)
	}
	return nil
}

func wrap(what string, err error) error {
	if err == nil {
		return fmt.Errorf("%s", what)
	}
	return fmt.Errorf("%s: %w", what, err)
}
