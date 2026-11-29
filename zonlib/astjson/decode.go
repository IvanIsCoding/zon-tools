package astjson

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
)

// Unmarshal decodes one complete typed AST JSON document.
func Unmarshal(data []byte) (zon.Value, error) {
	if !utf8.Valid(data) {
		return zon.Value{}, errors.New("invalid UTF-8 in AST JSON")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var raw any
	if err := d.Decode(&raw); err != nil {
		return zon.Value{}, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return zon.Value{}, errors.New("unexpected data after AST")
	}
	return decode(raw, "$", 0)
}

func byteValue(raw any) (string, bool) {
	if s, ok := raw.(string); ok {
		return s, true
	}
	obj, ok := raw.(map[string]any)
	if !ok || len(obj) != 1 {
		return "", false
	}
	s, ok := obj["base64"].(string)
	if !ok {
		return "", false
	}
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	return string(b), err == nil
}

func validName(s string) bool { return s != "" && !strings.ContainsRune(s, 0) }

func decode(raw any, path string, depth int) (zon.Value, error) {
	var v zon.Value
	obj, _ := raw.(map[string]any)
	kind, _ := obj["kind"].(string)
	payload, present := obj["value"]
	if !present || len(obj) != 2 || kind == "" {
		return v, fmt.Errorf("%s: expected kind and value", path)
	}
	if depth > 1024 {
		return v, fmt.Errorf("%s: nesting limit exceeded", path)
	}
	v.Kind = zon.Kind(kind)
	var ok bool
	switch v.Kind {
	case zon.Null, zon.Empty:
		ok = payload == nil
	case zon.Boolean:
		v.Bool, ok = payload.(bool)
	case zon.Integer, zon.Float:
		s, isText := payload.(string)
		if isText && s != "" {
			n, err := zon.Parse([]byte(s))
			if err == nil && n.Kind == v.Kind && zon.Format(n) == s {
				return n, nil
			}
		}
	case zon.Character:
		n, isNum := payload.(json.Number)
		i, err := n.Int64()
		ok = isNum && err == nil && i >= 0 && i <= utf8.MaxRune && utf8.ValidRune(rune(i))
		v.Char = rune(i)
	case zon.String, zon.Enum:
		v.Text, ok = byteValue(payload)
		ok = ok && (v.Kind != zon.Enum || validName(v.Text))
	case zon.Array, zon.Object:
		items, isArray := payload.([]any)
		if !isArray {
			break
		}
		if len(items) == 0 {
			return v, fmt.Errorf("%s: use kind empty for .{}", path)
		}
		seen := map[string]bool{}
		for i, item := range items {
			childPath := fmt.Sprintf("%s.value[%d]", path, i)
			if v.Kind == zon.Array {
				child, err := decode(item, childPath, depth+1)
				if err != nil {
					return v, err
				}
				v.Elements = append(v.Elements, child)
				continue
			}
			field, _ := item.(map[string]any)
			name, valid := byteValue(field["name"])
			if len(field) != 2 || !valid || !validName(name) || seen[name] {
				return v, fmt.Errorf("%s: invalid or duplicate field name", childPath)
			}
			seen[name] = true
			child, err := decode(field["value"], childPath+".value", depth+1)
			if err != nil {
				return v, err
			}
			v.Fields = append(v.Fields, zon.Field{Name: name, Value: child})
		}
		ok = true
	}
	if !ok {
		return v, fmt.Errorf("%s: invalid %q node", path, kind)
	}
	return v, nil
}

// Render produces validated, comment-free ZON from one typed AST JSON document.
func Render(src []byte) ([]byte, error) {
	v, err := Unmarshal(src)
	if err != nil {
		return nil, err
	}
	out := []byte(zon.Format(v))
	if _, err := zon.Parse(out); err != nil {
		return nil, err
	}
	return out, nil
}
