package zonlib

// Document retains the UTF-8 source and byte ranges for source-preserving edits.
// A field's value start maps to its leading dot in FieldStarts.
type Document struct {
	Source      string
	Root        Value
	Comments    []Span
	FieldStarts map[int]int
}

// ParseDocument parses one value and owns a copy of the complete source.
func ParseDocument(src []byte) (*Document, error) {
	d := &Document{FieldStarts: make(map[int]int)}
	v, err := parse(src, d)
	if err != nil {
		return nil, err
	}
	d.Root = v
	return d, nil
}

// Bytes renders the original document including surrounding trivia.
func (d *Document) Bytes() []byte { return []byte(d.Source) }
