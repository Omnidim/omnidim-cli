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

const beside = `
paths:
  /providers/all:
    get:
      tags: [Providers]
      operationId: listAllProviders
      responses:
        "200":
          content:
            application/json:
              schema:
                properties:
                  services:
                    type: object
                    additionalProperties: {type: array, items: {type: object, properties: {id: {type: integer}}}}
                  voices: {type: array, items: {type: object, properties: {id: {type: integer}}}}
                  total_voices: {type: integer}
  /voices:
    get:
      tags: [Providers]
      operationId: listVoices
      responses:
        "200":
          content:
            application/json:
              schema:
                properties:
                  voices: {type: array, items: {type: object, properties: {id: {type: integer}}}}
                  filters_applied: {type: object, additionalProperties: true}
                  total_records: {type: integer}
`

func TestAReplyWithTwoCollectionsKeepsEveryTopLevelField(t *testing.T) {
	built, _, err := build([]byte(beside))
	if err != nil {
		t.Fatal(err)
	}
	all, _ := built.Find("listAllProviders")
	if want := []string{"services", "voices", "total_voices"}; all.List != "" || !slices.Equal(all.ResponseFields, want) {
		t.Fatalf("list %q fields %v, want no list and fields %v", all.List, all.ResponseFields, want)
	}
	voices, _ := built.Find("listVoices")
	if voices.List != "voices" {
		t.Fatalf("list %q, want the records beside a plain object to stay the list", voices.List)
	}
}
