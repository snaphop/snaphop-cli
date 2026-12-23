// Package catalog is the command table snaphop builds from each product's own tool file (Stack ADR
// 0022, decision 4; ADR 0015 here). A product commits its MCP server's tools/list as
// docs/mcp-tools.json, tested against its own server. After the product deploys, a maintainer copies
// that file here as <product>.json and records, in <product>.source.json, the product's commit and
// the file's SHA-256. `go generate ./internal/catalog` then writes catalog_gen.go from the copies,
// and that generated file is committed: a build reads nothing else, and nothing remote.
package catalog

//go:generate go run ./generate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Product is one product's tools, as its copied tool file lists them.
type Product struct {
	// Slug is the control plane's name for the product, as in https://mcp.snaphop.ai/<slug>.
	Slug string
	// File is the copy of the product's tool file, in this directory.
	File string
	// Commit is the product's commit the copy was taken from.
	Commit string
	// SHA256 is the copy's SHA-256, in hex.
	SHA256 string
	Tools  []Tool
}

// Tool is one MCP tool, and the command that calls it.
type Tool struct {
	// Name is the tool's MCP name, such as create_map.
	Name string
	// Command is the name in kebab case, such as create-map.
	Command     string
	Title       string
	Description string
	// ReadOnly and Destructive are the tool's readOnlyHint and destructiveHint, true only when the file
	// says so explicitly. A destructive tool needs --yes.
	ReadOnly    bool
	Destructive bool
	Arguments   []Argument
}

// Argument is one property of a tool's input schema, and the flag that gives it.
type Argument struct {
	// Name is the property's name, such as expectedActive.
	Name string
	// Flag is the name in kebab case, such as expected-active.
	Flag string
	// Type is how the flag's value is sent: string, boolean, integer, number or json.
	Type        string
	Required    bool
	Description string
	// Schema is the property's JSON Schema, compact.
	Schema string
}

// Products are the products with a copied tool file, by slug.
func Products() []Product { return products }

// Lookup is the product with this slug, if it has a copied tool file.
func Lookup(slug string) (Product, bool) {
	for _, p := range products {
		if p.Slug == slug {
			return p, true
		}
	}
	return Product{}, false
}

// ReservedCommands are the names every product's own commands take, which no tool may take.
var ReservedCommands = []string{"call", "guide", "help", "ping", "tools"}

// ReservedFlags are the flags snaphop gives every command, or every tool, which no argument may take.
var ReservedFlags = []string{"args", "help", "pretty", "timeout", "url", "workspace", "yes"}

// GeneratedFile is the file Generate's output is committed as.
const GeneratedFile = "catalog_gen.go"

var (
	slugShape     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	toolShape     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,127}$`)
	argumentShape = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,127}$`)
	commitShape   = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// source is a <product>.source.json: where a copy came from.
type source struct {
	Product string `json:"product"`
	File    string `json:"file"`
	Commit  string `json:"commit"`
	SHA256  string `json:"sha256"`
	Note    string `json:"note"`
}

// toolFile is a product's tools/list.
type toolFile struct {
	Tools []struct {
		Name        string `json:"name"`
		Title       string `json:"title"`
		Description string `json:"description"`
		InputSchema struct {
			Properties json.RawMessage `json:"properties"`
			Required   []string        `json:"required"`
		} `json:"inputSchema"`
		Annotations struct {
			ReadOnly    *bool `json:"readOnlyHint"`
			Destructive *bool `json:"destructiveHint"`
		} `json:"annotations"`
	} `json:"tools"`
}

// Generate is catalog_gen.go, built from every <product>.source.json in fsys and the copy each names.
func Generate(fsys fs.FS) ([]byte, error) {
	names, _ := fs.Glob(fsys, "*.source.json")
	var built []Product
	for _, name := range names {
		product, err := load(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		built = append(built, product)
	}
	return render(built), nil
}

// load reads one source and the copy it names, and checks both.
func load(fsys fs.FS, name string) (Product, error) {
	var src source
	if err := decodeStrict(fsys, name, &src); err != nil {
		return Product{}, err
	}
	switch {
	case !slugShape.MatchString(src.Product) || name != src.Product+".source.json":
		return Product{}, fmt.Errorf("product %q is not a slug named by the file", src.Product)
	case src.File != src.Product+".json":
		return Product{}, fmt.Errorf("file %q is not %s.json", src.File, src.Product)
	case !commitShape.MatchString(src.Commit):
		return Product{}, fmt.Errorf("commit %q is not a full commit id", src.Commit)
	}
	data, err := fs.ReadFile(fsys, src.File)
	if err != nil {
		return Product{}, err
	}
	sum := sha256.Sum256(data)
	if digest := hex.EncodeToString(sum[:]); digest != src.SHA256 {
		return Product{}, fmt.Errorf("%s has SHA-256 %s, not the %s recorded", src.File, digest, src.SHA256)
	}
	var listed toolFile
	if err := json.Unmarshal(data, &listed); err != nil {
		return Product{}, fmt.Errorf("%s: %w", src.File, err)
	}
	if len(listed.Tools) == 0 {
		return Product{}, fmt.Errorf("%s lists no tools", src.File)
	}
	product := Product{Slug: src.Product, File: src.File, Commit: src.Commit, SHA256: src.SHA256}
	commands := map[string]bool{}
	for _, reserved := range ReservedCommands {
		commands[reserved] = true
	}
	for _, t := range listed.Tools {
		tool := Tool{
			Name: t.Name, Command: kebab(t.Name), Title: oneLine(t.Title), Description: oneLine(t.Description),
			ReadOnly:    t.Annotations.ReadOnly != nil && *t.Annotations.ReadOnly,
			Destructive: t.Annotations.Destructive != nil && *t.Annotations.Destructive,
		}
		if !toolShape.MatchString(t.Name) || commands[tool.Command] {
			return Product{}, fmt.Errorf("tool %q is not a tool name, or its command %q is taken", t.Name, tool.Command)
		}
		commands[tool.Command] = true
		tool.Arguments, err = arguments(t.InputSchema.Properties, t.InputSchema.Required)
		if err != nil {
			return Product{}, fmt.Errorf("tool %s: %w", t.Name, err)
		}
		product.Tools = append(product.Tools, tool)
	}
	return product, nil
}

// arguments are a schema's properties, in the order the file lists them.
func arguments(properties json.RawMessage, required []string) ([]Argument, error) {
	order, err := keys(properties)
	if err != nil {
		return nil, err
	}
	var decoded map[string]struct {
		Type        any    `json:"type"`
		Description string `json:"description"`
	}
	var schemas map[string]json.RawMessage
	if err := json.Unmarshal(properties, &decoded); len(order) > 0 && err != nil {
		return nil, errors.New("its properties are not each a JSON Schema")
	}
	_ = json.Unmarshal(properties, &schemas)
	flags := map[string]bool{}
	for _, reserved := range ReservedFlags {
		flags[reserved] = true
	}
	var list []Argument
	for _, name := range order {
		property := decoded[name]
		var schema bytes.Buffer
		_ = json.Compact(&schema, schemas[name])
		argument := Argument{Name: name, Flag: kebab(name), Type: "json", Required: slices.Contains(required, name),
			Description: oneLine(property.Description), Schema: schema.String()}
		if kind, ok := property.Type.(string); ok && slices.Contains([]string{"string", "boolean", "integer", "number"}, kind) {
			argument.Type = kind
		}
		if !argumentShape.MatchString(name) || flags[argument.Flag] {
			return nil, fmt.Errorf("argument %q is not an argument name, or its flag --%s is taken", name, argument.Flag)
		}
		flags[argument.Flag] = true
		list = append(list, argument)
	}
	for _, name := range required {
		if !slices.Contains(order, name) {
			return nil, fmt.Errorf("it requires %q, which it does not describe", name)
		}
	}
	return list, nil
}

// keys are an object's member names in the order they come, which decoding into a map would lose.
// Nothing, or null, has none.
func keys(object json.RawMessage) ([]string, error) {
	if len(bytes.TrimSpace(object)) == 0 || string(bytes.TrimSpace(object)) == "null" {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(object))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, errors.New("its properties are not an object")
	}
	var names []string
	for decoder.More() {
		token, _ := decoder.Token()
		names = append(names, token.(string))
		var skip json.RawMessage
		_ = decoder.Decode(&skip)
	}
	return names, nil
}

// decodeStrict decodes a JSON file, found by fs.Glob, whose every member this program knows.
func decodeStrict(fsys fs.FS, name string, into any) error {
	data, _ := fs.ReadFile(fsys, name)
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(into)
}

// kebab is a name in kebab case: create_map is create-map, and expectedActive expected-active.
func kebab(name string) string {
	var b strings.Builder
	for i, r := range name {
		switch {
		case r == '_':
			b.WriteByte('-')
		case unicode.IsUpper(r):
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// oneLine is text on one line, with its runs of white space as single spaces.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// render is the generated Go file.
func render(built []Product) []byte {
	var b bytes.Buffer
	b.WriteString("// Code generated by `go generate ./internal/catalog` from each product's copied tool file; DO NOT EDIT.\n\n")
	b.WriteString("package catalog\n\nvar products = []Product{\n")
	for _, p := range built {
		fmt.Fprintf(&b, "{Slug: %q, File: %q, Commit: %q, SHA256: %q, Tools: []Tool{\n", p.Slug, p.File, p.Commit, p.SHA256)
		for _, t := range p.Tools {
			fmt.Fprintf(&b, "{Name: %q, Command: %q, Title: %q, ReadOnly: %t, Destructive: %t,\nDescription: %q,\nArguments: []Argument{\n",
				t.Name, t.Command, t.Title, t.ReadOnly, t.Destructive, t.Description)
			for _, a := range t.Arguments {
				fmt.Fprintf(&b, "{Name: %q, Flag: %q, Type: %q, Required: %t,\nDescription: %q,\nSchema: %q},\n",
					a.Name, a.Flag, a.Type, a.Required, a.Description, a.Schema)
			}
			b.WriteString("}},\n")
		}
		b.WriteString("}},\n")
	}
	b.WriteString("}\n")
	// The text above is Go that gofmt only lays out.
	formatted, _ := format.Source(b.Bytes())
	return formatted
}
