package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/spf13/cobra"

	"github.com/rfizzle/shhh/internal/cli/trustgate"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// passes runs runChatPasses over a fake pass: each call is handed to step,
// which answers what that pass ended in. It reports the sessions and first
// messages the passes were given and how many times a session was built.
func passes(t *testing.T, cmd *cobra.Command, step func(n int) error) (got []chatSession, args [][]string, built int) {
	t.Helper()
	was := runPass
	t.Cleanup(func() { runPass = was })
	runPass = func(_ *cobra.Command, a []string, s chatSession) error {
		got, args = append(got, s), append(args, a)
		return step(len(got))
	}
	build := func() chatSession {
		built++
		return chatSession{kind: "code", continueLast: true, resumeName: "named", web: nil}
	}
	if err := runChatPasses(cmd, []string{"first message"}, build(), build); err != nil {
		t.Fatalf("the passes ended in %v", err)
	}
	return got, args, built
}

// A restart opens the slot the first pass was saved in, as a resume does, on
// a session built afresh, with no first message and under the answer the
// first pass recorded; the second pass has nothing to ask for another.
func TestARestartOpensTheSameConversationOnAFreshSession(t *testing.T) {
	anUntrustedCheckout(t)
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	cfg, err := settleConfig(cmd)
	if err != nil || cfg.Web.FetchMaxBytes == 12345 {
		t.Fatalf("the fixture's settings are in force before the answer: %v %d", err, cfg.Web.FetchMaxBytes)
	}
	reviewSaid = components.StartNote{Label: "review", Value: "did not run"}

	got, args, built := passes(t, cmd, func(n int) error {
		if n == 1 {
			// The accept in the first session, as it records one.
			db, err := openStore()
			if err != nil {
				return err
			}
			defer db.Close()
			if _, err := setProjectTrust(db, projectTrust(), true); err != nil {
				return err
			}
			return trustgate.Restart{Slot: "2026-12-02 10:00:00"}
		}
		return nil
	})
	if len(got) != 2 || built != 2 {
		t.Fatalf("%d passes over %d sessions, want two of each", len(got), built)
	}
	if args[0][0] != "first message" || args[1] != nil {
		t.Errorf("first messages %v: the second pass must be given none", args)
	}
	second := got[1]
	if second.resumeName != "2026-12-02 10:00:00" || second.continueLast || second.resumePick || !second.wantsResume() {
		t.Errorf("the second pass resumes %+v, not the slot", second)
	}
	if second.vault != nil {
		t.Error("the second session carries a vault the first built")
	}
	if cfg := ConfigFrom(cmd.Context()); cfg.Web.FetchMaxBytes != 12345 {
		t.Errorf("the checkout's accepted settings are not in force for the second pass: %d", cfg.Web.FetchMaxBytes)
	}
	if reviewSaid != (components.StartNote{}) {
		t.Errorf("the first pass's review note is on the second start: %+v", reviewSaid)
	}
}

// A restart that is only a return value cannot start by itself: a pass that
// ends any other way is the end, and a second pass that ends in an error is
// the person's error with the conversation named on disk.
func TestARestartNeverLoopsOnItsOwn(t *testing.T) {
	anUntrustedCheckout(t)
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	if _, err := settleConfig(cmd); err != nil {
		t.Fatal(err)
	}
	for name, first := range map[string]error{"success": nil, "an error": errors.New("broken")} {
		was := runPass
		calls := 0
		runPass = func(*cobra.Command, []string, chatSession) error { calls++; return first }
		err := runChatPasses(cmd, nil, chatSession{kind: "chat"}, func() chatSession { return chatSession{} })
		runPass = was
		if calls != 1 || (err == nil) != (first == nil) {
			t.Errorf("%s: %d passes, error %v", name, calls, err)
		}
	}

	failed := errors.New("config: the checkout's settings are wrong")
	was := runPass
	t.Cleanup(func() { runPass = was })
	calls := 0
	runPass = func(*cobra.Command, []string, chatSession) error {
		calls++
		if calls == 1 {
			return trustgate.Restart{Slot: "s"}
		}
		return failed
	}
	if err := runChatPasses(cmd, nil, chatSession{kind: "chat"}, func() chatSession { return chatSession{} }); !errors.Is(err, failed) || calls != 2 {
		t.Errorf("a second pass that failed to start: %d passes, error %v", calls, err)
	}
}
