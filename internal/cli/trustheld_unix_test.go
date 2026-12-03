//go:build !windows

package cli

import (
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/runner"
	"github.com/spf13/cobra"
)

// A background process the session starts carries the marker too, so a
// `shhh trust` run through the process tool is a session's command like any
// other; and the marker counts set at all, so emptying it does not clear it.
func TestABackgroundProcessCarriesTheSessionMarker(t *testing.T) {
	sup, err := process.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sup.Close)
	t.Cleanup(func() { runner.SetSessionEnv(nil); runner.SetEnvMask(nil) })
	cmd := &cobra.Command{}
	cmd.SetErr(io.Discard)
	cmd.SetContext(withConfig(context.Background(), config.Config{}))
	if err := (&chatSession{}).openSecrets(cmd, nil, sup, true); err != nil {
		t.Fatal(err)
	}
	if _, err := sup.Execute(json.RawMessage(`{"action":"start","name":"m","command":"echo marker=${` + sessionCommandEnv + `-unset}"}`)); err != nil {
		t.Fatalf("start: %v", err)
	}
	untilProcess(t, sup, `{"action":"read","name":"m"}`, "marker=1")

	t.Setenv(sessionCommandEnv, "")
	if !fromSession() {
		t.Error("an emptied marker read as no session")
	}
}
