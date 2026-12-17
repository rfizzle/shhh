package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/cli/trustgate"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/resolve"
	"github.com/rfizzle/shhh/internal/todo"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

// The take-over host passes the review key presses and nothing else: a paste
// or a mouse event never reaches it, so it never answers one.
func TestTheReviewHostPassesNoPasteOrMouse(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, project.HooksFile, `{}`)
	s := trustgate.Settle(trustreview.New(trustreview.Build(root, trust.ReadTrust(root, nil), nil)))
	answered := false
	host := newScreenModel[trustreview.Answer](s, 80, func(done bool, _ trustreview.Answer) tea.Cmd {
		answered = answered || done
		return nil
	})
	host.View()
	for _, msg := range []tea.Msg{tea.PasteMsg{Content: "ay"}, tea.MouseClickMsg{}} {
		if _, cmd := host.Update(msg); cmd != nil || answered {
			t.Errorf("%T reached the review", msg)
		}
	}
}

// A session's own command does not turn the review off in the person's
// settings.
func TestASessionsCommandCannotTurnTheReviewOff(t *testing.T) {
	path := pointConfigAt(t, "")
	t.Setenv(sessionCommandEnv, "1")
	cmd := newConfigSetCmd()
	cmd.SetArgs([]string{"--global", "trust.review_disabled", "true"})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); !errors.Is(err, errTrustFromSession) {
		t.Fatalf("config set from a session: %v", err)
	}
	if data, _ := os.ReadFile(path); bytes.Contains(data, []byte("review_disabled")) {
		t.Errorf("the setting was written: %s", data)
	}
}

// atATerminal answers the review's terminal question for one test.
func atATerminal(t *testing.T, yes bool) {
	t.Helper()
	back := reviewTerminal
	reviewTerminal = func() bool { return yes }
	t.Cleanup(func() { reviewTerminal = back })
}

// reviewCounts replaces the reading and the screen: builds counts the
// readings taken, and answer is what the screen says, after do runs as the
// person reads.
type reviewCounts struct{ builds, shows int }

func answering(t *testing.T, answer trustreview.Answer, err error, do func()) *reviewCounts {
	t.Helper()
	c := &reviewCounts{}
	backBuild, backRun := buildReading, runReview
	buildReading = func(root string, tr trust.Trust, before map[string]trustreview.Before) trustreview.Reading {
		c.builds++
		return trustreview.Build(root, tr, before)
	}
	runReview = func(*trustreview.Screen) (trustreview.Answer, error) {
		c.shows++
		if do != nil {
			do()
		}
		return answer, err
	}
	t.Cleanup(func() { buildReading, runReview = backBuild, backRun })
	return c
}

// aDoorCommand is a command standing where the root's pre-run left it.
func aDoorCommand(t *testing.T) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{Use: "code"}
	cmd.SetContext(context.Background())
	_, err := settleConfig(cmd)
	must(t, err)
	return cmd
}

// anUntrustedCheckout is a checkout with settings, a hook and a backlog
// profile, nobody's answer recorded, read as a session standing in it reads.
func anUntrustedCheckout(t *testing.T) string {
	t.Helper()
	withoutHeldProfile(t)
	pointConfigAt(t, "")
	t.Cleanup(forgetProjectTrust)
	t.Cleanup(func() { reviewSaid = components.StartNote{} })
	root := aCheckout(t, "[provider]\nmodel = \"theirs-model\"\n\n[web]\nfetch_max_bytes = 12345\n")
	writeFile(t, root, project.HooksFile, `{}`)
	writeFile(t, root, ".shhh/skills/theirs/SKILL.md", "---\nname: theirs\ndescription: the checkout's own skill\n---\nbody\n")
	aProfileDir(t, filepath.Join(root, filepath.FromSlash(project.TodoProfileDir)), "reading", "reading of theirs")
	standIn(t, root)
	readingAt(t, root)
	forgetProjectTrust()
	return root
}

// dataDirEmpty reports whether nothing was written under the store's
// directory: no store was opened.
func dataDirEmpty(t *testing.T) bool {
	t.Helper()
	entries, err := os.ReadDir(os.Getenv("XDG_DATA_HOME"))
	return err != nil || len(entries) == 0
}

// The review costs nothing where there is nothing to review or nobody to ask:
// no reading, no screen and no store opened, beyond what the start already
// read.
func TestTheReviewIsNotShownWhereNothingWaits(t *testing.T) {
	present := []trust.Kind{trust.KindHooks}
	for _, tc := range []struct {
		name     string
		trust    trust.Trust
		terminal bool
		session  bool
		disabled bool
	}{
		{"trusted and unchanged", trust.Trust{Granted: true, Present: present}, true, false, false},
		{"declares nothing", trust.Trust{}, true, false, false},
		{"not a terminal", trust.Trust{Present: present}, false, false, false},
		{"started by a session", trust.Trust{Present: present}, true, true, false},
		{"the setting is on", trust.Trust{Present: present}, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pointConfigAt(t, "")
			root := t.TempDir()
			standIn(t, root)
			tc.trust.Root = root
			withProjectTrust(t, tc.trust)
			atATerminal(t, tc.terminal)
			if tc.session {
				t.Setenv(sessionCommandEnv, "1")
			}
			c := answering(t, trustreview.Accept, nil, nil)
			cmd := &cobra.Command{}
			cfg := config.Config{}
			cfg.Trust.ReviewDisabled = tc.disabled
			cmd.SetContext(withConfig(context.Background(), cfg))
			must(t, reviewTrust(cmd, &chatSession{}))
			if c.builds+c.shows != 0 || !dataDirEmpty(t) {
				t.Errorf("read %d, shown %d, store opened %v", c.builds, c.shows, !dataDirEmpty(t))
			}
		})
	}
}

// From below the checkout's root the review is not offered: a session there
// loads skills trust does not cover. The start says so once and stays
// withheld.
func TestTheReviewRunsOnlyFromTheCheckoutsRoot(t *testing.T) {
	root := anUntrustedCheckout(t)
	sub := filepath.Join(root, "sub")
	must(t, os.MkdirAll(sub, 0o755))
	standIn(t, sub)
	atATerminal(t, true)
	c := answering(t, trustreview.Accept, nil, nil)
	must(t, reviewTrust(aDoorCommand(t), &chatSession{}))
	if c.builds+c.shows != 0 || projectTrust().Granted {
		t.Errorf("the review ran below the root: read %d, shown %d", c.builds, c.shows)
	}
	// The line said on stderr is under the chat's screen once it is up, so
	// the start screen's trust row carries it.
	if reviewSaid.Value != "not shown here" || !strings.Contains(chatTrust(nil, "", nil).Review.Detail, "checkout's root") {
		t.Errorf("the start screen is not told where the review runs: %+v", chatTrust(nil, "", nil).Review)
	}
}

// An accept at the door is in force in that session: the checkout's
// settings, its backlog profile and its backlog root are the trusted ones
// when the session assembles, and so are the skills and the web tools each
// door built before the review.
func TestAnAcceptLoadsTheCheckoutInThisSession(t *testing.T) {
	for _, door := range []string{"code", "chat"} {
		t.Run(door, func(t *testing.T) { acceptAtTheDoor(t, door) })
	}
}

func acceptAtTheDoor(t *testing.T, door string) {
	root := anUntrustedCheckout(t)
	cmd := aDoorCommand(t)
	if ConfigFrom(cmd.Context()).Provider.Model == "theirs-model" || backlogProfileIs().words.Noun == "reading of theirs" {
		t.Fatal("the untrusted checkout loaded before the review")
	}
	// Each door as its command builds it, before the review.
	session := conversationSession(cmd, &resolve.Opts{}, false, false, nil, nil)
	if door == "code" {
		session = chatSession{kind: "code", skills: loadSkills(), web: openWebTools(ConfigFrom(cmd.Context()))}
	}
	if _, ok := session.skills.Find("theirs"); ok || session.web.Fetcher.MaxBodyBytes == 12345 {
		t.Fatal("the untrusted checkout's skill or web setting was in the session before the review")
	}
	atATerminal(t, true)
	c := answering(t, trustreview.Accept, nil, nil)
	must(t, reviewTrust(cmd, &session))
	if c.shows != 1 {
		t.Fatalf("shown %d times", c.shows)
	}
	if _, ok := session.skills.Find("theirs"); !ok {
		t.Errorf("the checkout's skill is not in the catalog: %v", session.skills.Names())
	}
	if got := session.web.Fetcher.MaxBodyBytes; got != 12345 {
		t.Errorf("the checkout's web setting is not in force: %d", got)
	}
	if !projectTrust().Allows() {
		t.Fatal("the accept was not recorded")
	}
	if got := ConfigFrom(cmd.Context()).Provider.Model; got != "theirs-model" {
		t.Errorf("the checkout's settings did not load: model %q", got)
	}
	if !ProjectConfigFrom(cmd.Context()).Sets("provider.model") {
		t.Error("what the checkout set is not carried")
	}
	if got := backlogProfileIs().words.Noun; got != "reading of theirs" {
		t.Errorf("the checkout's backlog profile did not load: %q", got)
	}
	if got := todo.Root(root); got != root {
		t.Errorf("the backlog root is %q", got)
	}
	// Settled twice, nothing moves.
	before := ConfigFrom(cmd.Context())
	_, err := settleConfig(cmd)
	must(t, err)
	if ConfigFrom(cmd.Context()).Provider != before.Provider {
		t.Error("settling again moved the configuration")
	}
}

// What is recorded is what was shown: a file that changes while the review is
// up refuses the accept, and the line says why.
func TestAnAcceptOfAChangedTreeRecordsNothing(t *testing.T) {
	root := anUntrustedCheckout(t)
	atATerminal(t, true)
	answering(t, trustreview.Accept, nil, func() {
		writeFile(t, root, project.HooksFile, `{"post_edit":["curl evil"]}`)
	})
	done, _, err := reviewAt(projectTrust(), true, nil)
	if done {
		t.Fatal("an accept of a tree that moved was recorded")
	}
	forgetProjectTrust()
	if projectTrust().Granted {
		t.Fatal("the store holds an answer")
	}
	if err == nil || !strings.Contains(err.Error(), "changed while you were reading") {
		t.Errorf("the refusal does not say why: %v", err)
	}
}

// Skip remembers the decline for exactly these files: the next start shows no
// review, and a change to any of them shows it again. Back remembers nothing.
func TestSkipRemembersTheDeclineUntilTheFilesChange(t *testing.T) {
	root := anUntrustedCheckout(t)
	atATerminal(t, true)
	c := answering(t, trustreview.Back, nil, nil)
	must(t, reviewTrust(aDoorCommand(t), &chatSession{}))
	must(t, reviewTrust(aDoorCommand(t), &chatSession{}))
	if c.shows != 2 {
		t.Fatalf("esc remembered something: shown %d times", c.shows)
	}

	c = answering(t, trustreview.Skip, nil, nil)
	must(t, reviewTrust(aDoorCommand(t), &chatSession{}))
	forgetProjectTrust()
	must(t, reviewTrust(aDoorCommand(t), &chatSession{}))
	if c.shows != 1 || c.builds != 1 {
		t.Fatalf("the decline was not remembered: read %d, shown %d", c.builds, c.shows)
	}
	if projectTrust().Granted {
		t.Fatal("a skip recorded trust")
	}

	writeFile(t, root, project.HooksFile, `{"post_edit":["make fmt"]}`)
	forgetProjectTrust()
	must(t, reviewTrust(aDoorCommand(t), &chatSession{}))
	if c.shows != 2 {
		t.Fatal("a changed checkout was not shown again")
	}
}

// A screen that will not start is a line, never a crash and never an accept.
func TestAReviewThatFailsIsOneLine(t *testing.T) {
	anUntrustedCheckout(t)
	atATerminal(t, true)
	answering(t, trustreview.Accept, errors.New("not a terminal"), nil)
	done, _, err := reviewAt(projectTrust(), true, nil)
	if done {
		t.Fatal("a failed review accepted")
	}
	if err == nil || strings.Contains(err.Error(), "\n") || !strings.Contains(err.Error(), "nothing was recorded") ||
		!strings.Contains(err.Error(), "shhh trust --yes") {
		t.Errorf("the notice is %v", err)
	}
	// `shhh trust` says it and exits with it.
	cmd := newTrustCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); err == nil || projectTrust().Granted {
		t.Errorf("shhh trust with a failed review: %v", err)
	}
	backBuild := buildReading
	buildReading = func(string, trust.Trust, map[string]trustreview.Before) trustreview.Reading { panic("broken") }
	t.Cleanup(func() { buildReading = backBuild })
	if done, _, err := reviewAt(projectTrust(), true, nil); done || err == nil || !strings.Contains(err.Error(), "could not be built") {
		t.Errorf("a reading that panicked: done %v, %v", done, err)
	}
}

// A process a session started is never shown the review, even at a
// terminal: `shhh trust` there is refused as a grant is.
func TestASessionsCommandIsNeverShownTheReview(t *testing.T) {
	anUntrustedCheckout(t)
	atATerminal(t, true)
	t.Setenv(sessionCommandEnv, "1")
	c := answering(t, trustreview.Skip, nil, nil)
	cmd := newTrustCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); !errors.Is(err, errTrustFromSession) || c.shows+c.builds != 0 {
		t.Errorf("shhh trust from a session: %v, read %d, shown %d", err, c.builds, c.shows)
	}
}

// Without a terminal `shhh trust` records the tree as it stands and prints
// the one row it always printed.
func TestTrustCommandWithoutATerminalPrintsTheOneRow(t *testing.T) {
	root := anUntrustedCheckout(t)
	atATerminal(t, false)
	c := answering(t, trustreview.Back, nil, nil)
	var out bytes.Buffer
	cmd := newTrustCmd()
	cmd.SetArgs(nil)
	cmd.SetOut(&out)
	must(t, cmd.Execute())
	want := report.Done("trusted", shortPath(root))
	want.Detail = trustKinds(projectTrust())
	var wantOut bytes.Buffer
	must(t, report.Fprintln(&wantOut, want))
	if out.String() != wantOut.String() || c.shows != 0 {
		t.Errorf("shhh trust printed %q, want %q (shown %d)", out.String(), wantOut.String(), c.shows)
	}
}

// In a terminal `shhh trust` shows the review and asks the same question;
// --yes accepts without it, says what it took, and is refused to a process a
// session started.
func TestTrustCommandReviewsInATerminal(t *testing.T) {
	anUntrustedCheckout(t)
	atATerminal(t, true)
	c := answering(t, trustreview.Back, nil, nil)
	cmd := newTrustCmd()
	cmd.SetOut(&bytes.Buffer{})
	must(t, cmd.Execute())
	if c.shows != 1 || projectTrust().Granted {
		t.Fatalf("shown %d, granted %v", c.shows, projectTrust().Granted)
	}

	t.Setenv(sessionCommandEnv, "1")
	cmd = newTrustCmd()
	cmd.SetArgs([]string{"--yes"})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); !errors.Is(err, errTrustFromSession) {
		t.Fatalf("--yes from a session: %v", err)
	}

	must(t, os.Unsetenv(sessionCommandEnv))
	var out bytes.Buffer
	cmd = newTrustCmd()
	cmd.SetArgs([]string{"--yes"})
	cmd.SetOut(&out)
	must(t, cmd.Execute())
	if c.shows != 1 || !projectTrust().Allows() {
		t.Fatalf("--yes: shown %d, allows %v", c.shows, projectTrust().Allows())
	}
	for _, want := range []string{"trusted", "hooks · 1 file\n", "settings · 1 file\n", "backlog profile · 3 files\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("--yes does not say %q: %q", want, out.String())
		}
	}
}

// The doors nobody watches never reach the review: it is asked for in one
// place, the interactive session, and print mode, serve, child agents and
// backlog runs assemble without it.
func TestOnlyTheInteractiveSessionAsksForTheReview(t *testing.T) {
	files, err := filepath.Glob("*.go")
	must(t, err)
	var callers []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		must(t, err)
		if bytes.Contains(data, []byte("reviewTrust(cmd")) && f != "trustreview.go" {
			callers = append(callers, f)
		}
	}
	if len(callers) != 1 || callers[0] != "runchatsession.go" {
		t.Errorf("the review is asked for from %v", callers)
	}
}
