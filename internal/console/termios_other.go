//go:build !darwin && !linux

package console

import (
	"fmt"
	"os"
)

type terminalState struct{}

func makeRaw(_ *os.File) (terminalState, error) {
	return terminalState{}, fmt.Errorf("raw terminal mode is not supported on this platform")
}

func restoreTerminal(_ *os.File, _ terminalState) error {
	return nil
}
