package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type trustAskedKey struct{}

// TrustAskedPaths is the verdict an approval reaches about a write: which of
// the paths the call names are ones the checkout's trust covers, as spelled,
// and so are the ones the person is asked about. The approval takes it when it
// builds its card, so it holds what the person was shown.
func TrustAskedPaths(name, rawArgs string) []string {
	var asked []string
	for _, p := range WrittenPaths(name, rawArgs) {
		if _, ok := TrustGatedPath("", p); ok {
			asked = append(asked, p)
		}
	}
	return asked
}

// WithTrustAsked carries that verdict to the write, which refuses a path the
// checkout's trust covers unless the spelling is one it names: a link
// re-pointed at a covered file since the approval is a write nobody was asked
// about. A context with no verdict names nothing, so a covered path is refused.
func WithTrustAsked(ctx context.Context, asked []string) context.Context {
	return context.WithValue(ctx, trustAskedKey{}, asked)
}

func trustAsked(ctx context.Context, path string) bool {
	asked, _ := ctx.Value(trustAskedKey{}).([]string)
	return slices.Contains(asked, path)
}

// judgedSeam is a test's hand between the steps of openJudged: it is called
// with "resolve" before the path is resolved and with "judged" after the
// judgement, just before the open, so a test can swap a link at either moment
// without a sleep. The sqlite tool adds "engine", after the file is judged and
// before the driver opens it by name. The writers call the same two stages
// around openJudgedWrite. It is nil outside tests.
var judgedSeam func(stage string)

// SetJudgedSeam installs a test's hand between the steps of the judged open
// and returns what puts it back. It exists so a test in another package can
// swap a link between the judgement and the open; nothing else calls it, and
// it does nothing outside a test binary (testing.Testing is false there), so
// no package can set the unsynchronised global in a running shhh.
func SetJudgedSeam(f func(stage string)) (restore func()) {
	if !testing.Testing() {
		return func() {}
	}
	prev := judgedSeam
	judgedSeam = f
	return func() { judgedSeam = prev }
}

// openJudged opens the file the secret guard judged, not the spelling the
// model gave. The spelling is resolved, the resolved path is judged, and that
// path is the one opened, with the final component not followed where the
// platform can say so, so a link swapped in after the judgement is an error
// and not a read. Directory components can still be swapped between the
// resolve and the open: closing that takes an openat chain, which this does
// not do. A refusal and an open error name the model's own spelling, because
// a resolved path can say where a link points.
// See docs/capabilities/containment.md#the-readers-honour-the-deny-mask.
func openJudged(path string) (*os.File, error) {
	if judgedSeam != nil {
		judgedSeam("resolve")
	}
	real, err := resolveFollowing(path)
	if err != nil {
		return nil, openError(path, err)
	}
	if r, ok := newSecretGuard().holder(real); ok {
		return nil, r.refusal(path)
	}
	if judgedSeam != nil {
		judgedSeam("judged")
	}
	f, err := os.OpenFile(real, os.O_RDONLY|openNoFollow, 0)
	if err != nil {
		return nil, openError(path, err)
	}
	return f, nil
}

// OpenJudged is openJudged and the check on the opened file, for a reader
// outside this package: the language-server readers open the file the guard
// judged, not the spelling they were given. It is the one function exported
// for them.
func OpenJudged(path string) (*os.File, error) {
	f, err := openJudged(path)
	if err != nil {
		return nil, err
	}
	if err := refuseOpened(f, path); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// readJudged is os.ReadFile of the file the guard judged.
func readJudged(path string) ([]byte, error) {
	f, err := OpenJudged(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// openError is err with the model's spelling in place of the resolved one.
func openError(spelled string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return &fs.PathError{Op: pe.Op, Path: spelled, Err: pe.Err}
	}
	return err
}

// judgedError is an error already worded for the model: a refusal, or the
// failure to make a parent directory. A caller passes it on as it is rather
// than wrapping it as a failed write.
type judgedError struct{ error }

func (e judgedError) Unwrap() error { return e.error }

// resolveFollowing is resolveLoose for a path about to be opened: a link
// whose target is not there yet is followed to the file a write through it
// would create, as a write through it always has, so the path judged and
// opened is that file and never a link.
func resolveFollowing(path string) (string, error) {
	for hops := 0; hops < 40; hops++ {
		real, err := resolveLoose(path)
		if err != nil {
			return "", err
		}
		fi, err := os.Lstat(real)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			return real, nil
		}
		target, err := os.Readlink(real)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(real), target)
		}
		path = target
	}
	return "", errors.New("too many levels of symbolic links")
}

// openJudgedWrite opens for writing the file the three judgements were made
// on, without following a final-component link. The spelling is resolved
// once, and that path is judged against the secret guard, against the paths
// git runs and against the files the checkout's trust covers, and is then the
// path opened. A file that exists is opened as it is and truncated by the
// caller only after the opened file is judged again; a file that does not is
// created with O_EXCL, so a link planted at the name is an error and not a
// write through it. A file already there keeps its mode, and truncating in
// place is what os.WriteFile did, which is why a symlinked config the person
// owns is still written through to its target.
//
// A trust-covered path is asked, not refused, and the ask was made on the
// spelling as the approval read it (WithTrustAsked); so a resolved path that
// is covered when the spelling was not asked about, which a link re-pointed
// since the approval would give, is refused. Parent directories are made only
// for the spelling's own directory, so a link to nothing whose target's
// directory is missing fails as it always has.
// Directory components can still be swapped between the resolve and the open.
// See docs/capabilities/containment.md#the-readers-honour-the-deny-mask.
func openJudgedWrite(ctx context.Context, path string) (*os.File, error) {
	if judgedSeam != nil {
		judgedSeam("resolve")
	}
	real, err := resolveFollowing(path)
	if err != nil {
		return nil, judgedError{openError(path, err)}
	}
	if err := refuseSecret(path); err != nil {
		return nil, judgedError{err}
	}
	if r, ok := newSecretGuard().holder(real); ok {
		return nil, judgedError{r.refusal(path)}
	}
	if GitProgramPath("", real) {
		return nil, judgedError{ErrGitProgramPath}
	}
	if _, covered := TrustGatedPath("", real); covered && !trustAsked(ctx, path) {
		return nil, judgedError{fmt.Errorf("%s is a file the checkout's trust covers, which the person was not asked about for this write, so nothing was written", path)}
	}
	if dir := filepath.Dir(path); dir != "." {
		parent, err := resolveLoose(dir)
		if err == nil {
			err = os.MkdirAll(parent, 0o755)
		}
		if err != nil {
			return nil, judgedError{fmt.Errorf("cannot create parent directories: %w", openError(path, err))}
		}
	}
	if judgedSeam != nil {
		judgedSeam("judged")
	}
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(real, os.O_WRONLY|openNoFollow, 0)
		if errors.Is(err, fs.ErrNotExist) {
			f, err = os.OpenFile(real, os.O_WRONLY|os.O_CREATE|os.O_EXCL|openNoFollow, newFileMode)
			if errors.Is(err, fs.ErrExist) && attempt == 0 {
				continue // created by something else just now: open it as it is
			}
		}
		if err != nil {
			return nil, openError(path, err)
		}
		if err := refuseOpened(f, path); err != nil {
			f.Close()
			return nil, judgedError{err}
		}
		return f, nil
	}
	return nil, openError(path, fs.ErrExist)
}

// writeJudged writes content to the file the guard judged, whole, and adds
// the execute bits to the opened file where executable. A failure to add them
// is chmodErr: the content is written by then.
func writeJudged(ctx context.Context, path string, content []byte, executable bool) (chmodErr, err error) {
	f, err := openJudgedWrite(ctx, path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := f.Truncate(0); err != nil {
		return nil, openError(path, err)
	}
	if _, err := f.Write(content); err != nil {
		return nil, openError(path, err)
	}
	if executable {
		info, err := f.Stat()
		if err != nil {
			return openError(path, err), nil
		}
		mode := info.Mode().Perm()
		if err := f.Chmod(mode | (mode&0o444)>>2); err != nil {
			return openError(path, err), nil
		}
	}
	return nil, nil
}

// writeFailure is err as the model reads a failed write: a refusal as it is,
// anything else as a failure to write.
func writeFailure(err error) error {
	var je judgedError
	if errors.As(err, &je) {
		return je.error
	}
	return fmt.Errorf("cannot write file: %w", err)
}
