package astjson

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
	"github.com/itchyny/gojq"
)

// Query is a compiled read-only selection over zon2json's typed node tree.
type Query struct {
	steps []selection
}

type operation int

const (
	fieldLookup operation = iota
	elementLookup
	iterate
	keysSorted
	keysUnsorted
	toEntries
	decodeBase64
	encodeHex
	collect
	buildObject
	literal
	hasKey
	selectInput
	compareValues
)

type objectField struct {
	name  string
	query *Query
}

type selection struct {
	op         operation
	optional   bool
	name       string
	index      uint64
	sub        *Query
	value      node
	comparison gojq.Operator
	left       *Query
	fields     []objectField
}

// CompileQuery accepts identity, static field and array access, iteration,
// array/object construction ([...], {...}), keys, keys_unsorted, to_entries,
// has, select, scalar comparisons, base64decode, hex, optional suffixes (?), and pipes.
func CompileQuery(filter string) (*Query, error) {
	ast, err := gojq.Parse(filter)
	if err != nil {
		return nil, fmt.Errorf("invalid filter syntax: %w", err)
	}
	q := new(Query)
	if err := q.compile(ast); err != nil {
		return nil, err
	}
	return q, nil
}

func hasDeclarations(ast *gojq.Query) bool {
	return ast.Meta != nil || len(ast.Imports) != 0 || len(ast.FuncDefs) != 0 || len(ast.Patterns) != 0
}

func (q *Query) compile(ast *gojq.Query) error {
	if hasDeclarations(ast) {
		return errors.New("unsupported filter: declarations and bindings")
	}
	t := ast.Term
	if t == nil {
		switch ast.Op {
		case gojq.OpEq, gojq.OpNe, gojq.OpLt, gojq.OpLe, gojq.OpGt, gojq.OpGe:
			left, right := new(Query), new(Query)
			if err := left.compile(ast.Left); err != nil {
				return err
			}
			if err := right.compile(ast.Right); err != nil {
				return err
			}
			q.steps = append(q.steps, selection{op: compareValues, comparison: ast.Op, left: left, sub: right})
			return nil
		}
		if ast.Op != gojq.OpPipe || ast.Left == nil || ast.Right == nil {
			return fmt.Errorf("unsupported filter: %s", ast)
		}
		if err := q.compile(ast.Left); err != nil {
			return err
		}
		return q.compile(ast.Right)
	}
	termStart := len(q.steps)
	switch t.Type {
	case gojq.TermTypeIdentity:
	case gojq.TermTypeString, gojq.TermTypeNumber, gojq.TermTypeUnary, gojq.TermTypeTrue, gojq.TermTypeFalse, gojq.TermTypeNull:
		v, err := scalarLiteral(t)
		if err != nil {
			return err
		}
		q.steps = append(q.steps, selection{op: literal, value: v})
	case gojq.TermTypeIndex:
		if err := q.addIndex(t.Index); err != nil {
			return err
		}
	case gojq.TermTypeArray:
		var sub *Query
		if t.Array.Query != nil {
			sub = new(Query)
			if err := sub.compile(t.Array.Query); err != nil {
				return err
			}
		}
		q.steps = append(q.steps, selection{op: collect, sub: sub})
	case gojq.TermTypeObject:
		if err := q.addObject(t.Object); err != nil {
			return err
		}
	case gojq.TermTypeFunc:
		if t.Func.Name == "has" || t.Func.Name == "select" {
			if len(t.Func.Args) != 1 {
				return fmt.Errorf("%s requires one argument", t.Func.Name)
			}
			arg := new(Query)
			if err := arg.compile(t.Func.Args[0]); err != nil {
				return err
			}
			op := hasKey
			if t.Func.Name == "select" {
				op = selectInput
			}
			q.steps = append(q.steps, selection{op: op, sub: arg})
			break
		}
		if len(t.Func.Args) != 0 {
			return fmt.Errorf("unsupported filter: %s", t)
		}
		switch t.Func.Name {
		case "keys":
			q.steps = append(q.steps, selection{op: keysSorted})
		case "keys_unsorted":
			q.steps = append(q.steps, selection{op: keysUnsorted})
		case "base64decode":
			q.steps = append(q.steps, selection{op: decodeBase64})
		case "hex":
			q.steps = append(q.steps, selection{op: encodeHex})
		case "to_entries":
			q.steps = append(q.steps, selection{op: toEntries})
		default:
			return fmt.Errorf("unsupported filter: %s", t)
		}
	default:
		return fmt.Errorf("unsupported filter: %s", t)
	}
	for _, suffix := range t.SuffixList {
		switch {
		case suffix.Optional:
			// Identity emits no step. Its suffix must not affect the previous pipe.
			if len(q.steps) > termStart {
				q.steps[len(q.steps)-1].optional = true
			}
		case suffix.Iter:
			q.steps = append(q.steps, selection{op: iterate})
		case suffix.Index != nil:
			if err := q.addIndex(suffix.Index); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported filter suffix: %s", suffix)
		}
	}
	return nil
}

func (q *Query) addIndex(idx *gojq.Index) error {
	step := selection{op: fieldLookup}
	switch {
	case idx.Name != "":
		step.name = idx.Name
	case idx.Str != nil && idx.Str.Queries == nil:
		step.name = idx.Str.Str
	case !idx.IsSlice && idx.Start != nil && !hasDeclarations(idx.Start) && idx.Start.Term != nil && len(idx.Start.Term.SuffixList) == 0:
		t := idx.Start.Term
		switch {
		case t.Type == gojq.TermTypeString && t.Str.Queries == nil:
			step.name = t.Str.Str
		case t.Type == gojq.TermTypeNumber && t.Number != "" && strings.Trim(t.Number, "0123456789") == "":
			// ParseUint saturates on overflow. Such an index misses every Go slice.
			step.op = elementLookup
			step.index, _ = strconv.ParseUint(t.Number, 10, 64)
		default:
			return fmt.Errorf("unsupported filter index: %s", idx)
		}
	default:
		return fmt.Errorf("unsupported filter index: %s", idx)
	}
	q.steps = append(q.steps, step)
	return nil
}

func (q *Query) addObject(obj *gojq.Object) error {
	seen := make(map[string]bool, len(obj.KeyVals))
	fields := make([]objectField, 0, len(obj.KeyVals))
	for _, kv := range obj.KeyVals {
		var name string
		switch {
		case kv.Key != "" && !strings.HasPrefix(kv.Key, "$"):
			name = kv.Key
		case kv.KeyString != nil && kv.KeyString.Queries == nil:
			name = kv.KeyString.Str
		default:
			return fmt.Errorf("unsupported filter object key: %s", kv)
		}
		if !validName(name) || seen[name] {
			return fmt.Errorf("invalid or duplicate object key %q", name)
		}
		seen[name] = true
		sub := &Query{steps: []selection{{op: fieldLookup, name: name}}}
		if kv.Val != nil {
			sub = new(Query)
			if err := sub.compile(kv.Val); err != nil {
				return err
			}
		}
		fields = append(fields, objectField{name: name, query: sub})
	}
	q.steps = append(q.steps, selection{op: buildObject, fields: fields})
	return nil
}

// Select returns one complete typed AST JSON document per match in source order.
// A failed selection returns no results, including when an earlier item matched.
func (q *Query) Select(v zon.Value) ([]json.RawMessage, error) {
	root, err := encode(v)
	if err != nil {
		return nil, err
	}
	current, err := q.eval(root)
	if err != nil {
		return nil, err
	}
	out := make([]json.RawMessage, len(current))
	for i, n := range current {
		data, err := json.Marshal(n)
		if err != nil {
			return nil, err
		}
		out[i] = data
	}
	return out, nil
}

func (q *Query) eval(root node) ([]node, error) {
	current := []node{root}
	for _, step := range q.steps {
		var next []node
		for _, n := range current {
			result, err := step.apply(n, next)
			if err != nil {
				if step.optional {
					continue
				}
				return nil, err
			}
			next = result
		}
		current = next
	}
	return current, nil
}

func (s selection) apply(n node, out []node) ([]node, error) {
	missing := node{Kind: zon.Null}
	switch s.op {
	case literal:
		return append(out, s.value), nil
	case compareValues:
		return s.compare(n, out)
	case hasKey, selectInput:
		args, err := s.sub.eval(n)
		if err != nil {
			return nil, err
		}
		for _, arg := range args {
			if s.op == selectInput {
				if arg.Kind != zon.Null && !(arg.Kind == zon.Boolean && !arg.Value.(bool)) {
					out = append(out, n)
				}
			} else {
				found, err := has(n, arg)
				if err != nil {
					return nil, err
				}
				out = append(out, node{Kind: zon.Boolean, Value: found})
			}
		}
		return out, nil
	case fieldLookup:
		switch n.Kind {
		case zon.Object:
			for _, f := range n.Value.([]field) {
				// A literal jq string can only match a UTF-8 name. The
				// codec represents every such name as a plain string.
				if name, ok := f.Name.(string); ok && name == s.name {
					return append(out, f.Value), nil
				}
			}
		case zon.Empty, zon.Null:
		default:
			return nil, fmt.Errorf("cannot read field %q from %s", s.name, n.Kind)
		}
	case elementLookup:
		switch n.Kind {
		case zon.Array:
			items := n.Value.([]node)
			if s.index < uint64(len(items)) {
				return append(out, items[s.index]), nil
			}
		case zon.Empty, zon.Null:
		default:
			return nil, fmt.Errorf("cannot read index %d from %s", s.index, n.Kind)
		}
	case iterate:
		switch n.Kind {
		case zon.Array:
			return append(out, n.Value.([]node)...), nil
		case zon.Object:
			for _, f := range n.Value.([]field) {
				out = append(out, f.Value)
			}
			return out, nil
		case zon.Empty:
			return out, nil
		default:
			return nil, fmt.Errorf("cannot iterate over %s", n.Kind)
		}
	case keysSorted, keysUnsorted:
		switch n.Kind {
		case zon.Empty:
			return append(out, node{Kind: zon.Empty}), nil
		case zon.Array:
			elems := n.Value.([]node)
			items := make([]node, len(elems))
			for i := range elems {
				items[i] = node{Kind: zon.Integer, Value: strconv.Itoa(i)}
			}
			return append(out, node{Kind: zon.Array, Value: items}), nil
		case zon.Object:
			fields := n.Value.([]field)
			items := make([]node, len(fields))
			for i, f := range fields {
				items[i] = node{Kind: zon.String, Value: f.Name}
			}
			if s.op == keysSorted {
				slices.SortFunc(items, func(a, b node) int {
					return strings.Compare(nodeBytes(a.Value), nodeBytes(b.Value))
				})
			}
			return append(out, node{Kind: zon.Array, Value: items}), nil
		default:
			return nil, fmt.Errorf("cannot get keys of %s", n.Kind)
		}
	case decodeBase64:
		if n.Kind != zon.String {
			return nil, fmt.Errorf("base64decode requires a string, got %s", n.Kind)
		}
		input := nodeBytes(n.Value)
		enc := base64.StdEncoding
		if strings.ContainsAny(input, "-_") {
			enc = base64.URLEncoding
		}
		if !strings.Contains(input, "=") {
			enc = enc.WithPadding(base64.NoPadding)
		}
		decoded, err := enc.DecodeString(input)
		if err != nil {
			return nil, fmt.Errorf("base64decode: %w", err)
		}
		return append(out, node{Kind: zon.String, Value: byteText(string(decoded))}), nil
	case encodeHex:
		if n.Kind != zon.String {
			return nil, fmt.Errorf("hex requires a string, got %s", n.Kind)
		}
		return append(out, node{Kind: zon.String, Value: hex.EncodeToString([]byte(nodeBytes(n.Value)))}), nil
	case toEntries:
		switch n.Kind {
		case zon.Empty:
			return append(out, node{Kind: zon.Empty}), nil
		case zon.Array:
			elems := n.Value.([]node)
			items := make([]node, len(elems))
			for i, elem := range elems {
				items[i] = node{
					Kind: zon.Object,
					Value: []field{
						{Name: "key", Value: node{Kind: zon.Integer, Value: strconv.Itoa(i)}},
						{Name: "value", Value: elem},
					},
				}
			}
			return append(out, node{Kind: zon.Array, Value: items}), nil
		case zon.Object:
			fields := n.Value.([]field)
			items := make([]node, len(fields))
			for i, f := range fields {
				items[i] = node{
					Kind: zon.Object,
					Value: []field{
						{Name: "key", Value: node{Kind: zon.String, Value: f.Name}},
						{Name: "value", Value: f.Value},
					},
				}
			}
			return append(out, node{Kind: zon.Array, Value: items}), nil
		default:
			return nil, fmt.Errorf("cannot convert %s to entries", n.Kind)
		}
	case collect:
		if s.sub == nil {
			return append(out, node{Kind: zon.Empty}), nil
		}
		items, err := s.sub.eval(n)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 {
			return append(out, node{Kind: zon.Empty}), nil
		}
		return append(out, node{Kind: zon.Array, Value: items}), nil
	case buildObject:
		if len(s.fields) == 0 {
			return append(out, node{Kind: zon.Empty}), nil
		}
		fields := make([]field, len(s.fields))
		for i, f := range s.fields {
			vals, err := f.query.eval(n)
			if err != nil {
				return nil, err
			}
			if len(vals) != 1 {
				return nil, fmt.Errorf("object field %q produced %d values (expected 1)", f.name, len(vals))
			}
			fields[i] = field{Name: f.name, Value: vals[0]}
		}
		return append(out, node{Kind: zon.Object, Value: fields}), nil
	}
	return append(out, missing), nil
}

func nodeBytes(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return string(v.(base64Bytes).Base64)
}
