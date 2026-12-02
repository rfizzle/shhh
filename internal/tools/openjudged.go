package tools

import (
	"errors"
	"io/fs"
	"os"
)

// judgedSeam is a test's hand between the steps of openJudged: it is called
// with "resolve" before the path is resolved and with "judged" after the
// judgement, just before the open, so a test can swap a link at either moment
// without a sleep. The sqlite tool adds "engine", after the file is judged and
// before the driver opens it by name. It is nil outside tests.
var judgedSeam func(stage string)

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
	real, err := resolveLoose(path)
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

// openError is err with the model's spelling in place of the resolved one.
func openError(spelled string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return &fs.PathError{Op: pe.Op, Path: spelled, Err: pe.Err}
	}
	return err
}
