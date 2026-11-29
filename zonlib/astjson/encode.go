// Package astjson converts between ZON values and the typed JSON emitted by zon2json.
package astjson

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"

	zon "github.com/IvanIsCoding/zon2json-go/zonlib"
)

// Marshal encodes a parsed ZON value as typed JSON.
func Marshal(v zon.Value) ([]byte, error) { return json.Marshal(encode(v)) }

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

func encode(v zon.Value) node {
	n := node{Kind: v.Kind}
	switch v.Kind {
	case zon.Null, zon.Empty:
	case zon.Boolean:
		n.Value = v.Bool
	case zon.Integer:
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
			items[i] = encode(item)
		}
		n.Value = items
	case zon.Object:
		fields := make([]field, len(v.Fields))
		for i, f := range v.Fields {
			fields[i] = field{Name: byteText(f.Name), Value: encode(f.Value)}
		}
		n.Value = fields
	default:
		panic(fmt.Sprintf("zon2json: unsupported value kind %q", v.Kind))
	}
	return n
}
