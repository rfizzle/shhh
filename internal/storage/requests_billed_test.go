package storage

import (
	"path/filepath"
	"testing"
	"time"
)

// A group sums what its rows were billed and holds the rows recorded without
// a bill apart, by count and by the tokens they account for.
func TestMetricsSummary_SumsBilledCostAndHoldsUnbilledRowsApart(t *testing.T) {
	db := openTestDB(t)
	in, out := int64(1000), int64(100)
	cost := 0.25
	for _, r := range []RequestRecord{
		{Provider: "p", Model: "m", TokensIn: &in, TokensOut: &out, Cost: &cost, Success: true},
		{Provider: "p", Model: "m", TokensIn: &in, TokensOut: &out, Cost: &cost, Success: true},
		{Provider: "p", Model: "m", TokensIn: &in, TokensOut: &out, Success: true},
	} {
		if _, err := db.RecordRequest(r); err != nil {
			t.Fatal(err)
		}
	}
	summary, err := db.MetricsSummary(time.Time{})
	if err != nil || len(summary) != 1 {
		t.Fatalf("summary: %v %v", summary, err)
	}
	if b := summary[0].Billed; b.Cost != 0.5 || b.Costed != 2 || b.CostedIn != 2000 || b.CostedOut != 200 {
		t.Fatalf("billed reads %+v", b)
	}
	actions, err := db.MetricsByAction(time.Time{})
	if err != nil || len(actions) != 1 || actions[0].Costed != 2 || actions[0].Cost != 0.5 {
		t.Fatalf("actions read %+v %v", actions, err)
	}
}

// A later write to the row revises what it was billed with its tokens.
func TestUpdateRequestTokens_ReviseWhatWasBilled(t *testing.T) {
	db := openTestDB(t)
	in, out, first, second := int64(10), int64(5), 0.1, 0.3
	id, err := db.RecordRequest(RequestRecord{Provider: "p", Model: "m", TokensIn: &in, TokensOut: &out, Cost: &first})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateRequestTokens(id, &in, &out, &second); err != nil {
		t.Fatal(err)
	}
	var got *float64
	if err := db.sql.QueryRow(`SELECT est_cost FROM requests WHERE id = ?`, id).Scan(&got); err != nil || got == nil || *got != second {
		t.Fatalf("est_cost reads %v, %v", got, err)
	}
}

// A store from before the column opens, keeps its rows, and reads them as
// carrying no bill: they are not given a cost they never had.
func TestMigrate_ARequestFromBeforeEstCostHasNoBill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shhh.db")
	back := migrations
	migrations = back[:len(back)-1]
	db, err := OpenPath(path)
	if err != nil {
		migrations = back
		t.Fatal(err)
	}
	_, err = db.sql.Exec(`INSERT INTO requests (provider, model, prompt, command, action, tokens_in, tokens_out, success)
		VALUES ('p', 'm', 'x', 'ls', 'run', 10, 5, 1)`)
	must(t, err)
	must(t, db.Close())
	migrations = back

	db, err = OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	summary, err := db.MetricsSummary(time.Time{})
	if err != nil || len(summary) != 1 {
		t.Fatalf("summary: %v %v", summary, err)
	}
	if b := summary[0].Billed; b.Costed != 0 || b.Cost != 0 {
		t.Fatalf("a row from before reads %+v", b)
	}
}
