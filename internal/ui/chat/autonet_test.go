package chat

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/sandbox/hostnet"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

const netCommand = "go mod download"

// netModel is an auto-mode session whose contained commands run behind auto
// mode's network: the first run of netCommand is refused proxy.golang.org,
// and a run after the person granted it succeeds. Grants reach the network
// through the session's host-grant sink, as they do in a real session.
func netModel(t *testing.T, width int) (Model, *hostnet.Net, *[]string) {
	t.Helper()
	n := hostnet.New()
	var ran []string
	run := func(_ context.Context, command string) tools.ExecResult {
		ran = append(ran, command)
		if slices.Contains(n.Grants(), "proxy.golang.org") {
			return tools.ExecResult{Output: "go: downloading example.com/x v1.0.0", Outcome: tools.ExecSucceeded}
		}
		return hostnet.WithRefusals(tools.ExecResult{Output: "go: proxy.golang.org: 403 Forbidden", ExitCode: 1, Outcome: tools.ExecExited},
			[]string{"proxy.golang.org"}, true)
	}
	m := gatedModelWith(t, nil, nil, Wiring{
		Mode:       permission.ModeAuto,
		HostGrants: n.SetGrants,
		Runner:     legacyRunner(func(context.Context, string) (string, int) { return "uncontained", 0 }),
		Containment: Containment{
			Status: "contained: bwrap (workspace profile)", Mechanism: "bwrap",
			Profile: "workspace", Network: true, Net: n, Run: run,
		},
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
	m = updated.(Model)
	m.state = stateStreaming
	return m, n, &ran
}

// callCommand puts one execute_command call to the session.
func callCommand(t *testing.T, m Model, id string) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(toolCallsMsg{calls: []llm.ToolCall{
		{ID: id, Name: "execute_command", Arguments: `{"command":"` + netCommand + `"}`},
	}})
	return updated.(Model), cmd
}

// refusedOnce runs netCommand once under the policy's own yes (the session
// allowlist in auto mode) and lands its refused result.
func refusedOnce(t *testing.T, m Model) Model {
	t.Helper()
	m.policy.commands = []string{"go mod"}
	m, cmd := callCommand(t, m, "call_1")
	if m.state != stateRunningCmd {
		t.Fatalf("the allowlisted command should run unasked in auto mode (state %v)", m.state)
	}
	updated, _ := m.Update(driveCmdDone(t, cmd))
	m = updated.(Model)
	m.state = stateStreaming
	return m
}

func TestAutoNet_TheModeIsToldToTheNetwork(t *testing.T) {
	m, n, _ := netModel(t, 110)
	if !n.Auto() {
		t.Fatal("an auto-mode session must hold its commands to the allowlist")
	}
	m.applyMode(permission.ModeManual)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 40})
	_ = updated
	if n.Auto() {
		t.Fatal("out of auto mode the profile's network is back")
	}
}

func TestAutoNet_TheCardsNetworkRowSaysTheAllowlist(t *testing.T) {
	m, n, _ := netModel(t, 130)
	m, _ = callCommand(t, m, "call_1")
	card := strings.Join(m.confirmLines(), "\n")
	if !strings.Contains(card, "network   allowlist · none") {
		t.Fatalf("the network row must say the allowlist in force:\n%s", card)
	}
	n.SetGrants([]string{"proxy.golang.org"})
	m.approval.blast = m.resolveRadius(m.approval.request)
	if card = strings.Join(m.confirmLines(), "\n"); !strings.Contains(card, "network   allowlist · 1 host") || !strings.Contains(card, "only proxy.golang.org") {
		t.Fatalf("the row names the hosts in force:\n%s", card)
	}
}

// The refusal is named, the same line's next run is put to the person with
// the grant leading the list, and the grant lets the run through.
func TestAutoNet_ARefusedHostIsGrantedFromTheCard(t *testing.T) {
	m, n, ran := netModel(t, 130)
	m = refusedOnce(t, m)
	if m.policy.netRefused == nil || !slices.Equal(m.policy.netRefused.Hosts, []string{"proxy.golang.org"}) {
		t.Fatalf("the refusal was not kept: %+v", m.policy.netRefused)
	}

	m, _ = callCommand(t, m, "call_2")
	if m.state != stateConfirmRun {
		t.Fatalf("a refused line's next run must be put to the person, even under a grant (state %v)", m.state)
	}
	card := strings.Join(m.confirmLines(), "\n")
	if !strings.Contains(card, "refused   proxy.golang.org") {
		t.Fatalf("the card must name the refused host:\n%s", card)
	}
	offers, options := m.grantOffers(m.approval.request)
	if len(offers) == 0 || offers[0].netHost != "proxy.golang.org" || options[0].Label != "proxy.golang.org" {
		t.Fatalf("the network grant must lead the list: %+v", options)
	}
	next, cmd := m.takeGrant(offers[0])
	m = next.(Model)
	if !slices.Equal(n.Grants(), []string{"proxy.golang.org"}) {
		t.Fatalf("the grant must reach the network: %v", n.Grants())
	}
	if !slices.Contains(m.policy.hosts, "proxy.golang.org") {
		t.Fatalf("the grant is a session host grant: %v", m.policy.hosts)
	}
	done := driveCmdDone(t, cmd)
	if len(done.result.RefusedHosts) != 0 || len(*ran) != 2 {
		t.Fatalf("the run after the grant reaches the host: %+v, ran %v", done.result, *ran)
	}
	updated, _ := m.Update(done)
	if updated.(Model).policy.netRefused != nil {
		t.Fatal("a run that was refused nothing clears the refusal")
	}
}

// Only the same line is asked about, and only in auto mode: another command
// runs as the policy says, and out of auto mode nothing is held.
func TestAutoNet_OnlyTheRefusedLineIsAsked(t *testing.T) {
	m, _, _ := netModel(t, 110)
	m = refusedOnce(t, m)
	if m.netAsk(&approvalRequest{kind: approvalExec, command: "go build ./..."}) {
		t.Fatal("another line is not the refused one")
	}
	if !m.netAsk(&approvalRequest{kind: approvalExec, command: netCommand}) {
		t.Fatal("the refused line is asked about")
	}
	m.containment.Net.SetAuto(false)
	if m.netAsk(&approvalRequest{kind: approvalExec, command: netCommand}) {
		t.Fatal("out of auto mode the network is open, and nothing is held")
	}
}

// Each refused host is a row of its own, granted on its own, drawn whole:
// a host too long for the width is not offered, and no local address is.
func TestAutoNet_EachHostIsItsOwnGrant(t *testing.T) {
	m, _, _ := netModel(t, 60)
	long := strings.Repeat("a", 40) + ".example.com"
	m.noteNetRefusal(netCommand, []string{"proxy.golang.org", "sum.golang.org", long, "169.254.169.254", "::ffff:127.0.0.1"})
	req := &approvalRequest{kind: approvalExec, command: netCommand}
	offers, options := m.netGrantOffers(req)
	if len(offers) != 2 || offers[0].netHost != "proxy.golang.org" || offers[1].netHost != "sum.golang.org" {
		t.Fatalf("one row per host that fits, none for a local address: %+v", offers)
	}
	for _, o := range options {
		if o.Label != "proxy.golang.org" && o.Label != "sum.golang.org" {
			t.Fatalf("the host is the row's label: %+v", o)
		}
	}
	if !slices.Contains(m.policy.netRefused.Withheld, "169.254.169.254") || !strings.Contains(m.policy.netRefused.Why, "local address") {
		t.Fatalf("a local address is named and withheld: %+v", m.policy.netRefused)
	}
	m.approval.request, m.pendingRun = req, netCommand
	next, _ := m.takeGrant(offers[0])
	if got := next.(Model).policy.hosts; !slices.Equal(got, []string{"proxy.golang.org"}) {
		t.Fatalf("one row grants one host: %v", got)
	}
}

// Only local addresses refused: named, and nothing to ask about.
func TestAutoNet_ALocalAddressIsNotOffered(t *testing.T) {
	m, _, _ := netModel(t, 110)
	m.noteNetRefusal(netCommand, []string{"127.0.0.1", "fd00::1"})
	if m.netAsk(&approvalRequest{kind: approvalExec, command: netCommand}) {
		t.Fatal("a local address is not a grant to ask for")
	}
	if f, ok := m.refusedField(netCommand, m.wiring.Workspace); !ok || !strings.Contains(f.Value, "127.0.0.1") || !strings.Contains(f.Detail, "not grantable from the card") {
		t.Fatalf("the row names it and says why: %+v", f)
	}
}

// A yes on the retry card without a grant is the person's answer: the model
// is told not to come back for the host, and it is not asked about again.
func TestAutoNet_AYesWithoutAGrantIsAnAnswer(t *testing.T) {
	m, _, _ := netModel(t, 110)
	m = refusedOnce(t, m)
	m, _ = callCommand(t, m, "call_2")
	next, cmd := m.approvePending("")
	m = next.(Model)
	updated, _ := m.Update(driveCmdDone(t, cmd))
	m = updated.(Model)
	var got string
	for _, msg := range m.Messages() {
		if msg.Role == llm.RoleTool && msg.ToolCallID == "call_2" {
			got = msg.Content
		}
	}
	if !strings.Contains(got, "chose not to grant it: do not run this command again for it") {
		t.Fatalf("the model is told the person declined: %q", got)
	}
	if m.netAsk(&approvalRequest{kind: approvalExec, command: netCommand}) {
		t.Fatal("a host the person declined is not asked about again")
	}
}

// A child's routed card for the same line offers no network grant: nobody
// can widen the session's network from it.
func TestAutoNet_AChildsCardOffersNoNetworkGrant(t *testing.T) {
	m, _, _ := netModel(t, 110)
	m = refusedOnce(t, m)
	card := m.childAskCard(&subagent.Ask{Agent: "writer-1", Kind: subagent.AskCommand, Command: netCommand, Title: netCommand})
	if strings.Contains(card.AlwaysHint, "network") {
		t.Fatalf("a child's card offered a network grant: %q", card.AlwaysHint)
	}
	if _, ok := m.refusedField(netCommand, t.TempDir()); ok {
		t.Fatal("a child's workspace carries no refused row")
	}
}

// The scene's route inside the gate: an auto-mode command is refused a host,
// the same line's next run is a card, the network row of [a]'s list grants
// the host, and the command runs again and reaches it.
func TestProgram_ARefusedHostIsGrantedAtTheCard(t *testing.T) {
	n := hostnet.New()
	var ran []string
	run := func(_ context.Context, command string) tools.ExecResult {
		ran = append(ran, command)
		if slices.Contains(n.Grants(), "proxy.golang.org") {
			return tools.ExecResult{Output: "go: downloading example.com/x v1.0.0", Outcome: tools.ExecSucceeded}
		}
		return hostnet.WithRefusals(tools.ExecResult{Output: "403 Forbidden", ExitCode: 1, Outcome: tools.ExecExited},
			[]string{"proxy.golang.org"}, true)
	}
	m, _ := scriptedSessionWith(Wiring{
		Mode:       permission.ModeAuto,
		HostGrants: n.SetGrants,
		Runner:     legacyRunner(func(context.Context, string) (string, int) { return "", 0 }),
		Containment: Containment{Status: "contained: bwrap (workspace profile)", Mechanism: "bwrap",
			Profile: "workspace", Network: true, Net: n, Run: run},
	}, commandTurn(nil, netCommand), commandTurn(nil, netCommand), programTurn{text: "The modules are down."})
	m.policy.commands = []string{"go mod"}
	tm := runProgram(t, m)

	send(tm, "download the modules")
	waitForText(t, tm, "proxy.golang.org · [a] grants it")
	tm.Send(programHandover)
	programPress(t, tm, "a")
	waitForText(t, tm, "grant it, and run")
	programPress(t, tm, "enter")
	waitForText(t, tm, "The modules are down")

	frame := finalFrame(t, tm)
	if len(ran) != 2 || !slices.Equal(n.Grants(), []string{"proxy.golang.org"}) {
		t.Fatalf("the grant must reach the network and the line run twice: ran %v, grants %v\n%s", ran, n.Grants(), frame)
	}
}

// TestGolden_AutoNetCard captures the command card under auto mode's
// network: the allowlist row on a first ask, and the refused row with the
// grant list open on the refused line's next run.
func TestGolden_AutoNetCard(t *testing.T) {
	captureGolden(t, "auto-net-card", "the command card under auto mode's network", goldenWidths,
		func(width int) []golden.Panel {
			first, _, _ := netModel(t, width)
			first, _ = callCommand(t, first, "call_1")
			first.syncViewport()

			retry, _, _ := netModel(t, width)
			retry = refusedOnce(t, retry)
			retry, _ = callCommand(t, retry, "call_2")
			retry.syncViewport()
			opened, _ := retry.openGrantChoice()
			grants := opened.(Model)

			two, _, _ := netModel(t, width)
			two = refusedOnce(t, two)
			two.noteNetRefusal(netCommand, []string{"proxy.golang.org", "sum.golang.org"})
			two, _ = callCommand(t, two, "call_2")
			two.syncViewport()
			openedTwo, _ := two.openGrantChoice()

			local, _, _ := netModel(t, width)
			local = refusedOnce(t, local)
			local.noteNetRefusal(netCommand, []string{"169.254.169.254"})
			local.approval.blast = local.commandRadius(netCommand, cardContainment{assistant: true, mechanism: "bwrap"})
			local.pendingRun, local.state = netCommand, stateConfirmRun
			local.approval.request = &approvalRequest{kind: approvalExec, command: netCommand}
			local.syncViewport()
			return []golden.Panel{
				{Label: "auto · a command asked about: the network is the allowlist", View: strings.Join(first.confirmPanelLines(), "\n")},
				{Label: "auto · the refused line again: the host is named", View: strings.Join(retry.confirmPanelLines(), "\n")},
				{Label: "auto · [a]: the network grant leads the list", View: strings.Join(grants.confirmPanelLines(), "\n")},
				{Label: "auto · [a] on two refused hosts: one row each, each whole", View: strings.Join(openedTwo.(Model).confirmPanelLines(), "\n")},
				{Label: "auto · a refused local address: named, and no grant offered", View: strings.Join(local.confirmPanelLines(), "\n")},
			}
		})
}
