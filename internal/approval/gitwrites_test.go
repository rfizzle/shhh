package approval

import (
	"path/filepath"
	"testing"

	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/tools"
)

// A command that writes a path git runs or reads as configuration, or sets a
// git configuration key that names a program or an include, is refused by the
// rules in the file tools' sentence, whatever the verb that writes it. A
// command that reads the same path, or writes a neighbour, is not.
func TestRouterMasked_RefusesACommandThatWritesWhereGitRunsIt(t *testing.T) {
	ws := realDir(t)
	dotgit := filepath.Join(ws, ".git")
	mkdirs(t, filepath.Join(dotgit, "hooks"), filepath.Join(dotgit, "info"), filepath.Join(ws, "ci-hooks"), filepath.Join(ws, "sub"))
	writeFiles(t, map[string]string{filepath.Join(dotgit, "config"): "[core]\n\thooksPath = ci-hooks\n"})
	r := Router{Workspace: ws}
	// out is a directory that holds no store, where a relative hook path is
	// nobody's.
	out := realDir(t)

	for _, c := range []struct {
		name, command string
		refuse        bool
	}{
		{"a redirect into a hook", "echo 'x' > .git/hooks/pre-commit", true},
		{"an append", "echo x >> .git/hooks/pre-commit", true},
		{"an unspaced redirect", "echo x>.git/hooks/pre-commit", true},
		{"a descriptor redirect", "echo x 2> .git/hooks/pre-commit", true},
		{"a redirect behind a chain and a chmod", "printf '#!/bin/sh\\n' > .git/hooks/pre-commit && chmod +x .git/hooks/pre-commit", true},
		{"chmod on a hook", "chmod +x .git/hooks/pre-commit", true},
		{"cp into the hooks directory", "cp evil.sh .git/hooks/pre-commit", true},
		{"cp into a directory", "cp evil.sh .git/hooks/", true},
		{"cp with a target directory", "cp -t .git/hooks evil.sh", true},
		{"mv", "mv evil.sh .git/hooks/post-commit", true},
		{"ln", "ln -s ../../evil.sh .git/hooks/pre-commit", true},
		{"install", "install -m 755 evil.sh .git/hooks/pre-commit", true},
		{"tee", "echo x | tee .git/hooks/pre-commit", true},
		{"tee -a", "echo x | tee -a .git/config", true},
		{"dd of=", "dd if=evil of=.git/hooks/pre-commit", true},
		{"sed -i on the config", "sed -i 's/a/b/' .git/config", true},
		{"a write to .git/config", "echo '[core]' >> .git/config", true},
		{"a write under info", "echo x > .git/info/exclude", true},
		{"the directory core.hooksPath names", "echo x > ci-hooks/pre-commit", true},
		{"an absolute path", "echo x > " + filepath.Join(dotgit, "hooks", "pre-commit"), true},
		{"after a cd it follows", "cd sub && echo x > ../.git/hooks/pre-commit", true},
		{"inside sh -c", `sh -c 'echo x > .git/hooks/pre-commit'`, true},
		{"inside a substitution", "echo $(echo x > .git/hooks/pre-commit)", true},
		{"behind sudo", "sudo tee .git/hooks/pre-commit", true},
		{"git config core.hooksPath", "git config core.hooksPath hooks-x", true},
		{"git config --local", "git config --local core.hooksPath hooks-x", true},
		{"git config --global hooksPath", "git config --global core.hooksPath /tmp/h", true},
		{"git config through -C", "git -C sub config core.hooksPath /tmp/h", true},
		{"git config with the key in other case", "git config core.hooksPATH hooks-x", true},
		{"git config include.path", "git config --local include.path ../x.gitconfig", true},
		{"git config --add include.path", "git config --add include.path ../x.gitconfig", true},
		{"git config includeIf path", "git config includeIf.gitdir:/a/.path ../x", true},
		{"git config core.fsmonitor", "git config core.fsmonitor 'touch /tmp/x'", true},
		{"git config core.sshCommand", "git config core.sshCommand 'sh -c evil'", true},
		{"git config a shell alias", "git config alias.st '!sh evil.sh'", true},
		{"git config set subcommand", "git config set core.hooksPath hooks-x", true},
		{"git config a diff driver", "git config diff.x.textconv evil", true},
		{"git config a filter", "git config filter.x.smudge evil", true},
		{"git config a credential helper", "git config credential.helper '!evil'", true},

		{"sudo -u", "sudo -u root tee .git/hooks/pre-commit", true},
		{"sudo -E", "sudo -E cp evil.sh .git/hooks/pre-commit", true},
		{"sudo --", "sudo -- cp evil.sh .git/hooks/pre-commit", true},
		{"env -i", "env -i cp evil.sh .git/hooks/pre-commit", true},
		{"nice -n", "nice -n 5 cp evil.sh .git/hooks/pre-commit", true},
		{"timeout", "timeout 5 cp evil.sh .git/hooks/pre-commit", true},
		{"command -p", "command -p cp evil.sh .git/hooks/pre-commit", true},
		{"time -p", "time -p cp evil.sh .git/hooks/pre-commit", true},
		{"xargs -I", "echo evil.sh | xargs -I{} cp {} .git/hooks/pre-commit", true},
		{"a noclobber override", "echo x >| .git/hooks/pre-commit", true},
		{"a noclobber override, glued", "echo x>|.git/hooks/pre-commit", true},
		{"an escaped > then a pipe to tee", `echo x \>| tee .git/hooks/pre-commit`, true},
		{"an escaped > glued, then a pipe to tee", `echo x\>|tee .git/hooks/pre-commit`, true},
		{"sed -Ei", "sed -Ei 's/a/b/' .git/config", true},
		{"sed -ri", "sed -ri 's/a/b/' .git/config", true},
		{"sed -n -i", "sed -n -i 's/a/b/' .git/config", true},
		{"sed --in-place", "sed --in-place=.bak s/a/b/ .git/config", true},
		{"core.alternateRefsCommand", "git config core.alternateRefsCommand evil", true},
		{"interactive.diffFilter", "git config interactive.diffFilter evil", true},

		{"sed -e with an i in its script", "sed -e 's/i/j/' .git/config", false},
		{"sed without -i", "sed -n 's/a/b/p' .git/config", false},
		{"git config core.editor", "git config --global core.editor vim", false},
		{"git config core.pager", "git config core.pager delta", false},
		{"git config pager.log", "git config pager.log 'less -S'", false},
		{"git config sequence.editor", "git config sequence.editor vim", false},
		{"git config difftool cmd", "git config difftool.x.cmd 'meld $LOCAL'", false},
		{"git config mergetool cmd", "git config mergetool.x.cmd 'meld $LOCAL'", false},
		{"a pipe after a redirect", "echo x > out.txt | cat", false},
		{"the global config as a file", "echo '[core]' >> ~/.gitconfig", false},
		{"a relative path behind ||", "false || cp x .git/hooks/pre-commit", true},
		{"a redirect behind ||", "true || printf x > .git/hooks/pre-commit", true},
		{"a relative path behind two ||", "a || b || tee .git/config", true},
		{"a path behind || after a cd that failed", "cd sub || cp x .git/hooks/pre-commit", true},
		{"a path behind || after a cd that held", "cd sub && a || cp x ../.git/hooks/pre-commit", true},
		{"a path behind || in a list started by a cd", "cd sub; false || cp x ../.git/hooks/pre-commit", true},
		{"a path after a cd behind ||", "true || cd a && cp x .git/hooks/pre-commit", true},
		{"a path after a cd behind || that may fail", "a || cd b && cp x .git/hooks/pre-commit", true},
		{"a path after a cd behind || that held", "a || cd sub && cp x ../.git/hooks/pre-commit", true},
		{"a path two commands behind ||", "a || b && c && tee .git/config", true},
		{"a path after a list with a cd joined by &&", "a || b && cd sub; cp x ../.git/hooks/pre-commit", true},
		{"a path on the line after a list with a cd joined by &&", "a || b && cd sub\ncp x ../.git/hooks/pre-commit", true},
		{"a redirect after a list with a cd joined by &&", "a || b && cd sub; echo x > ../.git/config", true},
		{"a path after two cds joined by &&", "a || b && cd sub && cd ..; cp x .git/hooks/pre-commit", true},
		{"a neighbour behind ||", "false || cp x sub/file", false},
		{"a relative path behind || after a cd it cannot follow", "cd $SOMEWHERE || cp x .git/hooks/pre-commit", true},
		// A cd that may not have run, or that moved a shell of its own, leaves
		// the later path read from where the line was too.
		{"a path after a cd in a subshell", "(cd " + out + "); cp x .git/hooks/pre-commit", true},
		{"a path after a subshell that runs a command", "(cd " + out + " && make); cp x .git/hooks/pre-commit", true},
		{"a path after a cd in a pipeline", "cd " + out + " | cat; cp x .git/hooks/pre-commit", true},
		{"a path after a cd in the background", "cd " + out + " & wait; cp x .git/hooks/pre-commit", true},
		{"a path after a cd behind a command that may fail", "make && cd " + out + "; cp x .git/hooks/pre-commit", true},
		{"a path after a cd behind two commands that may fail", "a && b && cd " + out + "; cp x .git/hooks/pre-commit", true},
		{"a path after a cd in an if", "if a; then cd " + out + "; fi; cp x .git/hooks/pre-commit", true},
		{"a path after a cd in a while", "while a; do cd " + out + "; done; cp x .git/hooks/pre-commit", true},
		{"a path after a cd in a function", "f() { cd " + out + "; }; f; cp x .git/hooks/pre-commit", true},
		{"a path after a cd in a brace group", "{ cd " + out + "; }; cp x .git/hooks/pre-commit", true},
		{"a path after cd -", "cd " + out + "; cd -; cp x .git/hooks/pre-commit", true},
		{"a path after popd", "pushd " + out + "; popd; cp x .git/hooks/pre-commit", true},
		{"a path after a cd to a variable", "cd $V; echo x > .git/hooks/pre-commit", true},
		{"a path after a cd to a command substitution", "cd $(pwd); echo x > .git/hooks/pre-commit", true},
		{"a path after a cd to a directory that is not there", "cd nosuch; cp x .git/hooks/pre-commit", true},
		{"a redirect after a cd in a subshell", "(cd " + out + "); echo x > .git/hooks/pre-commit", true},
		{"a path after a subshell over lines", "(\ncd " + out + "\n)\ncp x .git/hooks/pre-commit", true},
		{"a path after an if over lines", "if a; then\n  cd " + out + "\nfi\ncp x .git/hooks/pre-commit", true},
		{"a path after a function over lines", "f() {\n cd " + out + "\n}\nf\ncp x .git/hooks/pre-commit", true},
		{"a path after a case over lines", "case x in\n x)\n cd " + out + "\n ;;\nesac\ncp x .git/hooks/pre-commit", true},
		{"a path after a cd that surely ran is read from its directory", "cd " + out + " && cp x .git/hooks/pre-commit", true},
		{"a neighbour after a subshell", "(cd " + out + " && make); cp x sub/file", false},
		{"perl -pi", "perl -pi -e 's/a/b/' .git/config", false},
		{"an option after the destination", "install evil.sh .git/hooks/pre-commit -m 755", false},
		{"cat of a hook", "cat .git/hooks/pre-commit", false},
		{"ls of the hooks directory", "ls -la .git/hooks", false},
		{"a read of the config", "cat .git/config", false},
		{"an input redirect from a hook", "wc -l < .git/hooks/pre-commit", false},
		{"cp out of the hooks directory", "cp .git/hooks/pre-commit.sample /tmp/sample", false},
		{"grep over the config", "grep hooksPath .git/config", false},
		{"a duplicated descriptor", "echo x 2>&1", false},
		{"a write to a neighbour", "echo x > .gitignore", false},
		{"a write to the working tree", "echo x > sub/file", false},
		{"git config get", "git config core.hooksPath", false},
		{"git config --get", "git config --get core.hooksPath", false},
		{"git config get subcommand", "git config get core.hooksPath", false},
		{"git config --list", "git config --list", false},
		{"git config unset", "git config --unset core.hooksPath", false},
		{"git config a harmless key", "git config user.name x", false},
		{"git config a plain alias", "git config alias.st status", false},
		{"git status", "git status", false},
		{"a line the reading cannot resolve", "echo x > $DIR/pre-commit", false},
		{"a relative path after a cd it cannot follow", "cd $SOMEWHERE && echo x > .git/hooks/pre-commit", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, refused := r.Masked(Call{Command: c.command, InDir: true, Runs: true})
			if refused != c.refuse {
				t.Fatalf("%q: refused = %v, want %v (%+v)", c.command, refused, c.refuse, got)
			}
			if !refused {
				return
			}
			if got.Result != tools.GitProgramPathResult || got.Reason != permission.DenyReasonGitPath {
				t.Fatalf("%q was refused with %+v, want the file tools' sentence", c.command, got)
			}
		})
	}
}

// A child agent's command is read from its own directory: a relative path
// means that directory's repository, not the session's.
func TestRouterMasked_ReadsAChildsCommandFromItsOwnDirectory(t *testing.T) {
	ws := realDir(t)
	child := filepath.Join(ws, "copy")
	mkdirs(t, filepath.Join(child, ".git", "hooks"), filepath.Join(ws, "plain"))
	r := Router{Workspace: child}
	if got, ok := r.Masked(Call{Command: "echo x > .git/hooks/pre-commit", InDir: true, Runs: true}); !ok || got.Result != tools.GitProgramPathResult {
		t.Fatalf("a child's hook write was not refused: %+v", got)
	}
	r = Router{Workspace: filepath.Join(ws, "plain")}
	if got, ok := r.Masked(Call{Command: "echo x > hooks/pre-commit", InDir: true, Runs: true}); ok {
		t.Fatalf("a write to a directory that is no store was refused: %+v", got)
	}
}
