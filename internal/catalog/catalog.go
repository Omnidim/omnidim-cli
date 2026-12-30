package catalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

type Field struct {
	Name        string   `json:"name"`
	In          string   `json:"in"`
	Type        string   `json:"type"`
	ItemType    string   `json:"item_type,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Description string   `json:"description,omitempty"`
	Secret      bool     `json:"secret,omitempty"`
	Base64      bool     `json:"base64,omitempty"`
	Binary      bool     `json:"binary,omitempty"`
}

type Operation struct {
	ID             string   `json:"id"`
	Command        string   `json:"command,omitempty"`
	Method         string   `json:"method"`
	Path           string   `json:"path"`
	Tag            string   `json:"tag"`
	Title          string   `json:"title"`
	Description    string   `json:"description,omitempty"`
	ReadOnly       bool     `json:"read_only,omitempty"`
	ContentType    string   `json:"content_type,omitempty"`
	Fields         []Field  `json:"fields,omitempty"`
	ResponseFields []string `json:"response_fields,omitempty"`
	AnswerFields   []string `json:"-"`
	List           string   `json:"list,omitempty"`
	OneRecord      bool     `json:"one_record,omitempty"`
}

func (o Operation) Deletes() bool { return o.Method == http.MethodDelete }

func (o Operation) FieldsIn(location string) []Field {
	var found []Field
	for _, f := range o.Fields {
		if f.In == location {
			found = append(found, f)
		}
	}
	return found
}

func (o Operation) HasField(location, name string) bool {
	for _, f := range o.FieldsIn(location) {
		if f.Name == name {
			return true
		}
	}
	return false
}

type Schema struct {
	Type                []string           `json:"type,omitempty"`
	Properties          map[string]*Schema `json:"properties,omitempty"`
	Required            []string           `json:"required,omitempty"`
	Items               *Schema            `json:"items,omitempty"`
	Enum                []any              `json:"enum,omitempty"`
	AnyOf               []*Schema          `json:"any_of,omitempty"`
	Format              string             `json:"format,omitempty"`
	AllowsUnknownFields bool               `json:"allows_unknown_fields,omitempty"`
	Description         string             `json:"description,omitempty"`
	Order               []string           `json:"-"`
	Values              *Schema            `json:"-"`
}

type Catalog struct {
	SpecVersion string      `json:"spec_version"`
	SpecSHA256  string      `json:"spec_sha256"`
	Operations  []Operation `json:"operations"`
}

//go:embed data
var data embed.FS

func Load() (*Catalog, error) {
	raw, err := data.ReadFile("data/catalog.json")
	if err != nil {
		return nil, fmt.Errorf("read the built-in API catalog: %w", err)
	}
	var c Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("parse the built-in API catalog: %w", err)
	}
	return &c, nil
}

func (c *Catalog) Find(id string) (Operation, bool) {
	for _, op := range c.Operations {
		if strings.EqualFold(op.ID, id) {
			return op, true
		}
	}
	return Operation{}, false
}

func RequestSchema(operationID string) (*Schema, error) {
	raw, err := data.ReadFile("data/schemas/" + operationID + ".json")
	if err != nil {
		return nil, fmt.Errorf("no request schema for %s: %w", operationID, err)
	}
	var s Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("parse the request schema for %s: %w", operationID, err)
	}
	return &s, nil
}
