package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/spf13/cobra"
)

// The notice is said once to a person at a terminal, and never to a headless
// run, a pipe or the doctor, which lists the keys on its own row.
func TestSayRespelled_OncePerStartAndNeverToAScript(t *testing.T) {
	path := pointConfigAt(t, "")
	must(t, os.WriteFile(path, []byte("[agents]\nwriter_model = \"tiny\"\n"), 0o600))
	if _, err := config.LoadFrom(path); err != nil {
		t.Fatal(err)
	}
	respelledTold.told = nil

	chat := &cobra.Command{Use: "chat"}
	chat.Flags().BoolP("print", "p", false, "")
	var quiet bytes.Buffer
	sayRespelled(chat, &quiet, false)
	if quiet.Len() != 0 {
		t.Errorf("a pipe was told: %q", quiet.String())
	}
	must(t, chat.Flags().Set("print", "true"))
	sayRespelled(chat, &quiet, true)
	if quiet.Len() != 0 {
		t.Errorf("a headless run was told: %q", quiet.String())
	}
	serve := &cobra.Command{Use: "serve"}
	sayRespelled(serve, &quiet, true)
	if quiet.Len() != 0 {
		t.Errorf("the protocol server was told: %q", quiet.String())
	}

	var out bytes.Buffer
	shown := &cobra.Command{Use: "cmd"}
	sayRespelled(shown, &out, true)
	sayRespelled(shown, &out, true)
	got := out.String()
	if strings.Count(got, path) != 1 {
		t.Fatalf("want the notice once:\n%s", got)
	}
	for _, want := range []string{"agents.writer_model", "agents.profiles.writer.model", config.UpdateUser} {
		if !strings.Contains(got, want) {
			t.Errorf("the notice does not say %q:\n%s", want, got)
		}
	}
}
