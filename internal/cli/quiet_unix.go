//go:build darwin || linux

package cli

import (
	"os"

	"golang.org/x/sys/unix"
)

func hideTyping(terminal *os.File) func() {
	handle := int(terminal.Fd())
	before, err := unix.IoctlGetTermios(handle, readSettings)
	if err != nil {
		return func() {}
	}
	quiet := *before
	quiet.Lflag &^= unix.ECHO
	if err := unix.IoctlSetTermios(handle, writeSettings, &quiet); err != nil {
		return func() {}
	}
	return func() { _ = unix.IoctlSetTermios(handle, writeSettingsAndForgetTyping, before) }
}
