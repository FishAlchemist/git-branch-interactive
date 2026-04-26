package main

import (
	"os/exec"
	"regexp"
	"strings"
)

type Branch struct {
	Raw     string // raw line including ANSI color codes
	Plain   string // ANSI-stripped text used for filtering
	Target  string // branch name for `git switch`; empty if this line is not switchable
	Current bool
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

func stripANSI(s string) string {
	return ansiRE.ReplaceAllString(s, "")
}

func listBranches(all bool) ([]Branch, error) {
	args := []string{"branch", "--color=always"}
	if all {
		args = append(args, "-a")
	}
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return nil, err
	}

	var bs []Branch
	for _, raw := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if raw == "" {
			continue
		}
		plain := stripANSI(raw)
		if len(plain) < 2 {
			continue
		}
		prefix := plain[:2]
		body := strings.TrimSpace(plain[2:])
		b := Branch{
			Raw:     raw,
			Plain:   plain,
			Current: prefix == "* " && !strings.HasPrefix(body, "(HEAD detached"),
		}
		if body != "" && !strings.HasPrefix(body, "(HEAD detached") && !strings.Contains(body, " -> ") {
			target := body
			if strings.HasPrefix(target, "remotes/") {
				target = strings.TrimPrefix(target, "remotes/")
				if i := strings.Index(target, "/"); i >= 0 {
					target = target[i+1:]
				}
			}
			if target != "" {
				b.Target = target
			}
		}
		bs = append(bs, b)
	}
	return bs, nil
}
