package astjson

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"strconv"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
)

func uintNode(value uint64) node {
	return node{Kind: zon.Integer, Value: strconv.FormatUint(value, 10)}
}

func checksumIEEE(n node) (node, error) {
	if n.Kind != zon.String {
		return node{}, fmt.Errorf("crc32 requires a string, got %s", n.Kind)
	}
	return uintNode(uint64(crc32.ChecksumIEEE([]byte(nodeBytes(n.Value))))), nil
}

func readU32LE(n node) (node, error) {
	if n.Kind != zon.String {
		return node{}, fmt.Errorf("u32le requires a four-byte string, got %s", n.Kind)
	}
	data := nodeBytes(n.Value)
	if len(data) != 4 {
		return node{}, fmt.Errorf("u32le requires four bytes, got %d", len(data))
	}
	return uintNode(uint64(binary.LittleEndian.Uint32([]byte(data)))), nil
}

func unsigned(n node) (uint64, error) {
	if n.Kind != zon.Integer {
		return 0, fmt.Errorf("expected an unsigned 64-bit integer, got %s", n.Kind)
	}
	return strconv.ParseUint(n.Value.(string), 10, 64)
}

func bitOperation(name string) func(node, node) (node, error) {
	return func(left, right node) (node, error) {
		value, err := unsigned(left)
		if err != nil {
			return node{}, fmt.Errorf("%s: %w", name, err)
		}
		arg, err := unsigned(right)
		if err != nil {
			return node{}, fmt.Errorf("%s: %w", name, err)
		}
		switch name {
		case "shl":
			return uintNode(value << arg), nil
		case "shr":
			return uintNode(value >> arg), nil
		default:
			return uintNode(value | arg), nil
		}
	}
}
