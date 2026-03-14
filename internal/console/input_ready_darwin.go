//go:build darwin

package console

import (
	"os"
	"syscall"
)

func stdinReady(file *os.File) bool {
	if file == nil {
		return false
	}

	fd := int(file.Fd())
	var set syscall.FdSet
	index := fd / 32
	if index >= len(set.Bits) {
		return false
	}
	set.Bits[index] = 1 << uint(fd%32)

	timeout := syscall.Timeval{}
	if err := syscall.Select(fd+1, &set, nil, nil, &timeout); err != nil {
		return false
	}
	return set.Bits[index]&(1<<uint(fd%32)) != 0
}
