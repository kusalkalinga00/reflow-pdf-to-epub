//go:build !js || !wasm

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func uleb(v uint32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			return out
		}
	}
}

func section(id byte, body ...[]byte) []byte {
	var content []byte
	for _, part := range body {
		content = append(content, part...)
	}
	out := []byte{id}
	out = append(out, uleb(uint32(len(content)))...)
	return append(out, content...)
}

func vec(parts ...[]byte) []byte {
	out := uleb(uint32(len(parts)))
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func name(s string) []byte {
	out := uleb(uint32(len(s)))
	return append(out, s...)
}

func funcType(params, results []byte) []byte {
	out := []byte{0x60}
	out = append(out, uleb(uint32(len(params)))...)
	out = append(out, params...)
	out = append(out, uleb(uint32(len(results)))...)
	out = append(out, results...)
	return out
}

func testWasm() []byte {
	types := section(1, vec(
		funcType([]byte{0x7f, 0x7e}, []byte{0x7f}),
		funcType(nil, nil),
		funcType([]byte{0x7d}, []byte{0x7c}),
		funcType(nil, []byte{0x7f}),
	))
	imports := section(2,
		uleb(5),
		append(append(name("env"), name("imp")...), 0x00), uleb(0),
		append(append(name("env"), name("table")...), 0x01, 0x70), uleb(0), uleb(1),
		append(append(name("env"), name("memory")...), 0x02), uleb(0), uleb(1),
		append(append(name("env"), name("global")...), 0x03, 0x7f, 0x00),
		append(append(name("env"), name("tag")...), 0x04, 0x00), uleb(0),
	)
	functions := section(3, vec(uleb(2), uleb(1), uleb(3)))
	exports := section(7,
		uleb(6),
		append(name("alpha"), 0x00), uleb(1),
		append(name("imported"), 0x00), uleb(0),
		append(name("gamma"), 0x00), uleb(2),
		append(name("quad"), 0x00), uleb(3),
		append(name("mem"), 0x02), uleb(0),
		append(name("table"), 0x01), uleb(0),
	)
	custom := section(0, name("ignored"), []byte{1, 2, 3})
	magic := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	var out []byte
	out = append(out, magic...)
	out = append(out, types...)
	out = append(out, custom...)
	out = append(out, imports...)
	out = append(out, functions...)
	return append(out, exports...)
}

func TestParseSignatures(t *testing.T) {
	sigs, err := parseSignatures(testWasm())
	if err != nil {
		t.Fatalf("parseSignatures: %v", err)
	}
	want := map[string]Signature{
		"alpha":    {Params: []byte{0x7d}, Results: []byte{0x7c}},
		"imported": {Params: []byte{0x7f, 0x7e}, Results: []byte{0x7f}},
		"gamma":    {Params: nil, Results: nil},
		"quad":     {Params: nil, Results: []byte{0x7f}},
	}
	if len(sigs) != len(want) {
		t.Fatalf("got %d signatures, want %d: %#v", len(sigs), len(want), sigs)
	}
	for k, w := range want {
		got, ok := sigs[k]
		if !ok {
			t.Errorf("missing signature %q", k)
			continue
		}
		if !bytes.Equal(got.Params, w.Params) || !bytes.Equal(got.Results, w.Results) {
			t.Errorf("%s = %v -> %v, want %v -> %v", k, got.Params, got.Results, w.Params, w.Results)
		}
	}
}

func TestWriteModule(t *testing.T) {
	sigs, err := parseSignatures(testWasm())
	if err != nil {
		t.Fatalf("parseSignatures: %v", err)
	}
	var buf bytes.Buffer
	if err := writeModule(&buf, sigs); err != nil {
		t.Fatalf("writeModule: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, `export default {`) {
		t.Errorf("output is not an ES module:\n%s", out)
	}
	// Sorted order: alpha, gamma, imported, quad.
	ai := strings.Index(out, `"alpha":`)
	gi := strings.Index(out, `"gamma":`)
	ii := strings.Index(out, `"imported":`)
	qi := strings.Index(out, `"quad":`)
	if !(ai >= 0 && ai < gi && gi < ii && ii < qi) {
		t.Errorf("signatures are not sorted by name:\n%s", out)
	}
	for _, want := range []string{
		`"alpha": { params: [125], results: [124] },`,
		`"gamma": { params: [], results: [] },`,
		`"imported": { params: [127,126], results: [127] },`,
		`"quad": { params: [], results: [127] },`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestParseSignaturesErrors(t *testing.T) {
	valid := testWasm()
	cases := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"bad magic", append([]byte{0x00, 0x61, 0x73, 0x00}, valid[4:]...)},
		{"truncated section", valid[:len(valid)-2]},
		{"unsupported value type", append(append([]byte{0, 0x61, 0x73, 0x6d, 1, 0, 0, 0}, section(1, vec(funcType([]byte{0x7b}, nil)))...), nil...)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseSignatures(tc.data); err == nil {
				t.Fatalf("expected an error")
			}
		})
	}
}

func TestParseSignaturesRejectsMultiResultExport(t *testing.T) {
	types := section(1, vec(
		funcType(nil, []byte{0x7f, 0x7e}),
	))
	functions := section(3, vec(uleb(0)))
	exports := section(7, uleb(1), append(name("multi"), 0x00), uleb(0))
	var data []byte
	data = append(data, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	data = append(data, types...)
	data = append(data, functions...)
	data = append(data, exports...)

	if _, err := parseSignatures(data); err == nil {
		t.Fatal("expected a multi-result export to be rejected")
	}
}

func TestParsePinnedPdfiumWhenPresent(t *testing.T) {
	path := os.Getenv("PDFIUM_WASM")
	if path == "" {
		t.Skip("PDFIUM_WASM not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sigs, err := parseSignatures(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sigs["FPDF_LoadMemDocument"]; !ok {
		t.Fatal("pinned pdfium.wasm has no FPDF_LoadMemDocument signature")
	}
}
