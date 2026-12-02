package hostnet

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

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
	n := New()
	n.SetGrants([]string{"169.254.169.254", "proxy.golang.org"})
	if n.Granted("169.254.169.254") || !n.Granted("Proxy.Golang.org.") {
		t.Fatal("a granted local address is never granted; a granted name is")
	}
}

func TestToken(t *testing.T) {
	for _, tc := range []struct{ header, want string }{
		{"Basic " + base64.StdEncoding.EncodeToString([]byte("tok:")), "tok"},
		{"basic " + base64.StdEncoding.EncodeToString([]byte("tok:pw")), "tok"},
		{"Bearer tok", ""},
		{"Basic !!!", ""},
		{"", ""},
	} {
		req, _ := http.NewRequest(http.MethodConnect, "http://x", nil)
		req.Header.Set("Proxy-Authorization", tc.header)
		if got := Token(req); got != tc.want {
			t.Errorf("Token(%q) = %q, want %q", tc.header, got, tc.want)
		}
	}
}

func TestTokenOf(t *testing.T) {
	for _, tc := range []struct {
		argv []string
		want string
	}{
		{[]string{"bwrap", "--setenv", "HTTPS_PROXY", "http://tok@127.0.0.1:3128", "--", "go"}, "tok"},
		{[]string{"env", "HTTPS_PROXY=http://tok@127.0.0.1:45678", "go"}, "tok"},
		{[]string{"env", "HTTPS_PROXY=http://127.0.0.1:45678", "go"}, ""},
		{[]string{"go", "test"}, ""},
	} {
		if got := TokenOf(tc.argv); got != tc.want {
			t.Errorf("TokenOf(%v) = %q, want %q", tc.argv, got, tc.want)
		}
	}
}

func TestRefusalRecordsAreBounded(t *testing.T) {
	n := New()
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

// One unattended run ending leaves another's hold in force: a served
// process carries several, and none of them gets the open network because a
// neighbour finished.
func TestAHoldOutlivesItsNeighbour(t *testing.T) {
	n := New()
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
