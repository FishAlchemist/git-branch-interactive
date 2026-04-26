package main

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

type keyKind int

const (
	kNone keyKind = iota
	kRune
	kEnter
	kUp
	kDown
	kBackspace
	kEsc
	kCtrlC
)

type key struct {
	kind keyKind
	r    rune
}

func parseKeys(buf []byte) []key {
	var out []key
	for i := 0; i < len(buf); {
		b := buf[i]
		switch {
		case b == 0x1b:
			if i+2 < len(buf) && buf[i+1] == '[' {
				switch buf[i+2] {
				case 'A':
					out = append(out, key{kind: kUp})
					i += 3
					continue
				case 'B':
					out = append(out, key{kind: kDown})
					i += 3
					continue
				}
				i += 3
				continue
			}
			out = append(out, key{kind: kEsc})
			i++
		case b == 0x03:
			out = append(out, key{kind: kCtrlC})
			i++
		case b == 0x0d || b == 0x0a:
			out = append(out, key{kind: kEnter})
			i++
		case b == 0x7f || b == 0x08:
			out = append(out, key{kind: kBackspace})
			i++
		case b < 0x20:
			i++
		default:
			r, sz := utf8.DecodeRune(buf[i:])
			if r == utf8.RuneError && sz <= 1 {
				i++
				continue
			}
			out = append(out, key{kind: kRune, r: r})
			i += sz
		}
	}
	return out
}

type model struct {
	branches    []Branch
	filtered    []int
	cursor      int
	viewTop     int
	query       string
	highlighted bool
	listHeight  int
	cols        int
}

func newModel(bs []Branch, listHeight, cols int) *model {
	if listHeight < 1 {
		listHeight = 1
	}
	if cols < 1 {
		cols = 80
	}
	m := &model{branches: bs, listHeight: listHeight, cols: cols}
	m.refilter()
	for i, b := range bs {
		if b.Current {
			for j, idx := range m.filtered {
				if idx == i {
					m.cursor = j
					break
				}
			}
			break
		}
	}
	m.adjustViewport()
	return m
}

func (m *model) refilter() {
	q := strings.ToLower(m.query)
	m.filtered = m.filtered[:0]
	for i, b := range m.branches {
		if q == "" || strings.Contains(strings.ToLower(b.Plain), q) {
			m.filtered = append(m.filtered, i)
		}
	}
	if m.cursor >= len(m.filtered) {
		m.cursor = len(m.filtered) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m *model) adjustViewport() {
	if m.cursor < m.viewTop {
		m.viewTop = m.cursor
	}
	if m.cursor >= m.viewTop+m.listHeight {
		m.viewTop = m.cursor - m.listHeight + 1
	}
	if m.viewTop < 0 {
		m.viewTop = 0
	}
}

type updateResult int

const (
	resContinue updateResult = iota
	resCancel
	resCommit
)

func (m *model) update(k key) updateResult {
	switch k.kind {
	case kEsc, kCtrlC:
		return resCancel
	case kUp:
		if m.cursor > 0 {
			m.cursor--
		}
		m.highlighted = false
		m.adjustViewport()
	case kDown:
		if m.cursor < len(m.filtered)-1 {
			m.cursor++
		}
		m.highlighted = false
		m.adjustViewport()
	case kBackspace:
		if len(m.query) > 0 {
			r, sz := utf8.DecodeLastRuneInString(m.query)
			if r != utf8.RuneError {
				m.query = m.query[:len(m.query)-sz]
			} else {
				m.query = m.query[:len(m.query)-1]
			}
			m.refilter()
			m.adjustViewport()
		}
		m.highlighted = false
	case kRune:
		m.query += string(k.r)
		m.refilter()
		m.adjustViewport()
		m.highlighted = false
	case kEnter:
		if len(m.filtered) == 0 {
			return resContinue
		}
		sel := m.branches[m.filtered[m.cursor]]
		if sel.Target == "" {
			return resContinue
		}
		if !m.highlighted {
			m.highlighted = true
			return resContinue
		}
		return resCommit
	}
	return resContinue
}

func (m *model) selected() (Branch, bool) {
	if len(m.filtered) == 0 {
		return Branch{}, false
	}
	return m.branches[m.filtered[m.cursor]], true
}

func truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	count := 0
	for i := range s {
		count++
		if count == max {
			return s[:i] + "…"
		}
	}
	return s
}

// render writes one full frame. Assumes cursor at column 0 of the top
// row of the reserved region; leaves it back there.
func (m *model) render(w io.Writer) {
	var buf bytes.Buffer
	H := m.listHeight + 2

	// Row 0: prompt
	buf.WriteString("\x1b[2K")
	buf.WriteString(truncate("> "+m.query, m.cols))

	// Row 1: status
	buf.WriteString("\r\n\x1b[2K\x1b[2m")
	buf.WriteString(truncate(fmt.Sprintf("── %d/%d branches ──", len(m.filtered), len(m.branches)), m.cols))
	buf.WriteString("\x1b[0m")

	// Rows 2..H-1: list area
	for i := 0; i < m.listHeight; i++ {
		buf.WriteString("\r\n\x1b[2K")
		if i == 0 && len(m.filtered) == 0 {
			buf.WriteString("\x1b[2m")
			buf.WriteString(truncate("(no matches)", m.cols))
			buf.WriteString("\x1b[0m")
			continue
		}
		idx := m.viewTop + i
		if idx >= len(m.filtered) {
			continue
		}
		b := m.branches[m.filtered[idx]]
		isCursor := idx == m.cursor
		if isCursor {
			// Cursor row: overwrite the whole line with reverse/green-bg.
			// We drop git's embedded colors here because an inner `\x1b[0m`
			// would clear our background mid-line.
			var sgr string
			if m.highlighted {
				sgr = "\x1b[30;42m"
			} else {
				sgr = "\x1b[7m"
			}
			buf.WriteString(sgr)
			buf.WriteString(truncate(b.Plain, m.cols))
			buf.WriteString("\x1b[0m")
		} else {
			if utf8.RuneCountInString(b.Plain) <= m.cols {
				buf.WriteString(b.Raw)
			} else {
				buf.WriteString(truncate(b.Plain, m.cols))
			}
		}
	}

	buf.WriteString("\r")
	if H-1 > 0 {
		fmt.Fprintf(&buf, "\x1b[%dA", H-1)
	}

	w.Write(buf.Bytes())
}
