package cli

// The trust review at the door: a session on a checkout that is untrusted or
// changed opens on what the checkout declares, before anything it declares is
// loaded, so an accept there is in force in that same session.
// See docs/capabilities/approvals-and-safety.md#the-review-before-the-session.

import (
	"errors"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/cli/trustgate"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/logs"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/chat"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

// The review's seams. Each is a variable so a test can count what a start
// reads and answer the screen without a terminal; nothing but a test assigns
// them. reviewSaid is what the review at this start ended in, for the start
// screen's trust row, since the line on stderr is under the chat's screen.
var (
	buildReading   = trustreview.Build
	runReview      = runReviewProgram
	reviewTerminal = func() bool { return isTerminal(os.Stdin) && isTerminal(os.Stdout) }
	runPass        = runChatSession
	reviewSaid     components.StartNote
)

// reviewTrust is the door's gate. It shows the review only to a person at a
// terminal, in a process no session started, with the review not turned off,
// on a checkout that has something waiting; everything it asks before that is
// already held, so a checkout with nothing waiting costs nothing. After an
// accept the configuration is settled again, and what session was given
// before the door from the old answer is built again from the new one.
func reviewTrust(cmd *cobra.Command, session *chatSession) error {
	if fromSession() || !reviewTerminal() || ConfigFrom(cmd.Context()).Trust.ReviewDisabled {
		return nil
	}
	t := projectTrust()
	if !trustgate.Waiting(t) {
		return nil
	}
	done, _, err := reviewAt(t, true, session.lspWithheld)
	if err != nil {
		value, detail := trustgate.Said(err)
		reviewSaid = components.StartNote{Label: "review", Value: value, Detail: detail}
		fmt.Fprintln(os.Stderr, "trust: "+err.Error())
	}
	if !done {
		return nil
	}
	cfg, err := settleAccepted(cmd)
	if err != nil {
		return err
	}
	session.skills = loadSkills()
	session.web = openWebTools(cfg)
	// The language servers are built again whether or not the session had any:
	// an untrusted checkout was given none, and the accept is what lets them
	// start.
	// See docs/capabilities/approvals-and-safety.md#a-language-server-starts-only-in-a-trusted-checkout.
	if session.lsp != nil {
		session.lsp.Close()
	}
	session.lsp, session.lspWithheld = openSessionLSP(cmd.Context())
	return nil
}

// settleAccepted settles configuration under an answer just recorded. The
// retention windows were spent when the store was first opened, before the
// answer; the log level and the collector are read again.
func settleAccepted(cmd *cobra.Command) (config.Config, error) {
	cfg, err := settleConfig(cmd)
	if err != nil {
		return cfg, err
	}
	_ = logs.SetLevel(cfg.Logs.Level)
	if cfg.Otel.Endpoint != "" {
		setObserveExport(cfg.Otel.Endpoint)
	}
	return cfg, nil
}

// runChatPasses is a conversation session and, where its screen ended on the
// restart key, the same conversation opened again in a new pass once the
// first has been closed whole, as a quit closes it: its store handles, its
// servers, its commands and its lock are gone before the second assembles.
// Each pass is built from the command's flags afresh (build), so nothing the
// first held is handed on; the second settles configuration under the answer
// the person gave, opens the slot as a resume would and is given no first
// message. A pass that cannot start is the person's error and a normal exit,
// with the conversation on disk and the command that reopens it said.
// Only a key press in a pass asks for another, so the loop cannot go round
// by itself.
// See docs/capabilities/sessions-and-memory.md#a-restart-in-place-is-a-resume.
func runChatPasses(cmd *cobra.Command, args []string, session chatSession, build func() chatSession) error {
	kind := session.kind
	err := runPass(cmd, args, session)
	for {
		var again trustgate.Restart
		if !errors.As(err, &again) {
			return err
		}
		reviewSaid = components.StartNote{}
		if _, err = settleAccepted(cmd); err == nil {
			session = build()
			session.continueLast, session.resumePick, session.resumeName = false, false, again.Slot
			err = runPass(cmd, nil, session)
		}
		if err != nil && !errors.As(err, &again) {
			fmt.Fprintln(os.Stderr, "restart: the session did not start again; the conversation is saved, and `shhh "+kind+" --continue` opens it")
		}
	}
}

// reviewAt is the review of t through this process's store and screen
// (trustgate.Door), with the receipt of an accept. A process a session
// started answers nothing, here as anywhere. servers is the language servers
// an accept would let start, which the review says in a sentence.
func reviewAt(t trust.Trust, honourDecline bool, servers []string) (done bool, row report.Row, err error) {
	switch {
	case fromSession():
		return false, row, errTrustFromSession
	case !trustgate.AtRoot(t, workingDir()):
		return false, row, trustgate.NotAtRoot(shortPath(t.Root))
	}
	door := trustgate.Door{Build: buildReading, Show: runReview, Open: openGateStore, Servers: servers,
		Accept: func(r trustreview.Reading) (err error) { row, err = acceptReading(r); return err }}
	done, err = door.Review(t, honourDecline)
	return done, row, err
}

// openGateStore is the review's own handle on the store.
func openGateStore() (trustgate.Store, error) {
	db, err := openStore()
	if err != nil {
		return nil, err
	}
	return db, nil
}

// sessionReview is what backs /trust in a running session: the review of the
// checkout as it stands when asked, through the same door as the start's, so
// an accept passes the same check and is recorded by the same path. The
// answer is recorded at once and loads as its closing line says
// (reviewClosing). Nothing to review is the zero value, and /trust is
// the manager's.
func sessionReview(resume string, servers []string) func() chat.TrustReview {
	return func() chat.TrustReview {
		forgetProjectTrust()
		t := projectTrust()
		if !trustgate.Waiting(t) {
			return chat.TrustReview{}
		}
		var row report.Row
		door := trustgate.Door{Build: buildReading, Open: openGateStore, Servers: servers,
			Accept: func(r trustreview.Reading) (err error) { row, err = acceptReading(r); return err }}
		var screen *trustreview.Screen
		var answer func(trustreview.Answer) (bool, error)
		var err error
		switch {
		case fromSession():
			err = errTrustFromSession
		case !trustgate.AtRoot(t, workingDir()):
			err = trustgate.NotAtRoot(shortPath(t.Root))
		default:
			screen, answer, err = door.Pane(t)
		}
		if err != nil {
			return chat.TrustReview{Say: err.Error()}
		}
		return chat.TrustReview{Screen: screen, Answer: func(a trustreview.Answer) (string, bool) {
			done, err := answer(a)
			switch {
			case err != nil:
				return err.Error(), false
			case done:
				return reviewClosing(row, t, resume, servers), true
			}
			return "carried on without: nothing this checkout declares loads, and the review stays out of the start until its files change; /trust opens it again", false
		}}
	}
}

// reviewClosing is the line an accept in a session ends on: what was
// recorded, what takes effect now and what waits for the next session (t is
// the standing before the accept, which says whether the checkout was held),
// and how to pick the conversation up in a new one.
func reviewClosing(row report.Row, t trust.Trust, resume string, servers []string) string {
	return trustLine(row) + " — " + trustTakesEffect(t, true, servers) +
		" To pick this conversation up in a new session, quit and run `" + resume + "`."
}

// acceptReading records the reading that was shown, read against the tree as
// it stands after the key: what is recorded is the fingerprint the person
// was shown, never a fresh reading the screen never drew.
func acceptReading(r trustreview.Reading) (report.Row, error) {
	forgetProjectTrust()
	now := projectTrust()
	if err := trustgate.Verify(r, now); err != nil {
		return report.Row{}, err
	}
	db, err := openStore()
	if err != nil {
		return report.Row{}, err
	}
	defer db.Close()
	return setProjectTrust(db, now, true)
}

// runReviewProgram shows the screen on the take-over host and returns its
// answer. A program that ends in an error, the terminal closing included, is
// an error and never an answer; the interrupt quits with no answer.
func runReviewProgram(s *trustreview.Screen) (trustreview.Answer, error) {
	width, height, err := trustgate.Fits(os.Stdout.Fd())
	if err != nil {
		return trustreview.Back, err
	}
	s.SetSize(width, height)
	answer := trustreview.Back
	host := newScreenModel[trustreview.Answer](trustgate.Settle(s), width, func(done bool, a trustreview.Answer) tea.Cmd {
		if !done {
			return nil
		}
		answer = a
		return tea.Quit
	})
	if _, err := newProgram(host).Run(); err != nil {
		return trustreview.Back, err
	}
	return answer, nil
}

// trustCommand is `shhh trust` granting: the review in a terminal where
// there is something to review, and the record as the tree stands otherwise
// and under --yes, which is also the way to accept a checkout the review
// could not show in full.
func trustCommand(cmd *cobra.Command, yes bool) error {
	out := cmd.OutOrStdout()
	t := projectTrust()
	if !yes && reviewTerminal() && trustgate.Waiting(t) && !fromSession() {
		done, row, err := reviewAt(t, false, withheldServers(t, ConfigFrom(cmd.Context())))
		if done {
			return report.Fprintln(out, row)
		}
		return err
	}
	db, err := openStore()
	if err != nil {
		return fmt.Errorf("the local store is unavailable, so trust cannot be recorded: %w", err)
	}
	defer db.Close()
	if yes {
		forgetProjectTrust()
		t = projectTrust()
	}
	row, err := setProjectTrust(db, t, true)
	if err != nil {
		return err
	}
	if err := report.Fprintln(out, row); err != nil || !yes {
		return err
	}
	for _, line := range trustgate.Counts(walkCovered(t.Root)) {
		fmt.Fprintln(out, "    "+line)
	}
	return nil
}
