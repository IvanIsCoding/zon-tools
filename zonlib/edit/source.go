package edit

import (
	"sort"
	"strings"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
)

func splice(s string, start, end int, insert string) string { return s[:start] + insert + s[end:] }

func entries(v zon.Value) []zon.Span {
	var spans []zon.Span
	for _, f := range v.Fields {
		spans = append(spans, f.Span)
	}
	for _, item := range v.Elements {
		spans = append(spans, item.Span)
	}
	return spans
}

// punctuation searches a gap between parsed entries, skipping PEG-recognized comments.
func (e *editor) punctuation(start, end int, want byte) int {
	i := sort.Search(len(e.Comments), func(i int) bool { return e.Comments[i].End > start })
	for pos := start; pos < end; pos++ {
		if i < len(e.Comments) && pos == e.Comments[i].Start {
			pos = e.Comments[i].End - 1
			i++
		} else if e.Source[pos] == want {
			return pos
		}
	}
	return -1
}

func lineStart(s string, pos int) int { return strings.LastIndexByte(s[:pos], '\n') + 1 }
func indent(s string, pos int) string {
	line := s[lineStart(s, pos):pos]
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

func (e *editor) appendEntry(v zon.Value, entry string) string {
	s := e.Source
	closePos := v.Span.End - 1
	items := entries(v)
	open := e.punctuation(v.Span.Start, closePos, '{')
	anchor := open + 1
	indentation := indent(s, closePos) + "    "
	trailing := false
	needsComma := false
	lastIsLines := false
	if len(items) > 0 {
		last := items[len(items)-1]
		indentation = indent(s, last.Start)
		anchor = last.End
		if v.Kind == zon.Array {
			lastIsLines = isLines(s, v.Elements[len(items)-1])
		} else {
			lastIsLines = isLines(s, v.Fields[len(items)-1].Value)
		}
		comma := e.punctuation(anchor, closePos, ',')
		trailing = comma >= 0
		if trailing {
			anchor = comma + 1
		} else {
			needsComma = true
		}
	}
	gap := s[anchor:closePos]
	newline := "\n"
	if strings.Contains(s[v.Span.Start:v.Span.End], "\r\n") {
		newline = "\r\n"
	}
	if n := strings.IndexByte(gap, '\n'); n >= 0 {
		pos := anchor + n + 1
		if len(items) == 0 {
			pos = lineStart(s, closePos)
		}
		suffix := ""
		if trailing || len(items) == 0 {
			suffix = ","
		}
		// A multiline string consumes the rest of its last physical line.
		// Put the separating comma on the following line in this case.
		if needsComma && lastIsLines {
			entry = ", " + entry
			needsComma = false
		}
		s = splice(s, pos, pos, indentation+entry+suffix+newline)
	} else {
		space := " "
		if len(items) == 0 && gap == "" {
			space = ""
		}
		if len(items) > 1 && !strings.Contains(s[items[len(items)-2].End:items[len(items)-1].Start], " ") {
			space = ""
		}
		suffix := ""
		if trailing {
			suffix = ","
		}
		s = splice(s, anchor, anchor, space+entry+suffix)
	}
	if needsComma {
		s = splice(s, anchor, anchor, ",")
	}
	return s
}

func isLines(s string, v zon.Value) bool { return s[v.Span.Start] == '\\' }

// inlineCommentEnd leaves the physical line ending in the surrounding source.
func inlineCommentEnd(s string, end, limit int) int {
	tail := s[end:limit]
	if strings.HasPrefix(strings.TrimLeft(tail, " \t"), "//") {
		if i := strings.IndexByte(tail, '\n'); i >= 0 {
			end += i
			if s[end-1] == '\r' {
				end--
			}
		}
	}
	return end
}

// expandLine widens [start, end) to cover the whole line when nothing else
// precedes start (within minStart) or follows end (before limit).
func expandLine(s string, start, end, minStart, limit int) (int, int, bool) {
	line := lineStart(s, start)
	if line < minStart || strings.Trim(s[line:start], " \t") != "" {
		return start, end, false
	}
	if n := strings.IndexByte(s[end:limit], '\n'); n >= 0 && strings.Trim(s[end:end+n], " \t\r") == "" {
		return line, end + n + 1, true
	}
	return start, end, true
}

// removeEntry removes the entry and its comma independently when comments
// occupy the gap between them. Own-line comments in that gap survive.
func (e *editor) removeEntry(v zon.Value, index int) string {
	s := e.Source
	items := entries(v)
	item := items[index]
	limit := v.Span.End - 1
	if index+1 < len(items) {
		limit = items[index+1].Start
	}
	comma := e.punctuation(item.End, limit, ',')
	start, end := item.Start, item.End
	if comma >= 0 && strings.Trim(s[end:comma], " \t\r\n") == "" {
		end = comma + 1
	}
	end = inlineCommentEnd(s, end, limit)
	var lineOwned bool
	start, end, lineOwned = expandLine(s, start, end, 0, limit)
	if !lineOwned && index+1 < len(items) {
		end += len(s[end:limit]) - len(strings.TrimLeft(s[end:limit], " \t"))
	}
	// Drop the horizontal gap owned by the deleted last entry.
	if index+1 == len(items) && start == item.Start {
		for start > 0 && (s[start-1] == ' ' || s[start-1] == '\t') {
			start--
		}
	}
	if comma >= end {
		// A comment separates the value from its comma. Remove the
		// delimiter's own inline comment while retaining standalone lines.
		commaStart, commaEnd, _ := expandLine(s, comma, inlineCommentEnd(s, comma+1, limit), end, limit)
		s = splice(s, commaStart, commaEnd, "")
	}
	s = splice(s, start, end, "")
	if comma < 0 && index > 0 {
		prev := e.punctuation(items[index-1].End, item.Start, ',')
		s = splice(s, prev, prev+1, "")
	}
	return s
}
