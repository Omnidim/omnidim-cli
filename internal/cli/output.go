package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"unicode/utf8"

	"github.com/Omnidim/omnidim-cli/internal/catalog"
	"github.com/Omnidim/omnidim-cli/internal/exit"
)

const (
	columnLimit = 6
	cellWidth   = 36
)

func (a *app) checkFields(op catalog.Operation) error {
	if len(op.ResponseFields) == 0 {
		return nil
	}
	for _, field := range a.fields {
		if !slices.Contains(op.ResponseFields, field) {
			return exit.Input(fmt.Sprintf("%s has no field %q", op.Command, field), "Fields: "+strings.Join(op.ResponseFields, ", "))
		}
	}
	return nil
}

func (a *app) print(op catalog.Operation, raw []byte) error {
	var answer any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if len(bytes.TrimSpace(raw)) == 0 {
		answer = map[string]any{}
	} else if err := decoder.Decode(&answer); err != nil {
		return fmt.Errorf("the API sent an answer that is not JSON: %w", err)
	}
	records, isList := listed(op, answer)
	if op.OneRecord && isList {
		if len(records) == 0 {
			return &exit.Error{Code: exit.APIError, Message: "nothing found with that id"}
		}
		if len(a.fields) > 0 || !a.json {
			answer, records, isList = records[0], nil, false
		}
	}
	if len(a.fields) > 0 {
		answer = pick(answer, records, isList, a.fields)
	}
	if a.json {
		return a.printJSON(answer)
	}
	if isList {
		return a.printTable(op, answer, records)
	}
	if record, ok := answer.(map[string]any); ok && len(record) > 0 {
		a.printRecord(record, 0)
	} else {
		a.note("Done.")
	}
	return nil
}

func (a *app) printJSON(value any) error {
	encoder := json.NewEncoder(a.Out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func listed(op catalog.Operation, answer any) ([]map[string]any, bool) {
	if object, ok := answer.(map[string]any); ok && op.List != "" {
		answer = object[op.List]
	}
	list, ok := answer.([]any)
	if !ok {
		return nil, false
	}
	return asRecords(list)
}

func asRecords(list []any) ([]map[string]any, bool) {
	records := make([]map[string]any, len(list))
	for i, item := range list {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, false
		}
		records[i] = record
	}
	return records, true
}

func pick(answer any, records []map[string]any, isList bool, fields []string) any {
	only := func(record map[string]any) map[string]any {
		kept := map[string]any{}
		for _, field := range fields {
			if value, ok := record[field]; ok {
				kept[field] = value
			}
		}
		return kept
	}
	if isList {
		kept := make([]any, len(records))
		for i, record := range records {
			kept[i] = only(record)
		}
		return kept
	}
	if record, ok := answer.(map[string]any); ok {
		return only(record)
	}
	return answer
}

func (a *app) printTable(op catalog.Operation, answer any, records []map[string]any) error {
	if len(records) == 0 {
		a.note("Nothing here yet.")
		a.printBeside(op, answer)
		return nil
	}
	columns := a.columns(op, records)
	table := tabwriter.NewWriter(a.Out, 0, 0, 2, ' ', 0)
	titles := make([]string, len(columns))
	for i, column := range columns {
		titles[i] = strings.ToUpper(strings.ReplaceAll(column, "_", " "))
	}
	fmt.Fprintln(table, strings.Join(titles, "\t"))
	for _, record := range records {
		cells := make([]string, len(columns))
		for i, column := range columns {
			cells[i] = shorten(strings.Join(strings.Fields(safe(scalar(record[column]))), " "), cellWidth)
		}
		fmt.Fprintln(table, strings.Join(cells, "\t"))
	}
	if err := table.Flush(); err != nil {
		return err
	}
	a.printBeside(op, answer)
	object, _ := answer.(map[string]any)
	if total, ok := object["total_records"].(json.Number); ok && total.String() != fmt.Sprint(len(records)) && op.HasField("query", "pageno") {
		a.note("\nShowing %d of %s. For more, add --pageno 2 or --pagesize 100.", len(records), total)
	}
	return nil
}

func (a *app) printBeside(op catalog.Operation, answer any) {
	object, ok := answer.(map[string]any)
	if !ok {
		return
	}
	beside := maps.Clone(object)
	for _, shown := range []string{op.List, "success", "total_records"} {
		delete(beside, shown)
	}
	maps.DeleteFunc(beside, func(_ string, value any) bool { return isEmpty(value) })
	if len(beside) > 0 {
		fmt.Fprintln(a.Out)
		a.printRecord(beside, 0)
	}
}

func isEmpty(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case map[string]any:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	}
	return false
}

func (a *app) columns(op catalog.Operation, records []map[string]any) []string {
	if len(a.fields) > 0 {
		return a.fields
	}
	var found []string
	for _, field := range op.ResponseFields {
		if len(found) < columnLimit && slices.ContainsFunc(records, func(record map[string]any) bool { return isUseful(record[field]) }) {
			found = append(found, field)
		}
	}
	if len(found) == 0 {
		for _, field := range slices.Sorted(maps.Keys(records[0])) {
			if len(found) < columnLimit && isUseful(records[0][field]) {
				found = append(found, field)
			}
		}
	}
	return found
}

func isUseful(value any) bool {
	switch typed := value.(type) {
	case string:
		return typed != ""
	case json.Number:
		return true
	}
	return false
}

func (a *app) printRecord(record map[string]any, depth int) {
	indent := strings.Repeat("  ", depth)
	for _, name := range slices.Sorted(maps.Keys(record)) {
		title := indent + strings.ReplaceAll(name, "_", " ") + ":"
		switch value := record[name].(type) {
		case nil:
		case map[string]any:
			if len(value) > 0 {
				fmt.Fprintln(a.Out, safe(title))
				a.printRecord(value, depth+1)
			}
		case []any:
			if len(value) > 0 {
				fmt.Fprintln(a.Out, safe(title))
				a.printItems(value, depth+1)
			}
		default:
			text := transcript(safe(scalar(value)))
			if strings.Contains(text, "\n") {
				text = "\n" + indent + "  " + strings.ReplaceAll(text, "\n", "\n"+indent+"  ")
			}
			if text != "" {
				fmt.Fprintln(a.Out, safe(title), text)
			}
		}
	}
}

func (a *app) printItems(items []any, depth int) {
	indent := strings.Repeat("  ", depth)
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			fmt.Fprintln(a.Out, indent+"-")
			a.printRecord(record, depth+1)
			continue
		}
		fmt.Fprintln(a.Out, indent+"- "+safe(scalar(item)))
	}
}

func transcript(text string) string {
	for _, tag := range []string{"<br/>", "<br />", "<br>"} {
		text = strings.ReplaceAll(text, tag, "\n")
	}
	return strings.TrimSpace(text)
}

func scalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "yes"
		}
		return "no"
	case map[string]any, []any:
		raw, _ := json.Marshal(typed)
		return string(raw)
	}
	return fmt.Sprint(value)
}

func shorten(text string, width int) string {
	if utf8.RuneCountInString(text) <= width {
		return text
	}
	return string([]rune(text)[:width-1]) + "…"
}
