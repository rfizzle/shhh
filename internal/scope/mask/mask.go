// Package mask is the seam between the working scope and the sandbox: the
// facts about containment that the scope must know before it offers to widen
// anything, declared as an interface the scope reads and the sandbox
// provides.
//
// It is a leaf so that neither side imports the other. The scope used to
// import the sandbox for four answers and so sat above everything the
// sandbox reaches (the configuration, the shell, the runner and the
// provider); now the sandbox registers itself here when it is linked and the
// scope asks whoever registered. A binary that links the scope without the
// sandbox has no mask, and the scope answers that case closed rather than
// open (see scope.Classify).
package mask

import (
	"os"
	"path/filepath"
	"sync"
)

// Mask is what containment masks and where it keeps its own stores.
type Mask interface {
	// DenyPaths is the deny mask that cannot be disabled.
	DenyPaths() []string
	// ShhhPaths are shhh's own configuration and state directories.
	ShhhPaths() []string
	// CredentialPaths are the credential stores masked until they are granted.
	CredentialPaths() []string
	// GitStoreOf reports the repository store dir would unmask if it were
	// granted.
	GitStoreOf(dir string) (store string, ok bool)
}

var current Mask

// Use registers the mask. It is called once, from the registering package's
// init, so it takes no lock.
func Use(m Mask) { current = m }

// Current is the registered mask, or nil when none has been.
func Current() Mask { return current }

// Fixed is the deny mask that cannot be disabled: stores whose contents no
// session has honest business reading or writing. It lives in this leaf, and
// not in the sandbox, because it is read twice: by the sandbox when it masks a
// contained command, and by the in-process readers, which cannot import the
// sandbox and would otherwise keep a list of their own to drift from it.
//
// What is here rather than in the sandbox's credential list is decided by
// whether a session could ever have honest business writing to the path.
// Nothing legitimate writes to the user's keyring, their GPG home, their
// password store, or the file curl and git read plaintext passwords out of,
// so those need no way back and get none.
// See docs/capabilities/containment.md#the-deny-mask-is-not-configurable.
func Fixed() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{
		filepath.Join(home, ".ssh"),
		filepath.Join(home, ".aws"),
		filepath.Join(home, ".config", "gh"),
		// .netrc is the one plaintext store on this list and the one most
		// likely to be read by accident: curl and git both consult it
		// without being asked, so a command that merely fetches a URL is
		// a command that has already opened it.
		filepath.Join(home, ".netrc"),
		filepath.Join(home, ".gnupg"),
		filepath.Join(home, ".password-store"),
		filepath.Join(home, ".secrets"),
	}
}

var (
	extraMu sync.RWMutex
	extra   []string
)

// SetDenyExtra records the person's sandbox.deny_extra, which joins the fixed
// mask for the readers exactly as it joins it for a contained command. The
// session sets it wherever it builds the sandbox policy, so the two read one
// setting; it replaces what was set before.
func SetDenyExtra(paths []string) {
	extraMu.Lock()
	defer extraMu.Unlock()
	extra = append([]string(nil), paths...)
}

var (
	scratchMu sync.RWMutex
	scratch   string
)

// SetSessionTmpDir records the directory containment points a contained
// command's TMPDIR at where the mechanism cannot give it a filesystem of its
// own: the one directory under shhh's own files the readers may read. The
// sandbox sets it, resolved, where it builds the wrap; it replaces what was
// set before, and "" is no directory at all.
// See docs/capabilities/containment.md#the-temporary-directory-is-the-sessions-own.
func SetSessionTmpDir(dir string) {
	scratchMu.Lock()
	defer scratchMu.Unlock()
	scratch = dir
}

// SessionTmpDir is the directory SetSessionTmpDir recorded, or "".
func SessionTmpDir() string {
	scratchMu.RLock()
	defer scratchMu.RUnlock()
	return scratch
}

// Denied is the fixed mask and the person's additions: every path a
// model-named read is refused under. The grantable credential stores are not
// here, because a person can grant one.
func Denied() []string {
	extraMu.RLock()
	defer extraMu.RUnlock()
	return append(Fixed(), extra...)
}
