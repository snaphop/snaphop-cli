package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// TestTheGeneratedTableIsCurrent: catalog_gen.go is what `go generate` makes from the copies here, so
// a copy changed without regenerating the table fails.
func TestTheGeneratedTableIsCurrent(t *testing.T) {
	t.Parallel()
	want, err := Generate(os.DirFS("."))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(GeneratedFile)
	if err != nil || string(got) != string(want) {
		t.Fatalf("%s is not what go generate makes from the copies; run `go generate ./internal/catalog` (%v)", GeneratedFile, err)
	}
}

func TestProductsAndLookup(t *testing.T) {
	t.Parallel()
	maps, ok := Lookup("maps")
	if !ok || len(Products()) == 0 || Products()[0].Slug != "maps" || len(maps.Tools) != 10 {
		t.Fatalf("Lookup(maps) = %+v, %v", maps, ok)
	}
	data, _ := os.ReadFile(maps.File)
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != maps.SHA256 {
		t.Fatal("the recorded SHA-256 is not the copy's")
	}
	if _, ok := Lookup("jobrobot"); ok {
		t.Fatal("jobrobot has no copy yet")
	}
	var withdraw Tool
	for _, tool := range maps.Tools {
		if tool.Name == "withdraw_map" {
			withdraw = tool
		}
	}
	if withdraw.Command != "withdraw-map" || !withdraw.Destructive || withdraw.ReadOnly {
		t.Fatalf("withdraw_map = %+v", withdraw)
	}
}

func TestKebab(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"create_map": "create-map", "expectedActive": "expected-active", "id": "id", "Name": "name"} {
		if got := kebab(in); got != want {
			t.Errorf("kebab(%q) = %q, want %q", in, got, want)
		}
	}
}

const commit = "0123456789abcdef0123456789abcdef01234567"

// product is a source and its copy, for a test file system.
func product(slug, tools string) fstest.MapFS {
	sum := sha256.Sum256([]byte(tools))
	return fstest.MapFS{
		slug + ".source.json": {Data: []byte(`{"product": "` + slug + `", "file": "` + slug + `.json", "commit": "` + commit +
			`", "sha256": "` + hex.EncodeToString(sum[:]) + `"}`)},
		slug + ".json": {Data: []byte(tools)},
	}
}

func TestGenerateReadsTypesOrderAndHints(t *testing.T) {
	t.Parallel()
	fsys := product("sign", `{"tools": [{"name": "void_agreement", "title": "Void", "description": "Voids\n  it.",
	  "inputSchema": {"properties": {"zeta": {"type": "string"}, "alpha": {"type": "boolean"}, "count": {"type": "integer"},
	    "ratio": {"type": "number"}, "list": {"type": "array"}, "either": {"type": ["string", "null"]}, "free": {}},
	    "required": ["zeta"]},
	  "annotations": {"destructiveHint": true}},
	 {"name": "read_it", "inputSchema": {}, "annotations": {"readOnlyHint": true}}]}`)
	table, err := Generate(fsys)
	if err != nil {
		t.Fatal(err)
	}
	text := string(table)
	for _, want := range []string{
		`{Name: "zeta", Flag: "zeta", Type: "string", Required: true`,
		`{Name: "alpha", Flag: "alpha", Type: "boolean", Required: false`,
		`Type: "integer"`, `Type: "number"`, `{Name: "list", Flag: "list", Type: "json"`, `{Name: "either", Flag: "either", Type: "json"`,
		`"{\"type\":\"string\"}"}`, `Description: "Voids it."`,
		`Command: "void-agreement", Title: "Void", ReadOnly: false, Destructive: true`,
		`Command: "read-it", Title: "", ReadOnly: true, Destructive: false`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the table lacks %s:\n%s", want, text)
		}
	}
	if strings.Index(text, `"zeta"`) > strings.Index(text, `"alpha"`) {
		t.Error("the arguments are not in the file's order")
	}
}

func TestGenerateRefusesWhatItCannotTrust(t *testing.T) {
	t.Parallel()
	good := `{"tools": [{"name": "get_it", "inputSchema": {"properties": {"id": {"type": "string"}}}}]}`
	with := func(fsys fstest.MapFS, name, data string) fstest.MapFS {
		fsys[name] = &fstest.MapFile{Data: []byte(data)}
		return fsys
	}
	cases := map[string]struct {
		fsys fstest.MapFS
		want string
	}{
		"unknown member": {with(product("maps", good), "maps.source.json", `{"product": "maps", "extra": 1}`), "unknown field"},
		"slug":           {with(product("maps", good), "maps.source.json", `{"product": "Maps"}`), "is not a slug"},
		"another file":   {with(product("maps", good), "maps.source.json", `{"product": "maps", "file": "other.json"}`), "is not maps.json"},
		"commit":         {with(product("maps", good), "maps.source.json", `{"product": "maps", "file": "maps.json", "commit": "abc"}`), "full commit id"},
		"no copy": {with(fstest.MapFS{}, "maps.source.json", `{"product": "maps", "file": "maps.json", "commit": "`+commit+`"}`),
			"maps.json"},
		"digest":    {with(product("maps", good), "maps.json", good+" "), "not the"},
		"not json":  {product("maps", `{"tools": [`), "unexpected end"},
		"no tools":  {product("maps", `{"tools": []}`), "lists no tools"},
		"tool name": {product("maps", `{"tools": [{"name": "Get-It"}]}`), "is not a tool name"},
		"reserved":  {product("maps", `{"tools": [{"name": "tools"}]}`), "is taken"},
		"twice":     {product("maps", `{"tools": [{"name": "a_b"}, {"name": "a_b"}]}`), "is taken"},
		"properties": {product("maps", `{"tools": [{"name": "a", "inputSchema": {"properties": []}}]}`),
			"not an object"},
		"property": {product("maps", `{"tools": [{"name": "a", "inputSchema": {"properties": {"x": true}}}]}`),
			"each a JSON Schema"},
		"argument name": {product("maps", `{"tools": [{"name": "a", "inputSchema": {"properties": {"9x": {}}}}]}`),
			"not an argument name"},
		"reserved flag": {product("maps", `{"tools": [{"name": "a", "inputSchema": {"properties": {"url": {}}}}]}`),
			"--url is taken"},
		"same flag": {product("maps", `{"tools": [{"name": "a", "inputSchema": {"properties": {"a_b": {}, "aB": {}}}}]}`),
			"--a-b is taken"},
		"required": {product("maps", `{"tools": [{"name": "a", "inputSchema": {"properties": {}, "required": ["id"]}}]}`),
			"does not describe"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := Generate(tc.fsys); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Generate error = %v, want %q", err, tc.want)
			}
		})
	}
}
