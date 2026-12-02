package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rfizzle/shhh/internal/prompt"
	"github.com/rfizzle/shhh/internal/resolve"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/spf13/cobra"
)

// newChatCmd is `shhh chat`: a conversation. It shares the session runner
// (session.go) and the TUI with `shhh code`, and differs in what it
// registers — every read the session has and nothing that acts — and in
// what the TUI is told not to draw. See docs/capabilities/chat.md.
//
// It shares the unattended runner too (print.go). A conversation behind
// --print is this session with the screen taken away, which is what lets
// work that only reads be spent in one rather than in a coding agent whose
// containment, changeset and command runner it would never use.
// See docs/capabilities/chat.md#a-conversation-runs-without-a-screen.
func newChatCmd() *cobra.Command {
	var flags resolve.Opts
	var continueLast bool
	var resumeChat string
	var printMode bool
	var popts printOpts
	var schemaPath string
	var addDirs []string
	var secretFlags []string
	var mode string
	var sandboxFlag bool

	cmd := &cobra.Command{
		Use:   "chat [prompt]",
		Short: "Start a conversation",
		Long:  "Open a multi-turn conversation that answers questions, reads files and the web, and can delegate to read-only sub-agents. It changes nothing on the machine; use `shhh code` to edit and run.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// A conversation has one mode, so a mode asked for is refused
			// rather than taken and ignored: a person who typed one expected
			// it to change something.
			// See docs/capabilities/chat.md#a-conversation-has-one-mode.
			if cmd.Flags().Changed("mode") {
				return errConversationMode
			}
			// A sandbox contains a session's commands, and a conversation runs
			// none, so a container asked for here would contain nothing.
			// See docs/capabilities/containment.md#a-session-can-run-in-the-sandbox.
			if cmd.Flags().Changed("sandbox") {
				return errConversationSandbox
			}
			// What the run will write, from the two spellings that say it.
			// It is settled before a provider is resolved for the reason the
			// coding agent settles it there: a shape nothing can honour is a
			// usage error, not a run that gets half way.
			output, err := resolveOutput(popts.output, popts.json)
			if err != nil {
				return err
			}
			popts.output = output
			// The schema is read here for the same reason: one the answer
			// could never be held to is refused before a provider is asked
			// anything.
			if popts.schema, err = outputSchema(schemaPath); err != nil {
				return err
			}
			// An empty name is a request to resume that names nothing, and
			// starting a new conversation for it would answer a question
			// nobody asked.
			if cmd.Flags().Changed("resume") && strings.TrimSpace(resumeChat) == "" {
				return fmt.Errorf("--resume needs a chat to open: pass --resume=<name>, or --resume on its own to pick one")
			}
			session := conversationSession(cmd, &flags, continueLast, resumeChat == resumeFromPicker, addDirs, secretFlags)
			session.resumeName = resumeNamed(resumeChat)
			if printMode || popts.json || cmd.Flags().Changed("output") || cmd.Flags().Changed("output-schema") {
				// The session says what it is rather than leaving the two
				// fields describing the screen it does not have. A memory is
				// a proposal the person confirms, and there is nobody here to
				// confirm one.
				//
				// A delegate is a spawn, which is a gated call a scripted
				// coding run does answer with --yes (code.go). A
				// conversation's are still left out, because the roles it may
				// spawn are the ones that only read, and a persona is worth
				// having for the exchange with the person rather than for the
				// paragraph it hands back — which is precisely what a run
				// with nobody reading it does not have.
				// See docs/capabilities/chat.md#colleagues-not-workers.
				session.agents, session.memory = false, false
				return runPrintSession(cmd, args, session, popts)
			}
			return runChatPasses(cmd, args, session, func() chatSession {
				return conversationSession(cmd, &flags, continueLast, resumeChat == resumeFromPicker, addDirs, secretFlags)
			})
		},
	}

	cmd.Flags().BoolVarP(&continueLast, "continue", "c", false, "resume the most recent chat session")
	cmd.Flags().StringVarP(&resumeChat, "resume", "r", "", "resume a saved chat: on its own it opens the picker, --resume=<name> opens the one it names")
	// The value is optional, and pflag needs a stand-in for "given, unvalued"
	// to say so — the same lone dash the coding agent uses, and for the same
	// reason: a run behind --print can draw no picker, and the refusal it
	// answers with offers a spelling this command has to have.
	cmd.Flags().Lookup("resume").NoOptDefVal = resumeFromPicker
	addModelFlags(cmd, &flags)
	cmd.Flags().BoolVarP(&printMode, "print", "p", false, "run headless: stream the answer to stdout and exit (no TUI)")
	cmd.Flags().BoolVar(&popts.json, "json", false, "with --print, emit a structured JSON transcript instead of streaming text (implies --print; the same as --output json)")
	cmd.Flags().StringVar(&popts.output, "output", "", "with --print, what the run writes: text (the answer as it is written), json (the transcript at the end) or jsonl (one event per line while it runs) (implies --print)")
	addOutputSchemaFlag(cmd, &schemaPath)
	// Accepted and never needed. Nothing here edits a file or runs a
	// command, and a fetch is a read the conversation answers without asking
	// — the host deny list, then yes — so there is no decision left for this
	// to give in advance. It stays so a script that passes it keeps running.
	// See docs/capabilities/headless.md#everything-the-session-has-unless-somebody-has-to-answer.
	cmd.Flags().BoolVar(&popts.yes, "yes", false, "with --print, not needed: a conversation's reads run unasked (a fetch unless its host is on web.deny_hosts); accepted so scripts that pass it still run")
	addDirFlag(cmd, &addDirs)
	addConversationSecretFlag(cmd, &secretFlags)
	// Registered only to be refused in a sentence, and hidden so the help
	// does not offer what the command will not take.
	cmd.Flags().StringVar(&mode, "mode", "", "refused: a conversation has one mode")
	_ = cmd.Flags().MarkHidden("mode")
	cmd.Flags().BoolVar(&sandboxFlag, "sandbox", false, "refused: a conversation runs no command")
	_ = cmd.Flags().MarkHidden("sandbox")

	return cmd
}

// errConversationMode is the refusal --mode on `shhh chat` answers with.
var errConversationMode = errors.New("shhh chat has one mode, read-only: a conversation changes nothing in the tree or on the machine, " +
	"so there is no permission to choose. Drop --mode, or use shhh code --mode for a session that acts")

// errConversationSandbox is the refusal --sandbox on `shhh chat` answers
// with.
var errConversationSandbox = errors.New("shhh chat runs no command, so there is nothing for a sandbox to contain. " +
	"Drop --sandbox, or use shhh code --sandbox for a session whose commands run in a container")

// conversationSession is `shhh chat`'s session, shared with `shhh chats`,
// which is the same conversation opened on a saved one. The toolset is every
// read the session has: the filesystem tools, the web, and nothing that
// acts. execute_command is not registered, so no mode can reach it.
func conversationSession(cmd *cobra.Command, flags *resolve.Opts, continueLast, resumePick bool, addDirs, secretFlags []string) chatSession {
	return chatSession{
		title:        "shhh chat",
		kind:         "chat",
		buildPrompt:  prompt.BuildConversation,
		toolDefs:     tools.Definitions(),
		flags:        flags,
		continueLast: continueLast,
		resumePick:   resumePick,
		addDirs:      addDirs,
		skills:       loadSkills(),
		secretFlags:  secretFlags,
		web:          openWebTools(ConfigFrom(cmd.Context())),
		agents:       true,
		memory:       true,
		conversation: true,
		mcp:          true,
	}
}

// addSecretFlag registers --secret: a value commands may use and the
// model never sees, named from the environment or given as NAME=value.
func addSecretFlag(cmd *cobra.Command, specs *[]string) {
	cmd.Flags().StringArrayVar(specs, "secret", nil,
		"declare a secret for commands to use as $NAME and the model never to see: NAME reads it from the environment, NAME=value gives it (repeatable; extends secrets.env)")
}

// addConversationSecretFlag is --secret on a surface that runs no command: a
// conversation is read-only, so there is no $NAME to hand a command and the
// declaration does only its other half, keeping the value out of what the
// model reads and out of the copies the session saves.
func addConversationSecretFlag(cmd *cobra.Command, specs *[]string) {
	addSecretFlag(cmd, specs)
	cmd.Flags().Lookup("secret").Usage = "declare a secret to keep out of what the model reads and what is saved; no command runs in a conversation, so none can use it as $NAME (NAME reads it from the environment, NAME=value gives it; repeatable; extends secrets.env)"
}
