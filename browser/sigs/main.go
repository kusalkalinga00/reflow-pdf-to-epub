//go:build !js || !wasm

// Command sigs reads the pinned pdfium.wasm module and writes the ES module
// of exported function signatures that browser/site/pdfhost.js needs. The
// browser page has already compiled the WebAssembly module and cannot read its
// bytes back, so signatures are generated at build time instead of fetched
// again by every web worker.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	valI32 = 0x7f
	valI64 = 0x7e
	valF32 = 0x7d
	valF64 = 0x7c
)

// Signature is one exported wasm function's parameter and result value types.
type Signature struct {
	Params  []byte
	Results []byte
}

type wasmCursor struct {
	data []byte
	pos  int
}

func (c *wasmCursor) remaining() int { return len(c.data) - c.pos }

func (c *wasmCursor) byte() (byte, error) {
	if c.pos >= len(c.data) {
		return 0, fmt.Errorf("truncated wasm binary")
	}
	b := c.data[c.pos]
	c.pos++
	return b, nil
}

func (c *wasmCursor) u32() (uint32, error) {
	var result uint32
	var shift uint
	for {
		if c.pos >= len(c.data) {
			return 0, fmt.Errorf("truncated wasm LEB128")
		}
		b := c.data[c.pos]
		c.pos++
		if shift >= 35 {
			return 0, fmt.Errorf("invalid wasm LEB128")
		}
		result |= uint32(b&0x7f) << shift
		if b&0x80 == 0 {
			return result, nil
		}
		shift += 7
	}
}

func (c *wasmCursor) bytes(n uint32) ([]byte, error) {
	if uint64(n) > uint64(c.remaining()) {
		return nil, fmt.Errorf("truncated wasm section")
	}
	out := c.data[c.pos : c.pos+int(n)]
	c.pos += int(n)
	return out, nil
}

func (c *wasmCursor) str() (string, error) {
	n, err := c.u32()
	if err != nil {
		return "", err
	}
	b, err := c.bytes(n)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(b) {
		return "", fmt.Errorf("wasm name is not valid UTF-8")
	}
	return string(b), nil
}

func readValueTypes(c *wasmCursor) ([]byte, error) {
	n, err := c.u32()
	if err != nil {
		return nil, err
	}
	if uint64(n) > uint64(c.remaining()) {
		return nil, fmt.Errorf("truncated wasm value types")
	}
	out := make([]byte, n)
	for i := range out {
		t, err := c.byte()
		if err != nil {
			return nil, err
		}
		switch t {
		case valI32, valI64, valF32, valF64:
			out[i] = t
		default:
			return nil, fmt.Errorf("unsupported wasm value type 0x%02x", t)
		}
	}
	return out, nil
}

func readLimits(c *wasmCursor) error {
	flags, err := c.u32()
	if err != nil {
		return err
	}
	if flags&0x04 != 0 {
		return fmt.Errorf("unsupported memory64 limits")
	}
	if _, err := c.u32(); err != nil {
		return err
	}
	if flags&0x01 != 0 {
		if _, err := c.u32(); err != nil {
			return err
		}
	}
	return nil
}

type wasmType struct {
	params  []byte
	results []byte
}

// parseSignatures reads the type, import, function and export sections of a
// wasm binary and returns every exported function's signature keyed by name.
func parseSignatures(data []byte) (map[string]Signature, error) {
	c := &wasmCursor{data: data}
	if len(data) < 8 || data[0] != 0x00 || data[1] != 0x61 || data[2] != 0x73 || data[3] != 0x6d ||
		data[4] != 0x01 || data[5] != 0x00 || data[6] != 0x00 || data[7] != 0x00 {
		return nil, fmt.Errorf("not a WebAssembly 1.0 binary")
	}
	c.pos = 8

	var types []wasmType
	var importedFuncTypes []uint32
	var definedFuncTypes []uint32
	signatures := map[string]Signature{}

	for c.pos < len(c.data) {
		id, err := c.byte()
		if err != nil {
			return nil, err
		}
		size, err := c.u32()
		if err != nil {
			return nil, err
		}
		if uint64(size) > uint64(c.remaining()) {
			return nil, fmt.Errorf("truncated wasm section %d", id)
		}
		end := c.pos + int(size)

		switch id {
		case 1: // type
			count, err := c.u32()
			if err != nil {
				return nil, err
			}
			types = make([]wasmType, 0, count)
			for i := uint32(0); i < count; i++ {
				form, err := c.byte()
				if err != nil {
					return nil, err
				}
				if form != 0x60 {
					return nil, fmt.Errorf("unsupported wasm type form 0x%02x", form)
				}
				params, err := readValueTypes(c)
				if err != nil {
					return nil, err
				}
				results, err := readValueTypes(c)
				if err != nil {
					return nil, err
				}
				types = append(types, wasmType{params: params, results: results})
			}
		case 2: // import
			count, err := c.u32()
			if err != nil {
				return nil, err
			}
			for i := uint32(0); i < count; i++ {
				if _, err := c.str(); err != nil {
					return nil, err
				}
				if _, err := c.str(); err != nil {
					return nil, err
				}
				kind, err := c.byte()
				if err != nil {
					return nil, err
				}
				switch kind {
				case 0:
					typeIndex, err := c.u32()
					if err != nil {
						return nil, err
					}
					importedFuncTypes = append(importedFuncTypes, typeIndex)
				case 1:
					if _, err := c.byte(); err != nil {
						return nil, err
					}
					if err := readLimits(c); err != nil {
						return nil, err
					}
				case 2:
					if err := readLimits(c); err != nil {
						return nil, err
					}
				case 3:
					if _, err := c.byte(); err != nil {
						return nil, err
					}
					if _, err := c.byte(); err != nil {
						return nil, err
					}
				case 4:
					if _, err := c.byte(); err != nil {
						return nil, err
					}
					if _, err := c.u32(); err != nil {
						return nil, err
					}
				default:
					return nil, fmt.Errorf("unsupported wasm import kind %d", kind)
				}
			}
		case 3: // function
			count, err := c.u32()
			if err != nil {
				return nil, err
			}
			definedFuncTypes = make([]uint32, 0, count)
			for i := uint32(0); i < count; i++ {
				typeIndex, err := c.u32()
				if err != nil {
					return nil, err
				}
				definedFuncTypes = append(definedFuncTypes, typeIndex)
			}
		case 7: // export
			count, err := c.u32()
			if err != nil {
				return nil, err
			}
			for i := uint32(0); i < count; i++ {
				name, err := c.str()
				if err != nil {
					return nil, err
				}
				kind, err := c.byte()
				if err != nil {
					return nil, err
				}
				index, err := c.u32()
				if err != nil {
					return nil, err
				}
				if kind != 0 {
					continue
				}
				var typeIndex uint32
				if uint64(index) < uint64(len(importedFuncTypes)) {
					typeIndex = importedFuncTypes[index]
				} else {
					i := uint64(index) - uint64(len(importedFuncTypes))
					if i >= uint64(len(definedFuncTypes)) {
						return nil, fmt.Errorf("export %q references missing function %d", name, index)
					}
					typeIndex = definedFuncTypes[i]
				}
				if uint64(typeIndex) >= uint64(len(types)) {
					return nil, fmt.Errorf("export %q references missing type %d", name, typeIndex)
				}
				if _, exists := signatures[name]; exists {
					return nil, fmt.Errorf("duplicate function export %q", name)
				}
				t := types[typeIndex]
				if len(t.results) > 1 {
					return nil, fmt.Errorf("export %q has %d results; at most one is supported", name, len(t.results))
				}
				signatures[name] = Signature{
					Params:  append([]byte(nil), t.params...),
					Results: append([]byte(nil), t.results...),
				}
			}
		}

		c.pos = end
	}
	return signatures, nil
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func formatTypes(types []byte) string {
	parts := make([]string, len(types))
	for i, t := range types {
		parts[i] = fmt.Sprintf("%d", t)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// writeModule writes the generated ES module in deterministic name order.
func writeModule(w io.Writer, signatures map[string]Signature) error {
	names := make([]string, 0, len(signatures))
	for name := range signatures {
		names = append(names, name)
	}
	sort.Strings(names)

	var b strings.Builder
	b.WriteString("// Code generated by browser/sigs from pdfium.wasm. DO NOT EDIT.\n\n")
	b.WriteString("export default {\n")
	for _, name := range names {
		sig := signatures[name]
		fmt.Fprintf(&b, "  %s: { params: %s, results: %s },\n",
			jsonString(name), formatTypes(sig.Params), formatTypes(sig.Results))
	}
	b.WriteString("};\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func main() {
	wasmPath := flag.String("wasm", "", "path to pdfium.wasm")
	outPath := flag.String("out", "", "path to write pdfium-signatures.js")
	flag.Parse()
	if *wasmPath == "" || *outPath == "" {
		fmt.Fprintln(os.Stderr, "sigs: -wasm and -out are required")
		os.Exit(2)
	}
	data, err := os.ReadFile(*wasmPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sigs:", err)
		os.Exit(1)
	}
	signatures, err := parseSignatures(data)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sigs:", err)
		os.Exit(1)
	}
	var b strings.Builder
	if err := writeModule(&b, signatures); err != nil {
		fmt.Fprintln(os.Stderr, "sigs:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "sigs:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*outPath, []byte(b.String()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "sigs:", err)
		os.Exit(1)
	}
}
