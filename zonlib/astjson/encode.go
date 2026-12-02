// Package astjson converts between ZON values and the typed JSON emitted by zon2json.
package astjson

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
)

// Marshal encodes a parsed ZON value as typed JSON.
func Marshal(v zon.Value) ([]byte, error) {
	n, err := encode(v)
	if err != nil {
		return nil, err
	}
	return json.Marshal(n)
}

// MarshalField encodes one named object entry in zon2json's typed JSON format.
func MarshalField(name string, v zon.Value) ([]byte, error) {
	encoded, err := encode(v)
	if err != nil {
		return nil, err
	}
	return json.Marshal(field{Name: byteText(name), Value: encoded})
}

type node struct {
	Kind  zon.Kind `json:"kind"`
	Value any      `json:"value"`
}

type field struct {
	Name  any  `json:"name"`
	Value node `json:"value"`
}

type base64Bytes struct {
	Base64 []byte `json:"base64"`
}

// encoding/json replaces invalid UTF-8 in strings. Use its base64 encoding
// for byte slices when representing those values or field names.
func byteText(s string) any {
	if utf8.ValidString(s) {
		return s
	}
	return base64Bytes{Base64: []byte(s)}
}

func encode(v zon.Value) (node, error) {
	n := node{Kind: v.Kind}
	switch v.Kind {
	case zon.Null, zon.Empty:
	case zon.Boolean:
		n.Value = v.Bool
	case zon.Integer:
		if v.Int == nil {
			return node{}, fmt.Errorf("astjson: nil integer value")
		}
		n.Value = v.Int.String()
	case zon.Float:
		n.Value = v.Text
	case zon.Character:
		n.Value = int(v.Char)
	case zon.String, zon.Enum:
		n.Value = byteText(v.Text)
	case zon.Array:
		items := make([]node, len(v.Elements))
		for i, item := range v.Elements {
			encoded, err := encode(item)
			if err != nil {
				return node{}, err
			}
			items[i] = encoded
		}
		n.Value = items
	case zon.Object:
		fields := make([]field, len(v.Fields))
		for i, f := range v.Fields {
			encoded, err := encode(f.Value)
			if err != nil {
				return node{}, err
			}
			fields[i] = field{Name: byteText(f.Name), Value: encoded}
		}
		n.Value = fields
	default:
		return node{}, fmt.Errorf("astjson: unsupported value kind %q", v.Kind)
	}
	return n, nil
}
