package astjson

import (
	"encoding/json"
	"fmt"
	"iter"
	"math/big"
	"strconv"
	"strings"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
	"github.com/itchyny/gojq"
)

func scalarLiteral(t *gojq.Term) (node, error) {
	var number string
	switch t.Type {
	case gojq.TermTypeNull:
		return node{Kind: zon.Null}, nil
	case gojq.TermTypeTrue, gojq.TermTypeFalse:
		return node{Kind: zon.Boolean, Value: t.Type == gojq.TermTypeTrue}, nil
	case gojq.TermTypeString:
		if t.Str.Queries != nil {
			return node{}, fmt.Errorf("unsupported filter: interpolated string")
		}
		return node{Kind: zon.String, Value: t.Str.Str}, nil
	case gojq.TermTypeNumber:
		number = t.Number
	case gojq.TermTypeUnary:
		inner := t.Unary.Term
		if inner.Type != gojq.TermTypeNumber || len(inner.SuffixList) != 0 {
			return node{}, fmt.Errorf("unsupported filter: %s", t)
		}
		number = t.Unary.Op.String() + inner.Number
	}
	if i, ok := new(big.Int).SetString(number, 10); ok {
		return node{Kind: zon.Integer, Value: i.String()}, nil
	}
	// Scientific notation is valid ZON even for jq spellings such as .5.
	f, ok := gojq.ToFloat64(json.Number(number))
	if !ok {
		return node{}, fmt.Errorf("invalid numeric literal %q", number)
	}
	text := strings.NewReplacer("+Inf", "inf", "-Inf", "-inf").Replace(strconv.FormatFloat(f, 'e', -1, 64))
	return node{Kind: zon.Float, Value: text}, nil
}

func has(n, key node) (bool, error) {
	switch n.Kind {
	case zon.Null:
		return false, nil
	case zon.Empty:
		if key.Kind == zon.String || key.Kind == zon.Integer || key.Kind == zon.Float {
			return false, nil
		}
	case zon.Object:
		if key.Kind == zon.String {
			name := nodeBytes(key.Value)
			for _, f := range n.Value.([]field) {
				if nodeBytes(f.Name) == name {
					return true, nil
				}
			}
			return false, nil
		}
	case zon.Array:
		if key.Kind == zon.Integer || key.Kind == zon.Float {
			index, _ := gojq.ToInt(comparisonValue(key))
			return index >= 0 && index < len(n.Value.([]node)), nil
		}
	}
	return false, fmt.Errorf("cannot apply has to %s with %s key", n.Kind, key.Kind)
}

// Convert only comparison operands. A successful select emits the original ZON node.
func comparisonValue(n node) any {
	switch n.Kind {
	case zon.Integer:
		return json.Number(n.Value.(string))
	case zon.Float:
		s := n.Value.(string)
		if strings.HasPrefix(strings.TrimPrefix(s, "-"), "0x") && !strings.ContainsAny(s, "pP") {
			s += "p0"
		}
		v, _ := strconv.ParseFloat(s, 64)
		return v
	case zon.String, zon.Enum:
		return nodeBytes(n.Value)
	case zon.Empty:
		return []any{}
	case zon.Array:
		elems := n.Value.([]node)
		values := make([]any, len(elems))
		for i, elem := range elems {
			values[i] = comparisonValue(elem)
		}
		return values
	case zon.Object:
		fields := n.Value.([]field)
		values := make(map[string]any, len(fields))
		for _, f := range fields {
			values[nodeBytes(f.Name)] = comparisonValue(f.Value)
		}
		return values
	default:
		return n.Value
	}
}

func logic(op gojq.Operator, left, right filter) filter {
	return func(n node) iter.Seq2[node, error] {
		return func(yield func(node, error) bool) {
			for l, err := range left(n) {
				if err != nil {
					yield(node{}, err)
					return
				}
				value := l.truthy()
				if (op == gojq.OpAnd && !value) || (op == gojq.OpOr && value) {
					if !yield(node{Kind: zon.Boolean, Value: value}, nil) {
						return
					}
					continue
				}
				for r, err := range right(n) {
					if err != nil {
						yield(node{}, err)
						return
					}
					if !yield(node{Kind: zon.Boolean, Value: r.truthy()}, nil) {
						return
					}
				}
			}
		}
	}
}

func compare(op gojq.Operator, left, right filter) filter {
	return binaryFilter(left, right, func(l, r node) (node, error) {
		c := gojq.Compare(comparisonValue(l), comparisonValue(r))
		match := (op == gojq.OpEq && c == 0) ||
			(op == gojq.OpNe && c != 0) ||
			(op == gojq.OpLt && c < 0) ||
			(op == gojq.OpLe && c <= 0) ||
			(op == gojq.OpGt && c > 0) ||
			(op == gojq.OpGe && c >= 0)
		return node{Kind: zon.Boolean, Value: match}, nil
	})
}

func binaryFilter(left, right filter, apply func(node, node) (node, error)) filter {
	return func(n node) iter.Seq2[node, error] {
		return func(yield func(node, error) bool) {
			for r, err := range right(n) {
				if err != nil {
					yield(node{}, err)
					return
				}
				for l, err := range left(n) {
					if err != nil {
						yield(node{}, err)
						return
					}
					result, err := apply(l, r)
					if !yield(result, err) || err != nil {
						return
					}
				}
			}
		}
	}
}
