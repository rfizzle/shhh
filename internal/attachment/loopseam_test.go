package attachment_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/agentcore/repeat"
	"github.com/rfizzle/llm"
	llmattachment "github.com/rfizzle/llm/attachment"
	"github.com/rfizzle/shhh/internal/attachment"
)

// TestTakeResult_KeepsTheImageThroughTheRepeatNotice runs the real seam: the
// loop's ExecuteCalls collects parts through SetResultParts(TakeResult), and
// the executor it calls is wrapped by the repeat detector, which puts its
// notice above a call the session has already made. The second read of one
// picture is the one a person asks for when they did not believe the first.
func TestTakeResult_KeepsTheImageThroughTheRepeatNotice(t *testing.T) {
	const text = "logo.png is an image"
	img := llmattachment.Attachment{Kind: llmattachment.Image, Name: "logo.png", MediaType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}}

	a := agent.New(nil, nil)
	a.SetResultParts(attachment.TakeResult)
	a.SetExecutor(repeat.NewRepeatDetector(repeat.Shapes{}).WrapExecutor(
		func(_ context.Context, _ string, _ json.RawMessage) (string, error) {
			attachment.NoteResult(text, img)
			return text, nil
		}))

	call := llm.ToolCall{ID: "c1", Name: "read_file", Arguments: `{"path":"logo.png"}`}
	var annotated bool
	// The notice comes at the second identical call; a third proves it is
	// not a one-off.
	for round := 1; round <= 3; round++ {
		res := a.ExecuteCalls(context.Background(), []llm.ToolCall{call})
		if len(res) != 1 {
			t.Fatalf("round %d: got %d results", round, len(res))
		}
		if repeat.IsRepeatNotice(res[0].Result) {
			annotated = true
			if !strings.Contains(res[0].Result, text) {
				t.Fatalf("round %d: the notice dropped the tool's own text: %q", round, res[0].Result)
			}
		}
		if len(res[0].Attachments) != 1 || res[0].Attachments[0].Name != "logo.png" {
			t.Fatalf("round %d: the image did not survive (result %q): %+v", round, res[0].Result, res[0].Attachments)
		}
	}
	if !annotated {
		t.Fatal("the detector never annotated a repeated call, so the test proved nothing")
	}
}
