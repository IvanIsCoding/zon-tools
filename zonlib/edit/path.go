package edit

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
)

type step struct {
	name  string
	index int
}

var segment = regexp.MustCompile(`^(?:\.([A-Za-z_][A-Za-z_0-9]*|@"(?:[^"\\]|\\.)*")|\[([0-9]+)\])`)

func parsePath(path string) ([]step, error) {
	var steps []step
	for path != "" {
		m := segment.FindStringSubmatch(path)
		if m == nil {
			return nil, fmt.Errorf("invalid path near %q", path)
		}
		var s step
		if strings.HasPrefix(m[0], ".") {
			v, err := zon.Parse([]byte(m[0]))
			if err != nil {
				return nil, err
			}
			s.name = v.Text
		} else {
			i, err := strconv.Atoi(m[2])
			if err != nil {
				return nil, err
			}
			s.index = i
		}
		steps = append(steps, s)
		path = path[len(m[0]):]
	}
	if len(steps) == 0 {
		return nil, errors.New("empty path")
	}
	return steps, nil
}

// target carries both the public path's source location and its typed AST JSON pointer.
type target struct {
	parent    zon.Value
	parentPtr string
	index     int
	name      string
	value     zon.Value
	ptr       string
}

func resolve(root zon.Value, steps []step) (target, error) {
	v := root
	ptr := ""
	var t target
	for i, s := range steps {
		t = target{parent: v, parentPtr: ptr, name: s.name, index: -1}
		if s.name != "" {
			if v.Kind != zon.Object && v.Kind != zon.Empty {
				return t, fmt.Errorf("expected object, found %s", v.Kind)
			}
			for j, f := range v.Fields {
				if f.Name == s.name {
					t.index, t.value = j, f.Value
					t.ptr = fmt.Sprintf("%s/value/%d/value", ptr, j)
					break
				}
			}
			if t.index < 0 && i < len(steps)-1 {
				return t, fmt.Errorf("missing intermediate field %q", s.name)
			}
		} else {
			if v.Kind != zon.Array || s.index >= len(v.Elements) {
				return t, fmt.Errorf("array index %d out of range", s.index)
			}
			t.index, t.value = s.index, v.Elements[s.index]
			t.ptr = fmt.Sprintf("%s/value/%d", ptr, s.index)
		}
		v, ptr = t.value, t.ptr
	}
	return t, nil
}
