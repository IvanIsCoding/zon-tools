package zonlib

// Document retains the UTF-8 source and comment spans for source-preserving edits.
type Document struct {
	Source   string
	Root     Value
	Comments []Span
}

// ParseDocument parses one value and owns a copy of the complete source.
func ParseDocument(src []byte) (*Document, error) {
	d := &Document{}
	v, err := parse(src, d)
	if err != nil {
		return nil, err
	}
	d.Root = v
	return d, nil
}

// Bytes renders the original document including surrounding trivia.
func (d *Document) Bytes() []byte { return []byte(d.Source) }
