package cli

import (
	"fmt"
	"path/filepath"

	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/llm/catalog"
	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/persona"
	"github.com/rfizzle/shhh/internal/spend"
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/chat"
)

// personaKind is the drafter's lean for a session.
func personaKind(session chatSession) persona.Kind {
	if session.conversation {
		return persona.KindChat
	}
	return persona.KindCode
}

// buildPersonas wires /agents new: the drafter on agents.drafter_model, or
// down the bounded-call chain where that is unset, and a save
// that writes the file and makes the role spawnable in this session.
// See docs/capabilities/subagents.md#a-profile-is-drafted-in-conversation.
func buildPersonas(session chatSession, env *sessionEnv, agents *agentProfiles, sup *subagent.Supervisor, ledger *meter.Ledger, prices *pricing.Table) chat.Personas {
	kind := personaKind(session)
	drafter := persona.NewDrafter(ledger.For(env.prov, spend.SourcePersona), persona.Config{ModelAt: env.flowModelAt(env.cfg, flowDrafter), Scrub: session.vault.Scrub})
	cwd := workingDir()
	if cwd == "" {
		cwd = "."
	}
	p := chat.Personas{
		Kind:      kind,
		Enabled:   drafter.Enabled(),
		Draft:     drafter.Draft,
		Models:    catalog.Models(env.prov.Name()),
		GlobalDir: persona.Dir(persona.ScopeGlobal, cwd),
	}
	if kind == persona.KindCode {
		p.ProjectDir = persona.Dir(persona.ScopeProject, cwd)
	}
	// Read on every frame the manager draws, so a role saved from the card
	// above appears in the list under it without the session restarting.
	p.Roles = func() []chat.SpawnableRole { return agents.roles(cwd) }
	p.Existing = func() []string {
		var builtins []string
		for name := range sup.Profiles() {
			builtins = append(builtins, string(name))
		}
		return persona.Existing(agents.defs(), builtins...)
	}
	// register reads a profile file and makes the role it defines the one
	// this session spawns: the drafter's save and the manager's editor both
	// end here, so a role written either way reaches the supervisor, the
	// spawn card and the spawn tool the same way. Nothing is changed until
	// the file has loaded, so a file the loader refuses leaves the running
	// role as it was.
	register := func(path string) error {
		def, err := loadProfileFile(projectTrust(), path)
		if err != nil {
			return err
		}
		prof, err := profileFromDefinition(def)
		if err != nil {
			return err
		}
		prof.Checkout = fromCheckout(def, cwd)
		// A conversation spawns the roles that read, which is what it was
		// started with; an edit that grants a writing tier is refused
		// rather than let in (docs/capabilities/chat.md#colleagues-not-workers).
		if kind == persona.KindChat && prof.Writes {
			return fmt.Errorf("agent profile %s: grants a tier that writes, and a conversation spawns only roles that read", path)
		}
		// Both maps are written under one hold of mu; AddProfile and offerOn
		// below take their own locks, so mu is released before them.
		agents.mu.Lock()
		agents.definitions[def.Name] = def
		agents.profiles[prof.Name] = prof
		agents.mu.Unlock()
		sup.AddProfile(prof)
		// The spawn tool's role enum is the profiles at the time it was
		// built, and its model list the models they named; rebuild it so
		// the next request can name the new role and the model it brought.
		spawnModels{env: env, agents: agents, prices: prices}.offerOn(sup.Profiles(), nil)
		return nil
	}
	p.Save = func(scope persona.Scope, d persona.Draft, overwrite bool) (string, error) {
		if kind == persona.KindChat {
			// Chat has no project state; the card never offers one, and
			// this is the guarantee behind the card.
			scope = persona.ScopeGlobal
		}
		dir := persona.Dir(scope, cwd)
		if scope == persona.ScopeProject {
			if err := profileSaveRefusal(); err != nil {
				return "", err
			}
		}
		var path string
		err := ownProfile(scope, dir, func() (_ string, err error) {
			path, err = persona.Write(dir, d, kind, overwrite)
			return path, err
		})
		if err != nil {
			return path, err
		}
		return path, register(path)
	}
	p.Reload = register
	p.Open = func(path string) (*persona.Source, error) { return openProfile(projectTrust(), path) }
	// A profile opened from the manager is saved over its own file. A
	// checkout's profile is saved only where it is read: in a checkout the
	// person has trusted
	// (docs/capabilities/subagents.md#a-profile-is-a-file).
	p.SaveOpened = func(src *persona.Source, d persona.Draft) (string, error) {
		scope, dir := persona.ScopeGlobal, filepath.Dir(src.Path)
		if dir == config.ProjectAgentDir(cwd) {
			scope = persona.ScopeProject
			if err := profileSaveRefusal(); err != nil {
				return src.Path, err
			}
		}
		// register refuses a writing role in a conversation, and it runs
		// after the file is written, so the same refusal is asked first.
		if kind == persona.KindChat && d.Writes() {
			return src.Path, fmt.Errorf("agent profile %s: grants a tier that writes, and a conversation spawns only roles that read", src.Path)
		}
		var path string
		err := ownProfile(scope, dir, func() (_ string, err error) {
			path, err = persona.SaveOpened(src, d)
			return path, err
		})
		if err != nil {
			return path, err
		}
		return path, register(path)
	}
	return p
}

// profileSaveRefusal is what a save into the checkout's profile directory is
// told when the checkout does not allow its own resources to load: a profile
// written there would be registered live under no answer, and in a held
// checkout it would sit beside changes nobody accepted.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func profileSaveRefusal() error { return saveRefusal("profiles") }

// saveRefusal is profileSaveRefusal for what names the covered files saved
// (a skill proposal's is "skills").
func saveRefusal(what string) error {
	// Read again: a checkout that became held since the session started
	// refuses the save.
	forgetProjectTrust()
	t := projectTrust()
	switch {
	case t.Allows():
		return nil
	case t.Held():
		return fmt.Errorf("this checkout has changes you have not accepted, so its %s are not saved; accept them with /trust first", what)
	}
	return fmt.Errorf("this checkout is not trusted, so its %s are not saved; trust it with /trust first", what)
}

// ownProfile runs a save of a profile into dir. The person's save into the
// checkout's directory moves the trust record past it (ownProfileWrite); a
// save into the user's own directory is no business of trust's.
func ownProfile(scope persona.Scope, dir string, write func() (string, error)) error {
	if scope != persona.ScopeProject {
		_, err := write()
		return err
	}
	defer forgetProjectTrust()
	return ownProfileWrite(filepath.Dir(filepath.Dir(dir)), write)
}
