//go:build !windows && !darwin && !linux

package autostart

type unsupportedController struct{}

func newController(exePath string, args []string) (Controller, error) {
	return unsupportedController{}, nil
}

func (unsupportedController) Inspect() (Status, error) {
	return Status{Supported: false, Reason: ErrUnsupported.Error()}, nil
}

func (unsupportedController) Enable() (Status, error) {
	return Status{}, ErrUnsupported
}

func (unsupportedController) Disable() (Status, error) {
	return Status{}, ErrUnsupported
}
