package transport

import (
	"errors"
	"fmt"
)

var (
	ErrAbort            = errors.New("transport aborted")
	ErrDrop             = errors.New("transport dropped")
	ErrBackpressure     = errors.New("transport backpressure")
	ErrNeedMoreData     = errors.New("transport need more data")
	ErrUnsupportedCodec = errors.New("transport unsupported codec")
)

type StageError struct {
	Phase string
	Name  string
	Cause error
}

func (e *StageError) Error() string {
	if e == nil {
		return "<nil>"
	}
	switch {
	case e.Cause == nil:
		return fmt.Sprintf("%s stage %q failed", e.Phase, e.Name)
	case e.Name == "":
		return fmt.Sprintf("%s stage failed: %v", e.Phase, e.Cause)
	default:
		return fmt.Sprintf("%s stage %q failed: %v", e.Phase, e.Name, e.Cause)
	}
}

func (e *StageError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func WrapStageError(phase, name string, err error) error {
	if err == nil {
		return nil
	}
	var stageErr *StageError
	if errors.As(err, &stageErr) {
		return err
	}
	return &StageError{Phase: phase, Name: name, Cause: err}
}
