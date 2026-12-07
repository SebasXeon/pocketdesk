// SPDX-License-Identifier: AGPL-3.0-or-later

package knowledge

import (
	"strings"
	"unicode"
)

// Chunk sizes in characters: about 400 tokens, with a short overlap so an
// answer split across two chunks is still found whole in one of them.
const (
	maxChunkChars = 1600
	overlapChars  = 300
)

// Chunk is one searchable piece of a knowledge item.
type Chunk struct {
	// Heading is the Markdown heading path above the text, "A › B".
	Heading string
	Text    string
}

// SplitMarkdown cuts Markdown into chunks along headings and paragraphs.
// Fenced code blocks are never split at their blank lines.
func SplitMarkdown(content string) []Chunk {
	type section struct {
		heading string
		paras   []string
	}
	var (
		sections []section
		cur      section
		stack    []string // heading text by level
		para     []string
		inFence  bool
	)
	flushPara := func() {
		if p := strings.TrimSpace(strings.Join(para, "\n")); p != "" {
			cur.paras = append(cur.paras, p)
		}
		para = nil
	}
	flushSection := func() {
		flushPara()
		if len(cur.paras) > 0 {
			sections = append(sections, cur)
		}
		cur = section{heading: joinHeading(stack)}
	}

	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			para = append(para, line)
			continue
		}
		if !inFence {
			if level, text := headingOf(trimmed); level > 0 {
				flushSection()
				if len(stack) >= level {
					stack = stack[:level-1]
				}
				for len(stack) < level-1 {
					stack = append(stack, "")
				}
				stack = append(stack, text)
				cur.heading = joinHeading(stack)
				continue
			}
			if trimmed == "" {
				flushPara()
				continue
			}
		}
		para = append(para, line)
	}
	flushSection()

	var out []Chunk
	for _, s := range sections {
		for _, text := range pack(s.paras) {
			out = append(out, Chunk{Heading: s.heading, Text: text})
		}
	}
	return out
}

// headingOf returns the level and text of an ATX heading ("## Text").
func headingOf(line string) (int, string) {
	level := 0
	for level < len(line) && line[level] == '#' {
		level++
	}
	if level == 0 || level > 6 || level >= len(line) || line[level] != ' ' {
		return 0, ""
	}
	return level, strings.TrimSpace(strings.TrimRight(strings.TrimSpace(line[level:]), "#"))
}

func joinHeading(stack []string) string {
	var parts []string
	for _, h := range stack {
		if h != "" {
			parts = append(parts, h)
		}
	}
	return strings.Join(parts, " › ")
}

// pack joins paragraphs into chunks of at most maxChunkChars. A chunk
// after the first starts with the previous chunk's last paragraph when
// that paragraph is short.
func pack(paras []string) []string {
	var pieces []string
	for _, p := range paras {
		pieces = append(pieces, splitLong(p, maxChunkChars)...)
	}
	var (
		out  []string
		cur  []string
		size int
	)
	for _, p := range pieces {
		if size > 0 && size+2+len(p) > maxChunkChars {
			out = append(out, strings.Join(cur, "\n\n"))
			last := cur[len(cur)-1]
			cur, size = nil, 0
			if len(last) <= overlapChars && len(last)+2+len(p) <= maxChunkChars {
				cur, size = []string{last}, len(last)
			}
		}
		if size > 0 {
			size += 2
		}
		cur = append(cur, p)
		size += len(p)
	}
	if len(cur) > 0 {
		out = append(out, strings.Join(cur, "\n\n"))
	}
	return out
}

// splitLong cuts text longer than max at sentence ends, then at spaces,
// then anywhere.
func splitLong(text string, max int) []string {
	var out []string
	for len(text) > max {
		cut := lastBreak(text[:max], func(r rune, next byte) bool {
			return (r == '.' || r == '!' || r == '?' || r == '\n') && (next == ' ' || next == '\n')
		})
		if cut < max/2 {
			cut = lastBreak(text[:max], func(r rune, _ byte) bool { return unicode.IsSpace(r) })
		}
		if cut < max/2 {
			cut = max
			for cut > 0 && !isRuneStart(text[cut]) {
				cut--
			}
		}
		out = append(out, strings.TrimSpace(text[:cut]))
		text = strings.TrimSpace(text[cut:])
	}
	if text != "" {
		out = append(out, text)
	}
	return out
}

// lastBreak returns the index just after the last rune in s that ok
// accepts, or 0.
func lastBreak(s string, ok func(r rune, next byte) bool) int {
	best := 0
	for i, r := range s {
		next := byte(' ')
		end := i + len(string(r))
		if end < len(s) {
			next = s[end]
		}
		if ok(r, next) {
			best = end
		}
	}
	return best
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }
