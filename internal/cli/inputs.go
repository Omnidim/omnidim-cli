package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Omnidim/omnidim-cli/internal/api"
	"github.com/Omnidim/omnidim-cli/internal/catalog"
	"github.com/Omnidim/omnidim-cli/internal/exit"
)

type inputs struct {
	command *cobra.Command
	op      catalog.Operation
	flags   map[string]string
	data    string
}

type binary struct {
	name    string
	content []byte
}

func flagName(field string) string {
	return strings.ToLower(strings.ReplaceAll(strings.Trim(field, "_"), "_", "-"))
}

func addInputs(command *cobra.Command, op catalog.Operation) *inputs {
	in := &inputs{command: command, op: op, flags: map[string]string{}}
	taken := map[string]bool{"json": true, "fields": true, "dry-run": true, "yes": true, "data": true, "help": true, "version": true}
	for _, field := range op.Fields {
		if field.In == "path" {
			continue
		}
		name := flagName(field.Name)
		if taken[name] {
			name = field.In + "-" + name
		}
		taken[name] = true
		in.flags[field.In+" "+field.Name] = name
		help := usage(field)
		switch field.Type {
		case "boolean":
			command.Flags().Bool(name, false, help)
		case "array":
			command.Flags().StringArray(name, nil, help)
		default:
			command.Flags().String(name, "", help)
		}
	}
	if op.ContentType != "" {
		command.Flags().StringVar(&in.data, "data", "", "the whole request as JSON, @file.json, or - for standard input")
	}
	return in
}

func usage(field catalog.Field) string {
	first, _, _ := strings.Cut(field.Description, "\n\n")
	help := shorten(strings.Join(strings.Fields(first), " "), 160)
	if field.Required {
		help = "(required) " + help
	}
	if len(field.Enum) > 0 {
		help += " One of: " + strings.Join(field.Enum, ", ")
	}
	switch {
	case field.Secret:
		help += " Give @file or -, so it stays out of your shell history."
	case field.Base64 || field.Binary:
		help += " Give a file path."
	case field.Type == "array" && field.ItemType == "object":
		help += " Give JSON, @file.json or @file.csv."
	case field.Type == "array":
		help += " Repeat the flag for more than one."
	case field.Type == "object":
		help += " Give JSON or @file.json."
	}
	return strings.ReplaceAll(strings.TrimSpace(help), "`", "'")
}

func (in *inputs) changed(field catalog.Field) (string, bool) {
	name := in.flags[field.In+" "+field.Name]
	return name, name != "" && in.command.Flags().Changed(name)
}

func (in *inputs) fillQueryAndHeaders(request *api.Request) error {
	for _, field := range in.op.Fields {
		if field.In != "query" && field.In != "header" {
			continue
		}
		name, given := in.changed(field)
		if !given {
			if field.Required && field.Name != "Idempotency-Key" {
				return exit.Input("missing --"+name, "")
			}
			continue
		}
		values := []string{in.command.Flags().Lookup(name).Value.String()}
		if field.Type == "array" {
			values, _ = in.command.Flags().GetStringArray(name)
		}
		for _, value := range values {
			if field.Type != "array" {
				if _, err := typed(field, value); err != nil {
					return err
				}
			}
			if field.In == "header" {
				request.Headers[field.Name] = value
			} else {
				request.Query.Add(field.Name, value)
			}
		}
	}
	return nil
}

func (in *inputs) body(stdin io.Reader) (map[string]any, error) {
	body := map[string]any{}
	if in.data != "" {
		text := in.data
		if strings.HasPrefix(text, "@") || text == "-" {
			raw, err := readInput(text, stdin)
			if err != nil {
				return nil, err
			}
			text = string(raw)
		}
		value, err := parseJSON(text)
		if err != nil {
			return nil, exit.Input("--data is not valid JSON: "+err.Error(), "")
		}
		object, ok := value.(map[string]any)
		if !ok {
			return nil, exit.Input("--data must be a JSON object", "")
		}
		body = object
	}
	for _, field := range in.op.FieldsIn("body") {
		name, given := in.changed(field)
		if !given {
			continue
		}
		value, err := in.value(field, name, stdin)
		if err != nil {
			return nil, err
		}
		body[field.Name] = value
	}
	return body, nil
}

func (in *inputs) value(field catalog.Field, name string, stdin io.Reader) (any, error) {
	if field.Type == "array" {
		values, _ := in.command.Flags().GetStringArray(name)
		return list(field, name, values, stdin)
	}
	text := in.command.Flags().Lookup(name).Value.String()
	switch {
	case field.Secret:
		if !strings.HasPrefix(text, "@") && text != "-" {
			return nil, exit.Input("--"+name+" is a secret: give @file, or - to read it from standard input", "A secret typed in a command stays in your shell history.")
		}
		raw, err := readInput(text, stdin)
		return strings.TrimSpace(string(raw)), err
	case field.Base64 || field.Binary:
		path := strings.TrimPrefix(strings.TrimPrefix(text, "fileb://"), "@")
		raw, err := readInput("@"+path, stdin)
		if field.Binary {
			return binary{filepath.Base(path), raw}, err
		}
		return base64.StdEncoding.EncodeToString(raw), err
	case field.Type == "object":
		if strings.HasPrefix(text, "@") {
			raw, err := readInput(text, stdin)
			if err != nil {
				return nil, err
			}
			text = string(raw)
		}
		value, err := parseJSON(text)
		if err != nil {
			return nil, exit.Input("--"+name+" is not valid JSON: "+err.Error(), "")
		}
		return value, nil
	case field.Type == "string" && len(field.Enum) == 0:
		return textOrFile(text, stdin)
	}
	return typed(field, text)
}

func textOrFile(text string, stdin io.Reader) (string, error) {
	if path, ok := strings.CutPrefix(text, "fileb://"); ok {
		raw, err := readInput("@"+path, stdin)
		return base64.StdEncoding.EncodeToString(raw), err
	}
	if len(text) > 1 && text[0] == '@' {
		raw, err := readInput(text, stdin)
		if err != nil {
			return "", exit.Input(err.Error(), "A value that starts with @ names a file. To send such text as it is, use --data.")
		}
		return strings.TrimSuffix(string(raw), "\n"), nil
	}
	return text, nil
}

func list(field catalog.Field, name string, values []string, stdin io.Reader) (any, error) {
	if len(values) == 1 {
		text := values[0]
		if strings.HasPrefix(text, "@") {
			raw, err := readInput(text, stdin)
			if err != nil {
				return nil, err
			}
			if strings.EqualFold(filepath.Ext(text), ".csv") {
				return rows(raw)
			}
			text = string(raw)
		}
		if field.ItemType == "object" || strings.HasPrefix(strings.TrimSpace(text), "[") {
			value, err := parseJSON(text)
			if err != nil {
				return nil, exit.Input("--"+name+" is not valid JSON: "+err.Error(), "")
			}
			return value, nil
		}
	}
	items := make([]any, len(values))
	for i, text := range values {
		item, err := typed(catalog.Field{Name: field.Name, Type: field.ItemType}, text)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func rows(raw []byte) (any, error) {
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\ufeff"))))
	records, err := reader.ReadAll()
	if err != nil {
		return nil, exit.Input("the CSV file cannot be read: "+err.Error(), "")
	}
	if len(records) < 2 {
		return nil, exit.Input("the CSV file needs a header row and at least one more row", "")
	}
	header := records[0]
	list := make([]any, 0, len(records)-1)
	for _, record := range records[1:] {
		row := map[string]any{}
		for i, cell := range record {
			row[strings.TrimSpace(header[i])] = cell
		}
		list = append(list, row)
	}
	return list, nil
}

func readInput(source string, stdin io.Reader) ([]byte, error) {
	if source == "-" {
		return io.ReadAll(stdin)
	}
	raw, err := os.ReadFile(strings.TrimPrefix(source, "@"))
	if err != nil {
		return nil, exit.Input("cannot read the file: "+err.Error(), "")
	}
	return raw, nil
}

func parseJSON(text string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("there is extra text after the JSON")
	}
	return value, nil
}

func typed(field catalog.Field, text string) (any, error) {
	wrong := func(kind string) error {
		return exit.Input(fmt.Sprintf("%s must be %s, not %q", flagName(field.Name), kind, text), "")
	}
	if len(field.Enum) > 0 && !contains(field.Enum, text) {
		return nil, wrong("one of " + strings.Join(field.Enum, ", "))
	}
	switch field.Type {
	case "integer":
		if _, err := strconv.ParseInt(text, 10, 64); err != nil {
			return nil, wrong("a whole number")
		}
		return json.Number(text), nil
	case "number":
		value, err := parseJSON(text)
		if _, ok := value.(json.Number); err != nil || !ok {
			return nil, wrong("a number")
		}
		return value, nil
	case "boolean":
		value, err := strconv.ParseBool(text)
		if err != nil {
			return nil, wrong("true or false")
		}
		return value, nil
	case "any":
		if value, err := parseJSON(text); err == nil {
			return value, nil
		}
	}
	return text, nil
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func encode(op catalog.Operation, body map[string]any) ([]byte, string, error) {
	if op.ContentType != "multipart/form-data" {
		raw, err := json.Marshal(body)
		return raw, "application/json", err
	}
	var buffer bytes.Buffer
	form := multipart.NewWriter(&buffer)
	for name, value := range body {
		if file, ok := value.(binary); ok {
			part, err := form.CreateFormFile(name, file.name)
			if err != nil {
				return nil, "", err
			}
			if _, err := part.Write(file.content); err != nil {
				return nil, "", err
			}
			continue
		}
		if err := form.WriteField(name, fmt.Sprint(value)); err != nil {
			return nil, "", err
		}
	}
	if err := form.Close(); err != nil {
		return nil, "", err
	}
	return buffer.Bytes(), form.FormDataContentType(), nil
}
