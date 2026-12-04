package astjson

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"math"
	"slices"
	"strconv"
	"strings"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
	"github.com/itchyny/gojq"
)

// Query is a compiled read-only selection over zon2json's typed node tree.
type Query struct {
	run filter
}

type filter func(node) iter.Seq2[node, error]

type objectField struct {
	name string
	run  filter
}

// CompileQuery accepts identity, static field and array access, iteration,
// array/object construction ([...], {...}), keys, keys_unsorted, to_entries,
// has, select, scalar comparisons, base64decode, hex, optional suffixes (?), pipes, grouping, comma,
// crc32, u32le, unsigned 64-bit shifts and bitwise OR, byte slices, split with a literal separator, and the boolean filters and, or, and not.
func CompileQuery(src string) (*Query, error) {
	ast, err := gojq.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("invalid filter syntax: %w", err)
	}
	fn, err := compile(ast)
	if err != nil {
		return nil, err
	}
	return &Query{run: fn}, nil
}

// Select returns one complete typed AST JSON document per match in source order.
// A failed selection returns no results, including when an earlier item matched.
func (q *Query) Select(v zon.Value) ([]json.RawMessage, error) {
	root, err := encode(v)
	if err != nil {
		return nil, err
	}
	current, err := evalAll(q.run, root)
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

func evalAll(fn filter, n node) ([]node, error) {
	var out []node
	for item, err := range fn(n) {
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func single(fn func(node) (node, error)) filter {
	return func(n node) iter.Seq2[node, error] {
		return func(yield func(node, error) bool) {
			v, err := fn(n)
			yield(v, err)
		}
	}
}

func many(fn func(node) ([]node, error)) filter {
	return func(n node) iter.Seq2[node, error] {
		return func(yield func(node, error) bool) {
			items, err := fn(n)
			if err != nil {
				yield(node{}, err)
				return
			}
			for _, item := range items {
				if !yield(item, nil) {
					return
				}
			}
		}
	}
}

// Send each result through right before advancing left so a grouped optional
// filter retains results emitted before an error.
func pipe(left, right filter) filter {
	if left == nil {
		return right
	}
	return func(n node) iter.Seq2[node, error] {
		return func(yield func(node, error) bool) {
			for v, err := range left(n) {
				if err != nil {
					yield(node{}, err)
					return
				}
				for out, err := range right(v) {
					if !yield(out, err) || err != nil {
						return
					}
				}
			}
		}
	}
}

func optional(fn filter) filter {
	return func(n node) iter.Seq2[node, error] {
		return func(yield func(node, error) bool) {
			for v, err := range fn(n) {
				if err != nil || !yield(v, nil) {
					return
				}
			}
		}
	}
}

func comma(left, right filter) filter {
	return func(n node) iter.Seq2[node, error] {
		return func(yield func(node, error) bool) {
			for _, branch := range []filter{left, right} {
				for item, err := range branch(n) {
					if !yield(item, err) || err != nil {
						return
					}
				}
			}
		}
	}
}

func hasDeclarations(ast *gojq.Query) bool {
	return ast.Meta != nil || len(ast.Imports) != 0 || len(ast.FuncDefs) != 0 || len(ast.Patterns) != 0
}

func compile(ast *gojq.Query) (filter, error) {
	if hasDeclarations(ast) {
		return nil, errors.New("unsupported filter: declarations and bindings")
	}
	if ast.Term == nil {
		if ast.Left == nil || ast.Right == nil {
			return nil, fmt.Errorf("unsupported filter: %s", ast)
		}
		left, err := compile(ast.Left)
		if err != nil {
			return nil, err
		}
		right, err := compile(ast.Right)
		if err != nil {
			return nil, err
		}
		switch ast.Op {
		case gojq.OpPipe:
			return pipe(left, right), nil
		case gojq.OpComma:
			return comma(left, right), nil
		case gojq.OpAnd, gojq.OpOr:
			return logic(ast.Op, left, right), nil
		case gojq.OpEq, gojq.OpNe, gojq.OpLt, gojq.OpLe, gojq.OpGt, gojq.OpGe:
			return compare(ast.Op, left, right), nil
		default:
			return nil, fmt.Errorf("unsupported filter: %s", ast)
		}
	}
	cur, err := compileTerm(ast.Term)
	if err != nil {
		return nil, err
	}
	var prev filter
	for _, suffix := range ast.Term.SuffixList {
		switch {
		case suffix.Optional:
			cur = optional(cur)
		case suffix.Iter:
			prev, cur = pipe(prev, cur), many(iterate)
		case suffix.Index != nil:
			next, err := compileIndex(suffix.Index)
			if err != nil {
				return nil, err
			}
			prev, cur = pipe(prev, cur), next
		default:
			return nil, fmt.Errorf("unsupported filter suffix: %s", suffix)
		}
	}
	return pipe(prev, cur), nil
}

func compileTerm(t *gojq.Term) (filter, error) {
	switch t.Type {
	case gojq.TermTypeIdentity:
		return identity, nil
	case gojq.TermTypeString, gojq.TermTypeNumber, gojq.TermTypeUnary, gojq.TermTypeTrue, gojq.TermTypeFalse, gojq.TermTypeNull:
		v, err := scalarLiteral(t)
		if err != nil {
			return nil, err
		}
		return single(func(node) (node, error) { return v, nil }), nil
	case gojq.TermTypeQuery:
		return compile(t.Query)
	case gojq.TermTypeIndex:
		return compileIndex(t.Index)
	case gojq.TermTypeArray:
		if t.Array.Query == nil {
			return single(func(node) (node, error) { return node{Kind: zon.Empty}, nil }), nil
		}
		sub, err := compile(t.Array.Query)
		if err != nil {
			return nil, err
		}
		return collectFilter(sub), nil
	case gojq.TermTypeObject:
		return compileObject(t.Object)
	case gojq.TermTypeFunc:
		return compileFunc(t)
	default:
		return nil, fmt.Errorf("unsupported filter: %s", t)
	}
}

func compileFunc(t *gojq.Term) (filter, error) {
	switch t.Func.Name {
	case "shl", "shr":
		if len(t.Func.Args) != 1 {
			return nil, fmt.Errorf("%s requires one shift count", t.Func.Name)
		}
		count, err := compile(t.Func.Args[0])
		if err != nil {
			return nil, err
		}
		return binaryFilter(identity, count, bitOperation(t.Func.Name)), nil
	case "bit_or":
		if len(t.Func.Args) != 2 {
			return nil, errors.New("bit_or requires two arguments")
		}
		left, err := compile(t.Func.Args[0])
		if err != nil {
			return nil, err
		}
		right, err := compile(t.Func.Args[1])
		if err != nil {
			return nil, err
		}
		return binaryFilter(left, right, bitOperation(t.Func.Name)), nil
	case "split":
		if len(t.Func.Args) != 1 {
			return nil, errors.New("split requires one literal string separator")
		}
		arg := t.Func.Args[0]
		term := arg.Term
		if hasDeclarations(arg) || term == nil || term.Type != gojq.TermTypeString || term.Str.Queries != nil || len(term.SuffixList) != 0 {
			return nil, errors.New("split requires one literal string separator")
		}
		return splitFilter(term.Str.Str), nil
	case "has", "select":
		if len(t.Func.Args) != 1 {
			return nil, fmt.Errorf("%s requires one argument", t.Func.Name)
		}
		arg, err := compile(t.Func.Args[0])
		if err != nil {
			return nil, err
		}
		return argFilter(t.Func.Name == "has", arg), nil
	}
	if len(t.Func.Args) == 0 {
		if fn, ok := builtins[t.Func.Name]; ok {
			return fn, nil
		}
	}
	return nil, fmt.Errorf("unsupported filter: %s", t)
}

var identity = single(func(n node) (node, error) { return n, nil })

var builtins = map[string]filter{
	"not":           single(func(n node) (node, error) { return node{Kind: zon.Boolean, Value: !n.truthy()}, nil }),
	"keys":          single(func(n node) (node, error) { return keys(n, true) }),
	"keys_unsorted": single(func(n node) (node, error) { return keys(n, false) }),
	"base64decode":  single(decodeBase64),
	"hex":           single(encodeHex),
	"crc32":         single(checksumIEEE),
	"u32le":         single(readU32LE),
	"to_entries":    single(toEntries),
}

func compileIndex(idx *gojq.Index) (filter, error) {
	switch {
	case idx.Name != "":
		return fieldLookup(idx.Name), nil
	case idx.Str != nil && idx.Str.Queries == nil:
		return fieldLookup(idx.Str.Str), nil
	case idx.IsSlice:
		start, err := sliceBound(idx.Start, 0)
		if err != nil {
			return nil, err
		}
		end, err := sliceBound(idx.End, math.MaxInt)
		if err != nil {
			return nil, err
		}
		return sliceFilter(start, end), nil
	case idx.Start != nil && !hasDeclarations(idx.Start) && idx.Start.Term != nil && len(idx.Start.Term.SuffixList) == 0:
		t := idx.Start.Term
		switch {
		case t.Type == gojq.TermTypeString && t.Str.Queries == nil:
			return fieldLookup(t.Str.Str), nil
		case t.Type == gojq.TermTypeNumber && t.Number != "" && strings.Trim(t.Number, "0123456789") == "":
			// ParseUint saturates on overflow. Such an index misses every Go slice.
			index, _ := strconv.ParseUint(t.Number, 10, 64)
			return elementLookup(index), nil
		}
	}
	return nil, fmt.Errorf("unsupported filter index: %s", idx)
}

// A bound outside the native int range clamps to the edge of every Go string.
func sliceBound(q *gojq.Query, fallback int) (int, error) {
	if q == nil {
		return fallback, nil
	}
	text := q.String()
	digits := strings.TrimPrefix(text, "-")
	if digits == "" || strings.Trim(digits, "0123456789") != "" {
		return 0, fmt.Errorf("unsupported filter: expected an integer literal for slice bound %s", q)
	}
	value, _ := strconv.Atoi(text) // A range error returns the saturated bound.
	return value, nil
}

func byteOffset(bound, length int) int {
	if bound < 0 {
		bound += length
	}
	return min(max(bound, 0), length)
}

func compileObject(obj *gojq.Object) (filter, error) {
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
			return nil, fmt.Errorf("unsupported filter object key: %s", kv)
		}
		if !zon.ValidName(name) || seen[name] {
			return nil, fmt.Errorf("invalid or duplicate object key %q", name)
		}
		seen[name] = true
		sub := fieldLookup(name)
		if kv.Val != nil {
			var err error
			sub, err = compile(kv.Val)
			if err != nil {
				return nil, err
			}
		}
		fields = append(fields, objectField{name: name, run: sub})
	}
	return buildObject(fields), nil
}

func (n node) truthy() bool {
	return n.Kind != zon.Null && (n.Kind != zon.Boolean || n.Value.(bool))
}

func fieldLookup(name string) filter {
	return single(func(n node) (node, error) {
		switch n.Kind {
		case zon.Object:
			for _, f := range n.Value.([]field) {
				// A literal jq string can only match a UTF-8 name. The
				// codec represents every such name as a plain string.
				if s, ok := f.Name.(string); ok && s == name {
					return f.Value, nil
				}
			}
		case zon.Empty, zon.Null:
		default:
			return node{}, fmt.Errorf("cannot read field %q from %s", name, n.Kind)
		}
		return node{Kind: zon.Null}, nil
	})
}

func elementLookup(index uint64) filter {
	return single(func(n node) (node, error) {
		switch n.Kind {
		case zon.Array:
			items := n.Value.([]node)
			if index < uint64(len(items)) {
				return items[index], nil
			}
		case zon.Empty, zon.Null:
		default:
			return node{}, fmt.Errorf("cannot read index %d from %s", index, n.Kind)
		}
		return node{Kind: zon.Null}, nil
	})
}

func iterate(n node) ([]node, error) {
	switch n.Kind {
	case zon.Array:
		return n.Value.([]node), nil
	case zon.Object:
		fields := n.Value.([]field)
		out := make([]node, len(fields))
		for i, f := range fields {
			out[i] = f.Value
		}
		return out, nil
	case zon.Empty:
		return nil, nil
	default:
		return nil, fmt.Errorf("cannot iterate over %s", n.Kind)
	}
}

func keys(n node, sorted bool) (node, error) {
	switch n.Kind {
	case zon.Empty:
		return node{Kind: zon.Empty}, nil
	case zon.Array:
		items := make([]node, len(n.Value.([]node)))
		for i := range items {
			items[i] = node{Kind: zon.Integer, Value: strconv.Itoa(i)}
		}
		return node{Kind: zon.Array, Value: items}, nil
	case zon.Object:
		fields := n.Value.([]field)
		items := make([]node, len(fields))
		for i, f := range fields {
			items[i] = node{Kind: zon.String, Value: f.Name}
		}
		if sorted {
			slices.SortFunc(items, func(a, b node) int {
				return strings.Compare(nodeBytes(a.Value), nodeBytes(b.Value))
			})
		}
		return node{Kind: zon.Array, Value: items}, nil
	default:
		return node{}, fmt.Errorf("cannot get keys of %s", n.Kind)
	}
}

func sliceFilter(startBound, endBound int) filter {
	return single(func(n node) (node, error) {
		if n.Kind != zon.String {
			return node{}, fmt.Errorf("cannot slice %s as a string", n.Kind)
		}
		text := nodeBytes(n.Value)
		start := byteOffset(startBound, len(text))
		end := max(start, byteOffset(endBound, len(text)))
		return node{Kind: zon.String, Value: byteText(text[start:end])}, nil
	})
}

func splitFilter(sep string) filter {
	return single(func(n node) (node, error) {
		if n.Kind != zon.String {
			return node{}, fmt.Errorf("split requires a string, got %s", n.Kind)
		}
		text := nodeBytes(n.Value)
		if text == "" {
			return node{Kind: zon.Empty}, nil
		}
		parts := strings.Split(text, sep)
		items := make([]node, len(parts))
		for i, part := range parts {
			items[i] = node{Kind: zon.String, Value: byteText(part)}
		}
		return node{Kind: zon.Array, Value: items}, nil
	})
}

func decodeBase64(n node) (node, error) {
	if n.Kind != zon.String {
		return node{}, fmt.Errorf("base64decode requires a string, got %s", n.Kind)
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
		return node{}, fmt.Errorf("base64decode: %w", err)
	}
	return node{Kind: zon.String, Value: byteText(string(decoded))}, nil
}

func encodeHex(n node) (node, error) {
	if n.Kind != zon.String {
		return node{}, fmt.Errorf("hex requires a string, got %s", n.Kind)
	}
	return node{Kind: zon.String, Value: hex.EncodeToString([]byte(nodeBytes(n.Value)))}, nil
}

func toEntries(n node) (node, error) {
	entry := func(key, val node) node {
		return node{Kind: zon.Object, Value: []field{{Name: "key", Value: key}, {Name: "value", Value: val}}}
	}
	switch n.Kind {
	case zon.Empty:
		return node{Kind: zon.Empty}, nil
	case zon.Array:
		elems := n.Value.([]node)
		items := make([]node, len(elems))
		for i, elem := range elems {
			items[i] = entry(node{Kind: zon.Integer, Value: strconv.Itoa(i)}, elem)
		}
		return node{Kind: zon.Array, Value: items}, nil
	case zon.Object:
		fields := n.Value.([]field)
		items := make([]node, len(fields))
		for i, f := range fields {
			items[i] = entry(node{Kind: zon.String, Value: f.Name}, f.Value)
		}
		return node{Kind: zon.Array, Value: items}, nil
	default:
		return node{}, fmt.Errorf("cannot convert %s to entries", n.Kind)
	}
}

func collectFilter(sub filter) filter {
	return single(func(n node) (node, error) {
		items, err := evalAll(sub, n)
		if err != nil {
			return node{}, err
		}
		if len(items) == 0 {
			return node{Kind: zon.Empty}, nil
		}
		return node{Kind: zon.Array, Value: items}, nil
	})
}

func buildObject(spec []objectField) filter {
	return single(func(n node) (node, error) {
		if len(spec) == 0 {
			return node{Kind: zon.Empty}, nil
		}
		fields := make([]field, len(spec))
		for i, f := range spec {
			vals, err := evalAll(f.run, n)
			if err != nil {
				return node{}, err
			}
			if len(vals) != 1 {
				return node{}, fmt.Errorf("object field %q produced %d values (expected 1)", f.name, len(vals))
			}
			fields[i] = field{Name: f.name, Value: vals[0]}
		}
		return node{Kind: zon.Object, Value: fields}, nil
	})
}

func argFilter(isHas bool, arg filter) filter {
	return func(n node) iter.Seq2[node, error] {
		return func(yield func(node, error) bool) {
			for a, err := range arg(n) {
				if err != nil {
					yield(node{}, err)
					return
				}
				value := n
				if isHas {
					found, err := has(n, a)
					if err != nil {
						yield(node{}, err)
						return
					}
					value = node{Kind: zon.Boolean, Value: found}
				} else if !a.truthy() {
					continue
				}
				if !yield(value, nil) {
					return
				}
			}
		}
	}
}

func nodeBytes(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return string(v.(base64Bytes).Base64)
}
