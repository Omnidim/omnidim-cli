package validate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Omnidim/omnidim-cli/internal/catalog"
)

func TestBody(t *testing.T) {
	loaded, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		operation, body string
		valid           bool
	}{
		"a call":              {"dispatchCall", `{"agent_id":1,"to_number":"+15551234567"}`, true},
		"free call context":   {"dispatchCall", `{"agent_id":1,"to_number":"+15551234567","call_context":{"anything":{"nested":1}}}`, true},
		"missing number":      {"dispatchCall", `{"agent_id":1}`, false},
		"text for a number":   {"dispatchCall", `{"agent_id":"abc","to_number":"+15551234567"}`, false},
		"unknown field":       {"dispatchCall", `{"agent_id":1,"to_number":"+15551234567","colour":"red"}`, false},
		"part of an update":   {"updateAgent", `{"name":"x"}`, true},
		"unknown nested name": {"updateAgent", `{"voice":{"providr":"x"}}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			op, ok := loaded.Find(c.operation)
			if !ok {
				t.Fatalf("no operation %s", c.operation)
			}
			schema, err := catalog.RequestSchema(op.ID)
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			decoder := json.NewDecoder(strings.NewReader(c.body))
			decoder.UseNumber()
			if err := decoder.Decode(&body); err != nil {
				t.Fatal(err)
			}
			if problems := Body(schema, body); (len(problems) == 0) != c.valid {
				t.Fatalf("valid %v, problems %v", c.valid, problems)
			}
		})
	}
}
