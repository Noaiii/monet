//go:build linux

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
	index := fd / 64
	if index >= len(set.Bits) {
		return false
	}
	set.Bits[index] = 1 << uint(fd%64)

	timeout := syscall.Timeval{}
	count, err := syscall.Select(fd+1, &set, nil, nil, &timeout)
	if err != nil || count == 0 {
		return false
	}
	return set.Bits[index]&(1<<uint(fd%64)) != 0
}
