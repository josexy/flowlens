// Package urlpattern matches anchored URL wildcards, preserving capture spelling.
package urlpattern

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// Matcher compares literals at their actual input position. A wildcard may
// cross authority/path boundaries, so regex-wide case folding would also fold
// path characters accidentally.
type Matcher struct{ literals []string }

func (m *Matcher) NumSubexp() int { return len(m.literals) - 1 }
func Compile(pattern string) (*Matcher, error) {
	if pattern == "" || len(pattern) > 16384 || !utf8.ValidString(pattern) {
		return nil, errors.New("URL pattern must contain 1–16384 UTF-8 bytes")
	}
	m := &Matcher{}
	var literal strings.Builder
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			if i+1 >= len(pattern) || pattern[i+1] != '*' {
				return nil, errors.New("URL patterns only support an escaped literal star")
			}
			i++
			literal.WriteByte('*')
		case '*':
			m.literals = append(m.literals, literal.String())
			literal.Reset()
		default:
			literal.WriteByte(pattern[i])
		}
	}
	m.literals = append(m.literals, literal.String())
	return m, nil
}
func (m *Matcher) FindStringSubmatch(raw string) []string {
	foldEnd := 0
	if scheme := strings.Index(raw, "://"); scheme >= 0 {
		foldEnd = len(raw)
		if offset := strings.IndexAny(raw[scheme+3:], "/?#"); offset >= 0 {
			foldEnd = scheme + 3 + offset
		}
	}
	equalAt := func(literal string, pos int) bool {
		if pos < 0 || pos+len(literal) > len(raw) {
			return false
		}
		folded := max(0, min(len(literal), foldEnd-pos))
		return strings.EqualFold(literal[:folded], raw[pos:pos+folded]) && literal[folded:] == raw[pos+folded:pos+len(literal)]
	}
	if !equalAt(m.literals[0], 0) {
		return nil
	}
	cursor := len(m.literals[0])
	result := []string{raw}
	if len(m.literals) == 1 {
		if cursor == len(raw) {
			return result
		}
		return nil
	}
	for i := 1; i < len(m.literals); i++ {
		literal := m.literals[i]
		start := -1
		if i == len(m.literals)-1 {
			candidate := len(raw) - len(literal)
			if candidate >= cursor && equalAt(literal, candidate) {
				start = candidate
			}
		} else {
			// Only the short scheme/authority prefix needs folded comparisons;
			// path/query literal runs use the standard linear substring search.
			for cursorCandidate := cursor; cursorCandidate < foldEnd; cursorCandidate++ {
				if equalAt(literal, cursorCandidate) {
					start = cursorCandidate
					break
				}
			}
			if start < 0 {
				from := max(cursor, foldEnd)
				if from <= len(raw) {
					if index := strings.Index(raw[from:], literal); index >= 0 {
						start = from + index
					}
				}
			}
		}
		if start < 0 {
			return nil
		}
		result = append(result, raw[cursor:start])
		cursor = start + len(literal)
	}
	return result
}
