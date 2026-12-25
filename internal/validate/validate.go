package validate

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Omnidim/omnidim-cli/internal/catalog"
)

func Body(schema *catalog.Schema, body map[string]any) []string {
	return check(schema, body, "")
}

func check(schema *catalog.Schema, value any, path string) []string {
	if len(schema.AnyOf) > 0 {
		return checkChoices(schema, value, path)
	}
	return checkOne(schema, value, path)
}

func checkChoices(schema *catalog.Schema, value any, path string) []string {
	var closest []string
	for i, choice := range schema.AnyOf {
		problems := check(choice, value, path)
		if len(problems) == 0 {
			closest = nil
			break
		}
		if i == 0 || len(problems) < len(closest) {
			closest = problems
		}
	}
	if len(schema.Properties) == 0 {
		return closest
	}
	return withoutUnknown(append(closest, checkOne(schema, value, path)...), schema)
}

func withoutUnknown(problems []string, schema *catalog.Schema) []string {
	known := map[string]bool{}
	collect(schema, known)
	return slices.DeleteFunc(problems, func(problem string) bool {
		name, isUnknown := strings.CutPrefix(problem, unknownPrefix)
		if !isUnknown {
			return false
		}
		name = name[strings.LastIndex(name, ".")+1:]
		return known[name]
	})
}

func collect(schema *catalog.Schema, into map[string]bool) {
	for name := range schema.Properties {
		into[name] = true
	}
	for _, choice := range schema.AnyOf {
		collect(choice, into)
	}
}

const unknownPrefix = "unknown field "

func checkOne(schema *catalog.Schema, value any, path string) []string {
	if len(schema.Type) > 0 && !slices.ContainsFunc(schema.Type, func(kind string) bool { return matches(kind, value) }) {
		return []string{fmt.Sprintf("%s must be %s, not %s", label(path), strings.Join(schema.Type, " or "), describe(value))}
	}
	if len(schema.Enum) > 0 && value != nil && !slices.ContainsFunc(schema.Enum, func(allowed any) bool { return fmt.Sprint(allowed) == fmt.Sprint(value) }) {
		return []string{fmt.Sprintf("%s must be one of: %s", label(path), join(schema.Enum))}
	}
	var problems []string
	switch typed := value.(type) {
	case map[string]any:
		for _, name := range schema.Required {
			if _, ok := typed[name]; !ok {
				problems = append(problems, "missing "+child(path, name))
			}
		}
		for name, inner := range typed {
			if property, ok := schema.Properties[name]; ok {
				problems = append(problems, check(property, inner, child(path, name))...)
			} else if !schema.AllowsUnknownFields {
				problems = append(problems, unknownPrefix+child(path, name))
			}
		}
		slices.Sort(problems)
		problems = slices.Compact(problems)
	case []any:
		if schema.Items != nil {
			for i, inner := range typed {
				problems = append(problems, check(schema.Items, inner, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
	}
	return problems
}

func matches(kind string, value any) bool {
	switch typed := value.(type) {
	case nil:
		return kind == "null"
	case string:
		return kind == "string"
	case bool:
		return kind == "boolean"
	case json.Number:
		if kind == "number" {
			return true
		}
		number, err := typed.Float64()
		return kind == "integer" && err == nil && number == math.Trunc(number)
	case map[string]any:
		return kind == "object"
	case []any:
		return kind == "array"
	}
	return false
}

func describe(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case string:
		return "text"
	case bool:
		return "true or false"
	case json.Number:
		return "a number"
	case map[string]any:
		return "an object"
	}
	return "a list"
}

func label(path string) string {
	if path == "" {
		return "the request body"
	}
	return path
}

func child(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func join(values []any) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = fmt.Sprint(value)
	}
	return strings.Join(parts, ", ")
}
