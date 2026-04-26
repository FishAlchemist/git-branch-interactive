//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

func enableVTOutput() (func(), error) {
	h := windows.Handle(os.Stdout.Fd())
	var orig uint32
	if err := windows.GetConsoleMode(h, &orig); err != nil {
		return func() {}, nil
	}
	want := orig | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING | windows.DISABLE_NEWLINE_AUTO_RETURN
	if err := windows.SetConsoleMode(h, want); err != nil {
		return func() {}, err
	}
	return func() { _ = windows.SetConsoleMode(h, orig) }, nil
}
