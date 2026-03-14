//go:build darwin

package console

import (
	"os"
	"syscall"
	"unsafe"
)

type terminalState struct {
	termios syscall.Termios
}

func makeRaw(file *os.File) (terminalState, error) {
	fd := file.Fd()
	termios, err := getTermios(fd)
	if err != nil {
		return terminalState{}, err
	}

	raw := *termios
	raw.Lflag &^= syscall.ICANON | syscall.ECHO
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0

	if err := setTermios(fd, &raw); err != nil {
		return terminalState{}, err
	}
	return terminalState{termios: *termios}, nil
}

func restoreTerminal(file *os.File, state terminalState) error {
	return setTermios(file.Fd(), &state.termios)
}

func getTermios(fd uintptr) (*syscall.Termios, error) {
	var termios syscall.Termios
	_, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCGETA), uintptr(unsafe.Pointer(&termios)), 0, 0, 0)
	if errno != 0 {
		return nil, errno
	}
	return &termios, nil
}

func setTermios(fd uintptr, termios *syscall.Termios) error {
	_, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCSETA), uintptr(unsafe.Pointer(termios)), 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
