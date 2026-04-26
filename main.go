package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"

	"golang.org/x/term"
)

func main() {
	os.Exit(run())
}

func run() int {
	all := flag.Bool("a", false, "list both remote-tracking and local branches")
	flag.Parse()

	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		fmt.Fprintln(os.Stderr, "git-branch-interactive: stdin/stdout must be a terminal")
		return 1
	}

	check := exec.Command("git", "rev-parse", "--is-inside-work-tree")
	check.Stderr = os.Stderr
	if err := check.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	branches, err := listBranches(*all)
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			os.Stderr.Write(ee.Stderr)
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	// No switchable branches (empty repo, only a detached HEAD line, only
	// `-> ` symbolic refs): just exec `git branch` so its native output
	// (respecting the user's color config) goes straight to the user.
	hasSwitchable := false
	for _, b := range branches {
		if b.Target != "" {
			hasSwitchable = true
			break
		}
	}
	if !hasSwitchable {
		args := []string{"branch"}
		if *all {
			args = append(args, "-a")
		}
		passthrough := exec.Command("git", args...)
		passthrough.Stdout = os.Stdout
		passthrough.Stderr = os.Stderr
		if err := passthrough.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				return ee.ExitCode()
			}
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}

	stdinFd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(stdinFd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "raw mode:", err)
		return 1
	}
	restoreVT, _ := enableVTOutput()

	cols, termRows, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || termRows <= 0 || cols <= 0 {
		termRows, cols = 24, 80
	}

	listHeight := len(branches)
	if listHeight < 1 {
		listHeight = 1
	}
	if listHeight > 12 {
		listHeight = 12
	}
	if max := termRows - 3; max >= 1 && listHeight > max {
		listHeight = max
	}
	H := listHeight + 2

	// Reserve H rows below the current cursor and move to top of region.
	fmt.Fprint(os.Stdout, "\x1b[?25l") // hide cursor
	fmt.Fprint(os.Stdout, strings.Repeat("\r\n", H-1))
	fmt.Fprintf(os.Stdout, "\x1b[%dA\r", H-1)

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			// Cursor is at top-of-region, col 0 (last render leaves it there).
			fmt.Fprint(os.Stdout, "\x1b[J\x1b[?25h")
			restoreVT()
			_ = term.Restore(stdinFd, oldState)
		})
	}
	defer cleanup()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	go func() {
		<-sigCh
		cleanup()
		os.Exit(130)
	}()

	m := newModel(branches, listHeight, cols)
	m.render(os.Stdout)

	buf := make([]byte, 32)
	var pick Branch
	committed := false

loop:
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil || n == 0 {
			break
		}
		if c, _, gErr := term.GetSize(int(os.Stdout.Fd())); gErr == nil && c > 0 {
			m.cols = c
		}

		for _, k := range parseKeys(buf[:n]) {
			switch m.update(k) {
			case resCancel:
				break loop
			case resCommit:
				if b, ok := m.selected(); ok {
					pick = b
					committed = true
					break loop
				}
			}
		}
		m.render(os.Stdout)
	}

	if !committed {
		return 0
	}

	cleanup()

	cmd := exec.Command("git", "switch", pick.Target)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
