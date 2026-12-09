package subagent

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/llm"
)

// userEntries is the user entries of a child's transcript, in order.
func userEntries(sup *Supervisor, name string) []TranscriptEntry {
	var out []TranscriptEntry
	for _, e := range sup.Transcript(name) {
		if e.Kind == EntryUser {
			out = append(out, e)
		}
	}
	return out
}

// Every user entry in a child's transcript records who wrote it: the model
// reads them all as the user's turn, and the reader has to be able to tell
// the orchestrator's brief from the person's own follow-up.
func TestAChildsUserEntriesRecordWhoWroteThem(t *testing.T) {
	env := &scriptedEnv{steps: readRounds(60), delay: 10 * time.Millisecond}
	sup := newTestSupervisor(t, env)
	execTool(t, sup, SpawnToolName, `{"role":"researcher","task":"long survey"}`)
	waitState(t, sup, "researcher-1", StateRunning)

	steers := []struct {
		text string
		from SteerSource
		want Author
	}{
		{"the orchestrator redirects", SteerFromParent, AuthorOrchestrator},
		{"the person redirects", SteerFromLane, AuthorPerson},
		{"a hook redirects", SteerFromHook, AuthorHook},
		{"a landing redirects", SteerFromLanding, AuthorLanding},
	}
	for _, s := range steers {
		if err := sup.Steer("researcher-1", s.text, s.from); err != nil {
			t.Fatalf("steering the child: %v", err)
		}
		waitFor(t, func() bool { return transcriptHas(sup.Transcript("researcher-1"), EntryUser, s.text) })
	}

	got := userEntries(sup, "researcher-1")
	if len(got) != 1+len(steers) {
		t.Fatalf("want the brief and %d steers, got %d user entries: %+v", len(steers), len(got), got)
	}
	if got[0].Author != AuthorBrief || got[0].Text != "long survey" {
		t.Errorf("the first entry is the orchestrator's brief: %+v", got[0])
	}
	for i, s := range steers {
		if e := got[i+1]; e.Text != s.text || e.Author != s.want {
			t.Errorf("steer %q is by %q, want %q", e.Text, e.Author, s.want)
		}
	}
}

// The finish turn a child is given after it stopped on a status note is the
// harness's: it is in the transcript, under its own author.
func TestTheFinishTurnIsRecordedAsTheSupervisors(t *testing.T) {
	env := &scriptedEnv{steps: []streamStep{
		silentReads("r"),
		{text: firstNote},
		{text: "the report"},
	}}
	sup := newTestSupervisor(t, env)
	execTool(t, sup, SpawnToolName, `{"role":"researcher","task":"audit the invariants"}`)
	execTool(t, sup, ReportToolName, `{"name":"researcher-1"}`)

	got := userEntries(sup, "researcher-1")
	if len(got) != 2 {
		t.Fatalf("want the brief and the finish turn, got %+v", got)
	}
	if got[1].Author != AuthorSupervisor || got[1].Text != statusNoteDirective {
		t.Errorf("the finish turn should be the supervisor's own words: %+v", got[1])
	}
}

// Recording who wrote a message changes nothing the model reads: the child's
// first request carries the task as its one user message, byte for byte, and
// no request names an author.
func TestTheChildIsSentTheBriefUnchanged(t *testing.T) {
	const task = "audit the invariants\n\nline two of the brief"
	env := &scriptedEnv{steps: []streamStep{{text: "the report"}}}
	sup := newTestSupervisor(t, env)
	args, _ := json.Marshal(map[string]string{"role": "researcher", "task": task})
	execTool(t, sup, SpawnToolName, string(args))
	execTool(t, sup, ReportToolName, `{"name":"researcher-1"}`)

	env.mu.Lock()
	defer env.mu.Unlock()
	if len(env.requests) == 0 {
		t.Fatal("the child made no request")
	}
	var users []string
	for _, m := range env.requests[0] {
		if m.Role == llm.RoleUser {
			users = append(users, m.Content)
		}
		for _, word := range []string{"orchestrator's brief", "Author", "author:"} {
			if strings.Contains(m.Content, word) {
				t.Errorf("a %s message names an author (%q):\n%s", m.Role, word, m.Content)
			}
		}
	}
	if len(users) != 1 || users[0] != task {
		t.Fatalf("the first request should carry the task alone as its user message, got %q", users)
	}
	if brief := userEntries(sup, "researcher-1")[0]; brief.Text != task {
		t.Errorf("the transcript's brief is not what the child was sent: %q", brief.Text)
	}
}
