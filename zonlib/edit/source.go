package edit

import (
	"sort"
	"strings"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
)

func splice(s string, start, end int, insert string) string { return s[:start] + insert + s[end:] }

type source struct{ *zon.Document }

func entries(d source, v zon.Value) []zon.Span {
	var spans []zon.Span
	for _, f := range v.Fields {
		spans = append(spans, zon.Span{Start: d.FieldStarts[f.Value.Span.Start], End: f.Value.Span.End})
	}
	for _, item := range v.Elements {
		spans = append(spans, item.Span)
	}
	return spans
}

// punctuation searches a gap between parsed entries, skipping PEG-recognized comments.
func (d source) punctuation(start, end int, want byte) int {
	i := sort.Search(len(d.Comments), func(i int) bool { return d.Comments[i].End > start })
	for pos := start; pos < end; pos++ {
		if i < len(d.Comments) && pos == d.Comments[i].Start {
			pos = d.Comments[i].End - 1
			i++
		} else if d.Source[pos] == want {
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

func (d source) appendEntry(v zon.Value, entry string) string {
	s := d.Source
	closePos := v.Span.End - 1
	items := entries(d, v)
	open := d.punctuation(v.Span.Start, closePos, '{')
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
		comma := d.punctuation(anchor, closePos, ',')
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

// removeEntry removes the entry and its comma independently when comments
// occupy the gap between them. Own-line comments in that gap survive.
func (d source) removeEntry(v zon.Value, index int) string {
	s := d.Source
	items := entries(d, v)
	item := items[index]
	limit := v.Span.End - 1
	if index+1 < len(items) {
		limit = items[index+1].Start
	}
	comma := d.punctuation(item.End, limit, ',')
	start, end := item.Start, item.End
	if comma >= 0 && strings.Trim(s[end:comma], " \t\r\n") == "" {
		end = comma + 1
	}
	end = inlineCommentEnd(s, end, limit)
	line := lineStart(s, start)
	if strings.Trim(s[line:start], " \t") == "" {
		if n := strings.IndexByte(s[end:limit], '\n'); n >= 0 && strings.Trim(s[end:end+n], " \t\r") == "" {
			start, end = line, end+n+1
		}
	} else if index+1 < len(items) {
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
		commaEnd := inlineCommentEnd(s, comma+1, limit)
		commaStart := comma
		if first := lineStart(s, comma); first >= end && strings.Trim(s[first:comma], " \t") == "" {
			if n := strings.IndexByte(s[commaEnd:limit], '\n'); n >= 0 && strings.Trim(s[commaEnd:commaEnd+n], " \t\r") == "" {
				commaStart, commaEnd = first, commaEnd+n+1
			}
		}
		s = splice(s, commaStart, commaEnd, "")
	}
	s = splice(s, start, end, "")
	if comma < 0 && index > 0 {
		prev := d.punctuation(items[index-1].End, item.Start, ',')
		s = splice(s, prev, prev+1, "")
	}
	return s
}
