package sandbox

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The default profile, with no list, leaves a contained command the whole
// network on both mechanisms: that is what every mode but auto keeps.
func TestTheDefaultProfileKeepsTheWholeNetwork(t *testing.T) {
	testHome(t)
	policy, _ := workspacePolicy(t)
	for _, mechanism := range []string{"bwrap", "sandbox-exec"} {
		s, err := resolvePolicy(policy, mechanism)
		if err != nil {
			t.Fatal(err)
		}
		if !s.network || len(s.hosts) != 0 {
			t.Fatalf("%s: the default profile keeps the network: network=%v hosts=%v", mechanism, s.network, s.hosts)
		}
	}
}

// Auto mode's default takes the command's own network away and leaves it the
// proxy, even with nothing on the list; out of auto, and under the netless
// profile, and where nothing can hold a list, the profile's answer stands.
func TestAutoModeHoldsTheNetworkToTheList(t *testing.T) {
	testHome(t)
	policy, _ := workspacePolicy(t)
	n := NewNet()
	policy.Net, policy.NetToken = n, "tok"

	s, err := resolvePolicy(policy, "bwrap")
	if err != nil {
		t.Fatal(err)
	}
	if !s.network || s.listed {
		t.Fatalf("out of auto mode the default profile is unchanged: network=%v listed=%v", s.network, s.listed)
	}

	n.SetAuto(true)
	for _, mechanism := range []string{"bwrap", "sandbox-exec"} {
		s, err := resolvePolicy(policy, mechanism)
		if err != nil {
			t.Fatal(err)
		}
		if s.network || !s.listed || s.net != n || s.token != "tok" || len(s.hosts) != 0 {
			t.Fatalf("%s: auto mode is the proxy alone: network=%v listed=%v hosts=%v", mechanism, s.network, s.listed, s.hosts)
		}
	}
	s, err = resolvePolicy(policy, "")
	if err != nil {
		t.Fatal(err)
	}
	if !s.network || s.listed {
		t.Fatalf("nothing wraps the command, so nothing changes: network=%v listed=%v", s.network, s.listed)
	}
	policy.Profile = ProfileWorkspaceNetless
	s, err = resolvePolicy(policy, "bwrap")
	if err != nil {
		t.Fatal(err)
	}
	if s.network || s.listed {
		t.Fatalf("netless stays netless: network=%v listed=%v", s.network, s.listed)
	}
}

// A wrapped auto command is pointed at the proxy with its token as the
// proxy URL's user, so what the proxy refuses it is filed under it.
func TestAutoModeWrapCarriesTheCommandsToken(t *testing.T) {
	testHome(t)
	stubProxyListener(t)
	policy, _ := workspacePolicy(t)
	policy.Net, policy.NetToken = NewNet(), "abc123"
	policy.Net.SetAuto(true)
	argv, err := Wrap(Availability{Mechanism: "sandbox-exec", OK: true}, policy, "go mod download")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(argv, "HTTPS_PROXY=http://abc123@127.0.0.1:45678") {
		t.Fatalf("the command must reach the proxy under its token: %v", argv)
	}
	if !strings.Contains(argv[2], "(deny network*)") {
		t.Fatalf("an auto command has no network of its own:\n%s", argv[2])
	}
}

// A proxy that cannot start is a command that does not start: it never runs
// on the open network instead.
func TestAutoModeNeverFallsBackToTheOpenNetwork(t *testing.T) {
	testHome(t)
	stubProxyListener(t)
	listenProxy = func(string, string) (net.Listener, error) { return nil, errors.New("no ports") }
	policy, _ := workspacePolicy(t)
	policy.Net = NewNet()
	policy.Net.SetAuto(true)
	_, err := Wrap(Availability{Mechanism: "sandbox-exec", OK: true}, policy, "curl example.org")
	if err == nil || !strings.Contains(err.Error(), "wrap unsupported: cannot start the proxy for auto mode's host allowlist") ||
		!strings.Contains(err.Error(), "does not run on the open network") {
		t.Fatalf("the wrap must refuse and say why: %v", err)
	}
}

// basicToken is the Proxy-Authorization a client sends for a proxy URL whose
// user is token.
func basicToken(token string) string {
	return "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(token+":")) + "\r\n"
}

// autoExchange puts one request to an auto-mode proxy with nothing
// configured, over a pipe, and hands back its answer and what it dialled.
func autoExchange(t *testing.T, n *Net, request string) (answer string, dialled []string) {
	t.Helper()
	p := newHostProxy(nil)
	p.net = n
	p.resolve = func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP(fixtureAddress)}, nil }
	p.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
		dialled = append(dialled, addr)
		near, far := net.Pipe()
		go func() { _ = far.Close() }()
		return near, nil
	}
	client, server := net.Pipe()
	go p.serveConn(server)
	go func() { _, _ = io.WriteString(client, request) }()
	br := bufio.NewReader(client)
	line, _ := br.ReadString('\n')
	if strings.HasPrefix(line, "HTTP/1.1 200") {
		// A tunnel stays open; its first line is the whole answer.
		_ = client.Close()
		return line, dialled
	}
	rest, _ := io.ReadAll(br)
	return line + string(rest), dialled
}

func TestAutoProxyRefusesNamesAndReadsGrants(t *testing.T) {
	n := NewNet()
	answer, dialled := autoExchange(t, n, "CONNECT registry.npmjs.org:443 HTTP/1.1\r\n"+basicToken("t1")+"\r\n")
	if !strings.HasPrefix(answer, "HTTP/1.1 403") || !strings.Contains(answer, "shhh: registry.npmjs.org is not allowed by auto mode's host allowlist\n") {
		t.Fatalf("a host nobody allowed is refused by name: %q", answer)
	}
	if len(dialled) != 0 {
		t.Fatalf("a refused host was dialled: %v", dialled)
	}
	if got := n.Refused("t1"); !slices.Equal(got, []string{"registry.npmjs.org"}) {
		t.Fatalf("the refusal is filed under the command that asked: %v", got)
	}
	if got := n.Refused("t1"); got != nil {
		t.Fatalf("a refusal is handed back once: %v", got)
	}

	// Another command's token, or none, files nothing under t2.
	_, _ = autoExchange(t, n, "CONNECT a.test:443 HTTP/1.1\r\n\r\n")
	if got := n.Refused("t2"); got != nil {
		t.Fatalf("a request with no token is nobody's: %v", got)
	}

	n.SetGrants([]string{"Registry.NPMjs.org."})
	answer, dialled = autoExchange(t, n, "CONNECT registry.npmjs.org:443 HTTP/1.1\r\n"+basicToken("t3")+"\r\n")
	if !strings.HasPrefix(answer, "HTTP/1.1 200") || len(dialled) != 1 {
		t.Fatalf("a granted host is carried on the next request: %q, dialled %v", answer, dialled)
	}

	// A local address literal is not reached on a grant: the proxy dials an
	// address as written, and a grant must not open the host's own side.
	n.SetGrants([]string{"169.254.169.254", "127.0.0.1"})
	for _, req := range []string{"CONNECT 169.254.169.254:80 HTTP/1.1\r\n\r\n", "CONNECT 127.0.0.1:5432 HTTP/1.1\r\n\r\n"} {
		if answer, dialled = autoExchange(t, n, req); !strings.HasPrefix(answer, "HTTP/1.1 403") || len(dialled) != 0 {
			t.Errorf("%q: a granted local address must still be refused: %q, dialled %v", req, answer, dialled)
		}
	}
}

// A host is drawn in a form the reader can read, and only a host drawn as
// itself is offered.
func TestShownHost(t *testing.T) {
	// A right-to-left override, built from its code point so the source
	// carries no invisible character.
	rlo := "evil" + string(rune(0x202e)) + "com.example"
	for _, tc := range []struct {
		host, shown string
		ok          bool
	}{
		{"Proxy.Golang.org.", "proxy.golang.org", true},
		{"203.0.113.7", "203.0.113.7", true},
		{"[2001:db8::1]", "2001:db8::1", true},
		{"p" + string(rune(0x0430)) + "ypal.com", "xn--pypal-4ve.com", false}, // a Cyrillic a
		{rlo, strconv.QuoteToASCII(rlo), false},
		{"bad\x1bhost", strconv.QuoteToASCII("bad\x1bhost"), false},
	} {
		shown, ok := ShownHost(tc.host)
		if shown != tc.shown || ok != tc.ok {
			t.Errorf("ShownHost(%q) = %q, %v; want %q, %v", tc.host, shown, ok, tc.shown, tc.ok)
		}
	}
}

// The address classes a card never offers, in every spelling.
func TestGrantable(t *testing.T) {
	for _, h := range []string{
		"127.0.0.1", "::1", "[::1]", "::ffff:127.0.0.1", // loopback, v4-mapped
		"10.1.2.3", "172.16.0.1", "192.168.1.20", "::ffff:10.0.0.1", // private
		"169.254.169.254", "fe80::1", // link-local
		"fd00::1",              // unique-local
		"224.0.0.1", "ff02::1", // multicast
		"0.0.0.0", "::", // unspecified
	} {
		if Grantable(h) {
			t.Errorf("%s must never be offered a grant", h)
		}
	}
	for _, h := range []string{"proxy.golang.org", "203.0.113.7", "2001:db8::1"} {
		if !Grantable(h) {
			t.Errorf("%s may be offered a grant", h)
		}
	}
}

// A proxy for sandbox.allow_hosts alone never reads a session's grants.
func TestTheConfiguredListIsNotWidenedByGrants(t *testing.T) {
	answer, _, _ := proxyExchange(t, []string{"a.org"}, "CONNECT b.org:443 HTTP/1.1\r\n\r\n")
	if !strings.Contains(answer, "b.org is not in sandbox.allow_hosts") {
		t.Fatalf("the configured list's refusal is unchanged: %q", answer)
	}
}

func TestProxyToken(t *testing.T) {
	for _, tc := range []struct{ header, want string }{
		{"Basic " + base64.StdEncoding.EncodeToString([]byte("tok:")), "tok"},
		{"basic " + base64.StdEncoding.EncodeToString([]byte("tok:pw")), "tok"},
		{"Bearer tok", ""},
		{"Basic !!!", ""},
		{"", ""},
	} {
		req, _ := http.NewRequest(http.MethodConnect, "http://x", nil)
		req.Header.Set("Proxy-Authorization", tc.header)
		if got := proxyToken(req); got != tc.want {
			t.Errorf("proxyToken(%q) = %q, want %q", tc.header, got, tc.want)
		}
	}
}

func TestRefusalRecordsAreBounded(t *testing.T) {
	n := NewNet()
	for i := range maxRefusalRecords + 10 {
		n.note(strings.Repeat("x", i+1), "a.test")
	}
	if len(n.refused) != maxRefusalRecords || len(n.order) != maxRefusalRecords {
		t.Fatalf("records grew past the bound: %d, %d", len(n.refused), len(n.order))
	}
}

func TestRefusalSentence(t *testing.T) {
	if RefusalSentence(nil, true) != "" {
		t.Fatal("no refusal, no sentence")
	}
	got := RefusalSentence([]string{"proxy.golang.org"}, true)
	for _, want := range []string{"refused proxy.golang.org", "Run the same command once more", "grant it for this session", "do not try to reach it another way"} {
		if !strings.Contains(got, want) {
			t.Errorf("the sentence lacks %q: %s", want, got)
		}
	}
	got = RefusalSentence([]string{"169.254.169.254"}, true)
	if !strings.Contains(got, "cannot be granted from the card") || strings.Contains(got, "Run the same command") {
		t.Errorf("a local address is not promised a grant: %s", got)
	}
	got = RefusalSentence([]string{"proxy.golang.org"}, false)
	if !strings.Contains(got, "nobody here can grant another") || strings.Contains(got, "Run the same command") {
		t.Errorf("unattended, nobody can grant: %s", got)
	}
}

func TestAutoNetworkWords(t *testing.T) {
	contained := Availability{Mechanism: "bwrap", OK: true}
	n := NewNet()
	p := Policy{Profile: ProfileWorkspace, Net: n}
	if got := AutoNetworkWords(contained, p); got != "host allowlist — no hosts yet; a refused host is named and can be granted for the session" {
		t.Errorf("empty: %q", got)
	}
	p.AllowHosts = []string{"a.org"}
	n.SetGrants([]string{"b.org", "a.org"})
	if got := AutoNetworkWords(contained, p); got != "host allowlist — 2 hosts — a.org, b.org" {
		t.Errorf("listed: %q", got)
	}
	for _, tc := range []struct {
		avail Availability
		p     Policy
	}{
		{contained, Policy{Profile: ProfileWorkspace}},
		{contained, Policy{Profile: ProfileWorkspaceNetless, Net: n}},
		{Availability{Detail: "none"}, Policy{Profile: ProfileWorkspace, Net: n}},
		{Availability{Mechanism: "container sandbox", OK: true}, Policy{Profile: ProfileWorkspace, Net: n}},
	} {
		if got, want := AutoNetworkWords(tc.avail, tc.p), NetworkWords(tc.avail, tc.p); got != want {
			t.Errorf("where the default cannot hold, auto is every mode's answer: %q, want %q", got, want)
		}
	}
}

// One unattended run ending leaves another's hold in force: a served
// process carries several, and none of them gets the open network because a
// neighbour finished.
func TestAHoldOutlivesItsNeighbour(t *testing.T) {
	n := NewNet()
	releaseA, releaseB := n.Hold(), n.Hold()
	releaseA()
	releaseA()
	if !n.Auto() {
		t.Fatal("B's hold must stand after A's ends, however often A releases")
	}
	releaseB()
	if n.Auto() {
		t.Fatal("with every hold released and auto unset, the default is off")
	}
}

// Where nothing can hold the list the report claims no difference by mode.
func TestReportSaysNothingPerModeWhereNothingHoldsTheList(t *testing.T) {
	testHome(t)
	policy, _ := workspacePolicy(t)
	policy.Net = NewNet()
	if r := Report(Availability{Detail: "no bwrap"}, policy, 0); strings.Contains(r, "auto mode:") {
		t.Fatalf("an uncontained host has one network in every mode:\n%s", r)
	}
}

func TestReportNamesTheNetworkPerMode(t *testing.T) {
	testHome(t)
	policy, _ := workspacePolicy(t)
	policy.Net = NewNet()
	r := Report(Availability{Mechanism: "bwrap", OK: true}, policy, 0)
	for _, want := range []string{
		"profile:   workspace (network preserved in every mode but auto)",
		"auto mode: host allowlist — no hosts yet",
	} {
		if !strings.Contains(r, want) {
			t.Errorf("the report lacks %q:\n%s", want, r)
		}
	}
}
