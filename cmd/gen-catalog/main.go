package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/Omnidim/omnidim-cli/internal/catalog"
)

const publishedSpec = "https://docs.omnidim.io/openapi.yaml"

var httpMethods = []string{"get", "post", "put", "patch", "delete"}

func main() {
	source := flag.String("spec", publishedSpec, "path or URL of the OpenAPI spec")
	out := flag.String("out", "internal/catalog/data", "output folder")
	flag.Parse()
	if err := run(*source, *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(source, out string) error {
	raw, err := readSource(source)
	if err != nil {
		return err
	}
	built, schemas, err := build(raw)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(out, "schemas")); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(out, "schemas"), 0o755); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(out, "catalog.json"), built); err != nil {
		return err
	}
	for id, schema := range schemas {
		if err := writeJSON(filepath.Join(out, "schemas", id+".json"), schema); err != nil {
			return err
		}
	}
	fmt.Printf("%d operations, %d request schemas\n", len(built.Operations), len(schemas))
	return nil
}

func readSource(source string) ([]byte, error) {
	if !strings.HasPrefix(source, "https://") {
		return os.ReadFile(source)
	}
	response, err := http.Get(source)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", source, response.Status)
	}
	return io.ReadAll(response.Body)
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

type node = map[string]any

const propertyOrder = "\x00order"

func decode(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.DocumentNode:
		return decode(n.Content[0])
	case yaml.AliasNode:
		return decode(n.Alias)
	case yaml.SequenceNode:
		items := make([]any, len(n.Content))
		for i, item := range n.Content {
			value, err := decode(item)
			if err != nil {
				return nil, err
			}
			items[i] = value
		}
		return items, nil
	case yaml.MappingNode:
		object := node{}
		for i := 0; i < len(n.Content); i += 2 {
			key, inner := n.Content[i].Value, n.Content[i+1]
			value, err := decode(inner)
			if err != nil {
				return nil, err
			}
			object[key] = value
			if key == "properties" && inner.Kind == yaml.MappingNode {
				var order []string
				for j := 0; j < len(inner.Content); j += 2 {
					order = append(order, inner.Content[j].Value)
				}
				object[propertyOrder] = order
			}
		}
		return object, nil
	}
	var value any
	err := n.Decode(&value)
	return value, err
}

type spec struct{ root node }

func build(raw []byte) (*catalog.Catalog, map[string]*catalog.Schema, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(raw, &document); err != nil {
		return nil, nil, err
	}
	decoded, err := decode(&document)
	if err != nil {
		return nil, nil, err
	}
	root, _ := decoded.(node)
	s := spec{root}
	digest := sha256.Sum256(raw)
	built := &catalog.Catalog{SpecSHA256: hex.EncodeToString(digest[:]), SpecVersion: text(child(root, "info")["version"])}
	schemas := map[string]*catalog.Schema{}
	paths := child(root, "paths")
	owner := map[string]string{}
	var problems []error
	for _, path := range sortedKeys(paths) {
		item := child(paths, path)
		for _, method := range httpMethods {
			raw, ok := item[method].(node)
			if !ok {
				continue
			}
			op, schema := s.operation(method, path, item, raw)
			op.Command = commandName(op.Tag, op.ID)
			if other, taken := owner[op.Command]; taken {
				problems = append(problems, fmt.Errorf("%s and %s both become %q", other, op.ID, op.Command))
			}
			owner[op.Command] = op.ID
			if schema != nil {
				schemas[op.ID] = schema
			}
			built.Operations = append(built.Operations, op)
		}
	}
	markSingleRecords(built.Operations)
	return built, schemas, errors.Join(problems...)
}

func (s spec) operation(method, path string, item, raw node) (catalog.Operation, *catalog.Schema) {
	hints := child(raw, "x-mcp")
	op := catalog.Operation{
		ID: text(raw["operationId"]), Method: strings.ToUpper(method), Path: path,
		Title: text(hints["title"]), Description: plain(text(raw["description"])),
		ReadOnly: method == "get" || text(hints["effect"]) == "read",
	}
	if op.Title == "" {
		op.Title = text(raw["summary"])
	}
	if tags, ok := raw["tags"].([]any); ok && len(tags) > 0 {
		op.Tag = text(tags[0])
	}
	for _, list := range []any{item["parameters"], raw["parameters"]} {
		entries, _ := list.([]any)
		for _, entry := range entries {
			parameter := s.resolve(entry)
			op.Fields = append(op.Fields, s.field(text(parameter["name"]), text(parameter["in"]), parameter["required"] == true, parameter["schema"], text(parameter["description"])))
		}
	}
	op.List, op.ResponseFields, op.AnswerFields = s.answer(op, raw)
	body := s.resolve(raw["requestBody"])
	content := child(body, "content")
	kinds := sortedKeys(content)
	if len(kinds) == 0 {
		return op, nil
	}
	op.ContentType = kinds[0]
	schema := s.schema(child(content, op.ContentType)["schema"], nil)
	for _, name := range sortedKeys(schema.Properties) {
		property := schema.Properties[name]
		field := catalog.Field{Name: name, In: "body", Type: primary(property), Required: slices.Contains(schema.Required, name), Enum: enumText(property.Enum), Description: property.Description, Secret: property.Format == "password", Base64: property.Format == "base64", Binary: property.Format == "binary"}
		if property.Items != nil {
			field.ItemType = primary(property.Items)
		}
		op.Fields = append(op.Fields, field)
	}
	return op, schema
}

func (s spec) field(name, in string, required bool, rawSchema any, description string) catalog.Field {
	schema := s.schema(rawSchema, nil)
	if description == "" {
		description = schema.Description
	}
	return catalog.Field{Name: name, In: in, Type: primary(schema), Required: required, Enum: enumText(schema.Enum), Description: plain(description)}
}

func (s spec) answer(op catalog.Operation, raw node) (string, []string, []string) {
	responses := child(raw, "responses")
	for _, code := range sortedKeys(responses) {
		if !strings.HasPrefix(code, "2") {
			continue
		}
		content := child(s.resolve(responses[code]), "content")
		schema := s.schema(child(content, "application/json")["schema"], nil)
		if list := onlyList(op, schema); list != "" {
			return list, schema.Properties[list].Items.Order, schema.Order
		}
		return "", schema.Order, schema.Order
	}
	return "", nil, nil
}

func onlyList(op catalog.Operation, schema *catalog.Schema) string {
	if _, hasID := schema.Properties["id"]; hasID || op.Method != "GET" {
		return ""
	}
	var collections []string
	for _, name := range schema.Order {
		if property := schema.Properties[name]; holdsRecords(property) || holdsRecords(property.Values) {
			collections = append(collections, name)
		}
	}
	if len(collections) != 1 || schema.Properties[collections[0]].Items == nil {
		return ""
	}
	return collections[0]
}

func holdsRecords(schema *catalog.Schema) bool {
	return schema != nil && schema.Items != nil && len(schema.Items.Properties) > 0
}

func markSingleRecords(operations []catalog.Operation) {
	lists := map[string]string{}
	for _, op := range operations {
		if op.Method == "GET" {
			lists[op.Path] = op.List
		}
	}
	for i, op := range operations {
		parent, last := path.Split(op.Path)
		if op.List == "" || !strings.HasPrefix(last, "{") {
			continue
		}
		if lists[strings.TrimSuffix(parent, "/")] == op.List {
			operations[i].OneRecord = true
		} else if !strings.HasPrefix(op.ID, "list") {
			operations[i].List = ""
			operations[i].ResponseFields = op.AnswerFields
		}
	}
}

func (s spec) resolve(value any) node {
	current, _ := value.(node)
	for current != nil {
		ref, ok := current["$ref"].(string)
		if !ok {
			return current
		}
		target := s.root
		for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
			target = child(target, part)
		}
		current = target
	}
	return node{}
}

func (s spec) schema(value any, trail []string) *catalog.Schema {
	raw, _ := value.(node)
	if ref, ok := raw["$ref"].(string); ok {
		if slices.Contains(trail, ref) {
			return &catalog.Schema{AllowsUnknownFields: true}
		}
		trail = append(slices.Clone(trail), ref)
		raw = s.resolve(raw)
	}
	out := &catalog.Schema{Type: types(raw["type"]), Description: plain(text(raw["description"]))}
	if raw["nullable"] == true && len(out.Type) > 0 {
		out.Type = append(out.Type, "null")
	}
	out.Order, _ = raw[propertyOrder].([]string)
	out.Format = text(raw["format"])
	if encoding := text(raw["contentEncoding"]); encoding != "" {
		out.Format = encoding
	}
	out.Enum, _ = raw["enum"].([]any)
	out.Required = texts(raw["required"])
	if constant, ok := raw["const"]; ok {
		out.Enum = []any{constant}
	}
	properties := child(raw, "properties")
	for _, name := range sortedKeys(properties) {
		if out.Properties == nil {
			out.Properties = map[string]*catalog.Schema{}
		}
		out.Properties[name] = s.schema(properties[name], trail)
	}
	if items, ok := raw["items"]; ok {
		out.Items = s.schema(items, trail)
	}
	switch extra := raw["additionalProperties"].(type) {
	case bool:
		out.AllowsUnknownFields = extra
	case node:
		out.AllowsUnknownFields = true
		out.Values = s.schema(extra, trail)
	}
	parts, _ := raw["allOf"].([]any)
	for _, part := range parts {
		merge(out, s.schema(part, trail))
	}
	for _, key := range []string{"oneOf", "anyOf"} {
		choices, _ := raw[key].([]any)
		for _, choice := range choices {
			out.AnyOf = append(out.AnyOf, s.schema(choice, trail))
		}
	}
	if len(out.Properties) == 0 && len(out.AnyOf) == 0 {
		out.AllowsUnknownFields = true
	}
	return out
}

func merge(into, from *catalog.Schema) {
	if len(into.Type) == 0 {
		into.Type = from.Type
	}
	if len(into.Enum) == 0 {
		into.Enum = from.Enum
	}
	if into.Description == "" {
		into.Description = from.Description
	}
	if into.Items == nil {
		into.Items = from.Items
	}
	if into.Values == nil {
		into.Values = from.Values
	}
	into.Required = append(into.Required, from.Required...)
	into.AnyOf = append(into.AnyOf, from.AnyOf...)
	into.AllowsUnknownFields = into.AllowsUnknownFields || (from.AllowsUnknownFields && len(from.Properties) > 0)
	for _, name := range from.Order {
		if !slices.Contains(into.Order, name) {
			into.Order = append(into.Order, name)
		}
	}
	for name, property := range from.Properties {
		if into.Properties == nil {
			into.Properties = map[string]*catalog.Schema{}
		}
		into.Properties[name] = property
	}
}

func primary(schema *catalog.Schema) string {
	for _, kind := range schema.Type {
		if kind != "null" {
			return kind
		}
	}
	if len(schema.AnyOf) > 0 {
		return "any"
	}
	if len(schema.Properties) > 0 {
		return "object"
	}
	return "any"
}

var (
	markdownLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	blankLines   = regexp.MustCompile(`\n{3,}`)
)

func plain(markdown string) string {
	return strings.TrimSpace(blankLines.ReplaceAllString(markdownLink.ReplaceAllString(markdown, "$1"), "\n\n"))
}

func child(parent node, key string) node {
	found, _ := parent[key].(node)
	return found
}

func text(value any) string {
	found, _ := value.(string)
	return strings.TrimSpace(found)
}

func texts(value any) []string {
	entries, _ := value.([]any)
	var found []string
	for _, entry := range entries {
		found = append(found, text(entry))
	}
	return found
}

func types(value any) []string {
	if single := text(value); single != "" {
		return []string{single}
	}
	return texts(value)
}

func enumText(values []any) []string {
	var found []string
	for _, value := range values {
		if value != nil {
			found = append(found, fmt.Sprint(value))
		}
	}
	return found
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func commandName(tag, operationID string) string {
	group := strings.Fields(strings.ToLower(tag))
	inGroup := map[string]bool{}
	for _, word := range group {
		inGroup[singular(word)] = true
	}
	var rest []string
	for _, word := range splitCamel(operationID) {
		if !inGroup[singular(word)] {
			rest = append(rest, word)
		}
	}
	if len(rest) == 0 {
		rest = splitCamel(operationID)
	}
	return strings.Join(group, "-") + " " + strings.Join(rest, "-")
}

func singular(word string) string {
	return strings.TrimSuffix(word, "s")
}

func splitCamel(name string) []string {
	var words []string
	start := 0
	runes := []rune(name)
	for i := 1; i <= len(runes); i++ {
		if i < len(runes) {
			lowerToUpper := unicode.IsLower(runes[i-1]) && unicode.IsUpper(runes[i])
			acronymEnd := i+1 < len(runes) && unicode.IsUpper(runes[i-1]) && unicode.IsUpper(runes[i]) && unicode.IsLower(runes[i+1])
			if !lowerToUpper && !acronymEnd {
				continue
			}
		}
		words = append(words, strings.ToLower(string(runes[start:i])))
		start = i
	}
	return words
}
