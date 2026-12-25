package main

import (
	"slices"
	"testing"
)

const small = `
openapi: 3.1.0
info: {version: "1"}
paths:
  /agents/{agent_id}/versions:
    get:
      tags: [Agents]
      operationId: listAgentVersions
      parameters: [{name: agent_id, in: path, required: true, schema: {type: integer}}]
      responses:
        "200":
          content:
            application/json:
              schema:
                properties:
                  versions:
                    type: array
                    items: {type: object, properties: {number: {type: integer}, author: {type: string}}}
  /agents:
    post:
      tags: [Agents]
      operationId: createAgent
      requestBody:
        content:
          application/json:
            schema:
              allOf:
                - {type: object, required: [name], properties: {name: {type: string}}}
                - {type: object, properties: {parent: {$ref: "#/components/schemas/Loop"}}}
components:
  schemas:
    Loop: {type: object, properties: {inner: {$ref: "#/components/schemas/Loop"}}}
`

func TestTheSpecBecomesCommands(t *testing.T) {
	built, schemas, err := build([]byte(small))
	if err != nil {
		t.Fatal(err)
	}
	create, _ := built.Find("createAgent")
	versions, _ := built.Find("listAgentVersions")
	if create.Command != "agents create" || versions.Command != "agents list-versions" {
		t.Fatalf("named %q and %q", create.Command, versions.Command)
	}
	if want := []string{"number", "author"}; !slices.Equal(versions.ResponseFields, want) {
		t.Fatalf("fields %v, want the order in the spec %v", versions.ResponseFields, want)
	}
	if !slices.Equal(schemas["createAgent"].Required, []string{"name"}) || schemas["createAgent"].Properties["parent"] == nil {
		t.Fatalf("schema %+v", schemas["createAgent"])
	}
}

func TestTwoOperationsWithOneNameFailTheBuild(t *testing.T) {
	clash := `
paths:
  /a: {get: {tags: [Agents], operationId: listAgent}}
  /b: {get: {tags: [Agents], operationId: listAgents}}
`
	if _, _, err := build([]byte(clash)); err == nil {
		t.Fatal("two operations share a command")
	}
}
