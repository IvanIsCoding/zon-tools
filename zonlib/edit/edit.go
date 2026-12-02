// Package edit applies manifest commands to a source-preserving ZON document.
package edit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
	"github.com/IvanIsCoding/zon-tools/zonlib/astjson"
	jsonpatch "github.com/evanphx/json-patch/v5"
)

type operation struct {
	Op    string          `json:"op"`
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value,omitempty"`
}

type editor struct {
	*zon.Document
	ast []byte
}

// Apply executes one or more --then-separated edit commands on a ZON document,
// preserving surrounding formatting and comments while verifying each edit against JSON Patch.
func Apply(src []byte, args []string) ([]byte, error) {
	d, err := zon.ParseDocument(src)
	if err != nil {
		return nil, err
	}
	ast, err := astjson.Marshal(d.Root)
	if err != nil {
		return nil, err
	}
	e := editor{d, ast}
	for {
		end := 0
		for end < len(args) && args[end] != "--then" {
			end++
		}
		cmd := args[:end]
		if len(cmd) < 2 {
			return nil, errors.New("expected VERB PATH [ZON]")
		}
		if err := e.command(cmd); err != nil {
			return nil, fmt.Errorf("%s %s: %w", cmd[0], cmd[1], err)
		}
		if end == len(args) {
			break
		}
		args = args[end+1:]
	}
	return e.Bytes(), nil
}

func equal(a, b zon.Value) bool {
	left, _ := astjson.Marshal(a)
	right, _ := astjson.Marshal(b)
	return bytes.Equal(left, right)
}

func (e *editor) command(args []string) error {
	verb := args[0]
	if verb != "set" && verb != "add" && verb != "remove" {
		return errors.New("unknown verb")
	}
	if len(args) != 3 && !(verb == "remove" && len(args) == 2) {
		return errors.New("unexpected argument count")
	}
	steps, err := parsePath(args[1])
	if err != nil {
		return err
	}
	t, err := resolve(e.Root, steps)
	if err != nil {
		return err
	}
	var value zon.Value
	var literal string
	if len(args) == 3 {
		value, err = zon.Parse([]byte(args[2]))
		if err != nil {
			return err
		}
		literal = args[2][value.Span.Start:value.Span.End]
		if isLines(args[2], value) {
			literal = zon.Format(value)
		}
	}
	switch verb {
	case "set":
		if t.index < 0 {
			return e.insert(t.parent, t.parentPtr, t.name, value, literal)
		}
		if equal(t.value, value) {
			return nil
		}
		payload, err := astjson.Marshal(value)
		if err != nil {
			return err
		}
		return e.apply(operation{"replace", t.ptr, payload}, splice(e.Source, t.value.Span.Start, t.value.Span.End, literal))
	case "add":
		if t.index < 0 {
			return e.insert(t.parent, t.parentPtr, t.name, zon.Value{Kind: zon.Array, Elements: []zon.Value{value}}, ".{ "+literal+" }")
		}
		if t.value.Kind != zon.Array && t.value.Kind != zon.Empty {
			return fmt.Errorf("expected array, found %s", t.value.Kind)
		}
		for _, item := range t.value.Elements {
			if equal(item, value) {
				return nil
			}
		}
		return e.insert(t.value, t.ptr, "", value, literal)
	case "remove":
		if t.index < 0 {
			return nil
		}
		if len(args) == 2 {
			return e.remove(t.parent, t.parentPtr, t.index)
		}
		if t.value.Kind != zon.Array && t.value.Kind != zon.Empty {
			return fmt.Errorf("expected array, found %s", t.value.Kind)
		}
		for i := len(t.value.Elements) - 1; i >= 0; i-- {
			if equal(t.value.Elements[i], value) {
				current, err := resolve(e.Root, steps)
				if err != nil {
					return err
				}
				if err := e.remove(current.value, current.ptr, i); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (e *editor) insert(parent zon.Value, ptr, name string, v zon.Value, literal string) error {
	if name != "" {
		literal = "." + zon.FormatName(name) + " = " + literal
	}
	var op operation
	if parent.Kind == zon.Empty {
		container := zon.Value{Kind: zon.Array, Elements: []zon.Value{v}}
		if name != "" {
			container = zon.Value{Kind: zon.Object, Fields: []zon.Field{{Name: name, Value: v}}}
		}
		raw, err := astjson.Marshal(container)
		if err != nil {
			return err
		}
		op = operation{"replace", ptr, raw}
	} else {
		var raw []byte
		var err error
		if name != "" {
			raw, err = astjson.MarshalField(name, v)
		} else {
			raw, err = astjson.Marshal(v)
		}
		if err != nil {
			return err
		}
		op = operation{"add", ptr + "/value/-", raw}
	}
	return e.apply(op, e.appendEntry(parent, literal))
}

func (e *editor) remove(parent zon.Value, ptr string, index int) error {
	op := operation{Op: "remove", Path: fmt.Sprintf("%s/value/%d", ptr, index)}
	if len(parent.Fields)+len(parent.Elements) == 1 {
		payload, err := astjson.Marshal(zon.Value{Kind: zon.Empty})
		if err != nil {
			return err
		}
		op = operation{"replace", ptr, payload}
	}
	return e.apply(op, e.removeEntry(parent, index))
}

func (e *editor) apply(op operation, rendered string) error {
	b, err := json.Marshal([]operation{op})
	if err != nil {
		return err
	}
	patch, err := jsonpatch.DecodePatch(b)
	if err != nil {
		return err
	}
	patched, err := patch.Apply(e.ast)
	if err != nil {
		return fmt.Errorf("apply JSON Patch: %w", err)
	}
	d, err := zon.ParseDocument([]byte(rendered))
	if err != nil {
		return fmt.Errorf("render edit: %w", err)
	}
	actual, err := astjson.Marshal(d.Root)
	if err != nil {
		return err
	}
	if !jsonpatch.Equal(patched, actual) {
		return fmt.Errorf("rendered document differs from JSON Patch at %q", op.Path)
	}
	e.Document, e.ast = d, actual
	return nil
}
