//go:build !darwin && !linux

package console

import "os"

func stdinReady(_ *os.File) bool {
	return false
}
