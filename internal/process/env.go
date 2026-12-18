package process

import (
	"fmt"
	"sort"
	"strings"
)

// The variables a start may not set. One rule chose them: a variable whose
// value names code the program loads, or a program it runs, before or whatever
// its own command line says. The environment is shown on the card, but a card
// that read "LD_PRELOAD=/tmp/x.so" would ask the person to judge a library, and
// nothing else on the card says what it does; so these are refused, by name,
// and the tool tells the model which. Each group carries the clause its
// refusal states. A variable that does not load code on its own (PORT,
// NODE_ENV, TZ, GOROOT, CDPATH) is not here: the list has to be explainable
// in a sentence.
//
// Names are compared in upper case. A platform that reads a name by its
// letters alone would read a lower-case spelling as the loader's, and one that
// does not loses a variable that did nothing.
// See docs/capabilities/approvals-and-safety.md#a-starts-environment-is-part-of-what-is-approved.
const (
	clauseLoader      = "tells the dynamic loader what to load"
	clauseInterpreter = "names code the interpreter runs before the command"
	clauseShell       = "names a file the shell runs before the command"
	clauseGit         = "names a program git runs or a configuration it reads"
	clauseSSH         = "names a program ssh runs, or the agent the sandbox hides"
	clauseConfig      = "names a directory a tool reads its configuration from, and that configuration can name a program to run"
	clauseOpener      = "names a program a tool runs when it opens an editor or a pager"
)

// refusedEnvPrefixes are the families refused whole.
var refusedEnvPrefixes = []struct{ prefix, clause string }{
	{"LD_", clauseLoader},
	{"DYLD_", clauseLoader},
	{"GIT_CONFIG_", clauseGit},
}

// refusedEnvNames is every other refused name and its clause.
var refusedEnvNames = map[string]string{
	"NODE_OPTIONS": clauseInterpreter, "NODE_PATH": clauseInterpreter,
	"PYTHONSTARTUP": clauseInterpreter, "PYTHONPATH": clauseInterpreter,
	"PYTHONHOME": clauseInterpreter, "PYTHONUSERBASE": clauseInterpreter,
	"PERL5OPT": clauseInterpreter, "PERL5LIB": clauseInterpreter, "PERLLIB": clauseInterpreter,
	"RUBYOPT": clauseInterpreter, "RUBYLIB": clauseInterpreter,
	"JAVA_TOOL_OPTIONS": clauseInterpreter, "_JAVA_OPTIONS": clauseInterpreter,
	"JDK_JAVA_OPTIONS": clauseInterpreter, "GOFLAGS": clauseInterpreter,
	"RUSTC_WRAPPER": clauseInterpreter, "RUSTC": clauseInterpreter,
	"RUSTC_WORKSPACE_WRAPPER": clauseInterpreter, "CARGO_BUILD_RUSTC_WRAPPER": clauseInterpreter,
	"CARGO_BUILD_RUSTC_WORKSPACE_WRAPPER": clauseInterpreter, "GOENV": clauseInterpreter,

	"GCONV_PATH": clauseLoader,

	"XDG_CONFIG_HOME": clauseConfig, "CARGO_HOME": clauseConfig,

	// Git's own spellings of these are refused below; the general ones are
	// what git, and every other tool, falls back to.
	"EDITOR": clauseOpener, "VISUAL": clauseOpener, "PAGER": clauseOpener, "LESSOPEN": clauseOpener,

	"BASH_ENV": clauseShell, "ENV": clauseShell, "ZDOTDIR": clauseShell,
	"PROMPT_COMMAND": clauseShell, "SHELLOPTS": clauseShell, "BASHOPTS": clauseShell,

	"GIT_SSH": clauseGit, "GIT_SSH_COMMAND": clauseGit, "GIT_EXEC_PATH": clauseGit,
	"GIT_EXTERNAL_DIFF": clauseGit, "GIT_ASKPASS": clauseGit, "GIT_EDITOR": clauseGit,
	"GIT_SEQUENCE_EDITOR": clauseGit, "GIT_PAGER": clauseGit, "GIT_PROXY_COMMAND": clauseGit,
	"GIT_TEMPLATE_DIR": clauseGit, "GIT_DIR": clauseGit, "GIT_COMMON_DIR": clauseGit,

	"SSH_ASKPASS": clauseSSH, "SSH_AUTH_SOCK": clauseSSH,
}

// refusedEnv is why a start may not set name, and false where it may. PATH and
// HOME are the session's own and are refused apart (extraPairs).
func refusedEnv(name string) (clause string, ok bool) {
	upper := strings.ToUpper(name)
	if clause, ok := refusedEnvNames[upper]; ok {
		return clause, true
	}
	for _, p := range refusedEnvPrefixes {
		if strings.HasPrefix(upper, p.prefix) {
			return p.clause, true
		}
	}
	return "", false
}

// RefusedEnvNames is every name a start may not set, sorted, with each family
// spelled by its prefix and a star (LD_*). It is what the tool's description
// tells the model.
func RefusedEnvNames() []string {
	names := make([]string, 0, len(refusedEnvNames)+len(refusedEnvPrefixes))
	for name := range refusedEnvNames {
		names = append(names, name)
	}
	for _, p := range refusedEnvPrefixes {
		names = append(names, p.prefix+"*")
	}
	sort.Strings(names)
	return names
}

// refuseEnvName is the error a start naming a refused variable is given, and
// nil for a name it may set.
func refuseEnvName(name string) error {
	upper := strings.ToUpper(name)
	if upper == "PATH" || upper == "HOME" {
		return fmt.Errorf("environment variable %s cannot be overridden", name)
	}
	if clause, ok := refusedEnv(name); ok {
		return fmt.Errorf("environment variable %s cannot be set on a start: it %s", name, clause)
	}
	return nil
}
