package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whoreallylovesme/autoresearch/internal/config"
	"github.com/whoreallylovesme/autoresearch/internal/knowledge"
	"github.com/whoreallylovesme/autoresearch/internal/provider"
	"github.com/whoreallylovesme/autoresearch/internal/research"
)

type toolSchemaContract struct {
	Type                 string                          `json:"type"`
	Required             []string                        `json:"required"`
	Properties           map[string]toolPropertyContract `json:"properties"`
	AdditionalProperties *bool                           `json:"additionalProperties"`
}

type toolPropertyContract struct {
	Type  string                `json:"type"`
	Enum  []string              `json:"enum"`
	Items *toolPropertyContract `json:"items"`
}

func TestFindingToolSchemasMatchCitationHandlers(t *testing.T) {
	configuration := loadConfig(t)
	configuration.Runtime.DataDir = t.TempDir()
	runtime, err := research.NewPersistent(configuration, research.DemoFactory())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})

	findingAgent, findingDefinition := toolDefinitionFor(t, runtime, "submit_finding")
	criticismAgent, criticismDefinition := toolDefinitionFor(t, runtime, "submit_criticism")
	paperID := searchPaperForToolSchema(t, runtime, findingAgent)

	for _, test := range []struct {
		name       string
		agentID    string
		definition provider.ToolDefinition
	}{
		{name: "submit_finding", agentID: findingAgent, definition: findingDefinition},
		{name: "submit_criticism", agentID: criticismAgent, definition: criticismDefinition},
	} {
		t.Run(test.name, func(t *testing.T) {
			summary := test.name + " citation contract"
			arguments, err := json.Marshal(map[string]any{
				"task_id":    "schema-contract",
				"summary":    summary,
				"evidence":   []string{"paper excerpt"},
				"paper_id":   paperID,
				"claim_type": knowledge.ClaimFromPaper,
				"page":       "12",
				"section":    "Results",
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := runtime.Execute(context.Background(), test.agentID, test.name, arguments); err != nil {
				t.Fatalf("Execute(%s) error = %v", test.name, err)
			}
			assertStoredCitationClaim(t, runtime, findingAgent, paperID, summary, test.agentID)

			schema := decodeToolSchema(t, test.definition)
			assertSchemaPropertyType(t, schema, "paper_id", "string")
			assertSchemaPropertyType(t, schema, "claim_type", "string")
			assertSchemaPropertyType(t, schema, "page", "string")
			assertSchemaPropertyType(t, schema, "section", "string")
			assertStringSet(t, "claim_type enum", schema.Properties["claim_type"].Enum,
				knowledge.ClaimFromPaper, knowledge.ClaimInterpretation, knowledge.ClaimVerified, knowledge.ClaimNegative)
			assertStringSet(t, "required", schema.Required, "task_id", "summary")
			assertSchemaPropertyType(t, schema, "evidence", "array")
			if schema.Properties["evidence"].Items == nil || schema.Properties["evidence"].Items.Type != "string" {
				t.Fatalf("evidence items = %#v, want string schema", schema.Properties["evidence"].Items)
			}
			if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
				t.Fatalf("additionalProperties = %#v, want false", schema.AdditionalProperties)
			}
			description := strings.ToLower(test.definition.Description)
			for _, fragment := range []string{"claim_type", "page", "section", "paper_id", "require"} {
				if !strings.Contains(description, fragment) {
					t.Errorf("%s description %q does not explain %q dependency", test.name, test.definition.Description, fragment)
				}
			}
		})
	}
}

func TestFindingToolsRejectCitationMetadataWithoutPaperID(t *testing.T) {
	configuration := loadConfig(t)
	configuration.Runtime.DataDir = t.TempDir()
	runtime, err := research.NewPersistent(configuration, research.DemoFactory())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})

	findingAgent, _ := toolDefinitionFor(t, runtime, "submit_finding")
	criticismAgent, _ := toolDefinitionFor(t, runtime, "submit_criticism")
	paperID := searchPaperForToolSchema(t, runtime, findingAgent)
	for _, tool := range []struct {
		name    string
		agentID string
		kind    string
	}{
		{name: "submit_finding", agentID: findingAgent, kind: "finding"},
		{name: "submit_criticism", agentID: criticismAgent, kind: "criticism"},
	} {
		for _, field := range []struct {
			name  string
			value string
		}{
			{name: "claim_type", value: knowledge.ClaimInterpretation},
			{name: "page", value: "12"},
			{name: "section", value: "Results"},
		} {
			t.Run(tool.name+"/without_paper_id/"+field.name, func(t *testing.T) {
				beforeClaims := len(readClaimsForToolSchema(t, runtime, findingAgent, paperID))
				beforeFindings := len(runtime.Findings())
				arguments := map[string]any{
					"task_id":  "schema-contract",
					"summary":  tool.name + " missing paper " + field.name,
					"evidence": []string{"paper excerpt"},
				}
				arguments[field.name] = field.value
				encoded, err := json.Marshal(arguments)
				if err != nil {
					t.Fatal(err)
				}
				_, err = runtime.Execute(context.Background(), tool.agentID, tool.name, encoded)
				if err == nil {
					t.Errorf("Execute(%s) accepted %s without paper_id", tool.name, field.name)
				} else {
					for _, fragment := range []string{"paper_id", field.name} {
						if !strings.Contains(err.Error(), fragment) {
							t.Errorf("Execute(%s) error = %q, want actionable mention of %q", tool.name, err, fragment)
						}
					}
				}
				if claims := readClaimsForToolSchema(t, runtime, findingAgent, paperID); len(claims) != beforeClaims {
					t.Errorf("persisted claims after rejection = %d, want %d", len(claims), beforeClaims)
				}
				if findings := runtime.Findings(); len(findings) != beforeFindings {
					t.Errorf("persisted findings after rejection = %d, want %d", len(findings), beforeFindings)
				}
			})
		}

		t.Run(tool.name+"/ordinary_paperless", func(t *testing.T) {
			beforeClaims := len(readClaimsForToolSchema(t, runtime, findingAgent, paperID))
			beforeFindings := len(runtime.Findings())
			summary := tool.name + " ordinary paperless"
			arguments, err := json.Marshal(map[string]any{
				"task_id":  "schema-contract",
				"summary":  summary,
				"evidence": []string{"ordinary evidence"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := runtime.Execute(context.Background(), tool.agentID, tool.name, arguments); err != nil {
				t.Fatalf("Execute(%s) rejected ordinary paperless input: %v", tool.name, err)
			}
			if claims := readClaimsForToolSchema(t, runtime, findingAgent, paperID); len(claims) != beforeClaims {
				t.Fatalf("paperless input persisted claims = %d, want %d", len(claims), beforeClaims)
			}
			findings := runtime.Findings()
			if len(findings) != beforeFindings+1 {
				t.Fatalf("findings after paperless input = %d, want %d", len(findings), beforeFindings+1)
			}
			finding := findings[len(findings)-1]
			if finding.Summary != summary || finding.Kind != tool.kind || finding.AgentID != tool.agentID || !slices.Equal(finding.Evidence, []string{"ordinary evidence"}) {
				t.Fatalf("paperless finding = %#v", finding)
			}
		})
	}
}

func TestReprioritizeTaskSchemaMatchesHandler(t *testing.T) {
	configuration := loadConfig(t)
	chiefStarted := make(chan struct{})
	var chiefOnce sync.Once
	runtime, err := research.New(configuration, func(_ string, agentConfig config.AgentConfig) (provider.Provider, error) {
		if agentConfig.Role == "chief-scientist" {
			return provider.NewMockHandler(func(ctx context.Context, _ provider.Request) (provider.Response, error) {
				chiefOnce.Do(func() { close(chiefStarted) })
				<-ctx.Done()
				return provider.Response{}, ctx.Err()
			}), nil
		}
		return provider.NewMockHandler(func(context.Context, provider.Request) (provider.Response, error) {
			return provider.Response{Content: "schema test worker result"}, nil
		}), nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runtime.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("Run() error = %v, want context cancellation", err)
		}
	}()
	select {
	case <-chiefStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("chief did not start")
	}

	createArguments, err := json.Marshal(map[string]any{
		"task_id":         "schema-priority",
		"title":           "Schema priority",
		"description":     "Exercise the existing reprioritization handler",
		"role":            "baby-scientist",
		"priority":        1,
		"idempotency_key": "schema-priority",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Execute(ctx, "chief", "create_task", createArguments); err != nil {
		t.Fatalf("Execute(create_task) error = %v", err)
	}
	_, definition := toolDefinitionFor(t, runtime, "reprioritize_task")
	if _, err := runtime.Execute(ctx, "chief", "reprioritize_task", json.RawMessage(`{"task_id":"schema-priority","priority":17}`)); err != nil {
		t.Fatalf("Execute(reprioritize_task) error = %v", err)
	}
	found := false
	for _, task := range runtime.Tasks() {
		if task.ID == "schema-priority" {
			found = true
			if task.Priority != 17 {
				t.Fatalf("reprioritized priority = %d, want 17", task.Priority)
			}
			break
		}
	}
	if !found {
		t.Fatal("created task is missing")
	}

	schema := decodeToolSchema(t, definition)
	assertStringSet(t, "required", schema.Required, "task_id", "priority")
	assertSchemaPropertyType(t, schema, "task_id", "string")
	assertSchemaPropertyType(t, schema, "priority", "integer")
	if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Fatalf("additionalProperties = %#v, want false", schema.AdditionalProperties)
	}
}

func toolDefinitionFor(t *testing.T, runtime *research.Runtime, name string) (string, provider.ToolDefinition) {
	t.Helper()
	for _, agent := range runtime.Agents() {
		for _, definition := range runtime.Definitions(agent.ID) {
			if definition.Name == name {
				return agent.ID, definition
			}
		}
	}
	t.Fatalf("tool %s is not advertised by any configured agent", name)
	return "", provider.ToolDefinition{}
}

func decodeToolSchema(t *testing.T, definition provider.ToolDefinition) toolSchemaContract {
	t.Helper()
	var schema toolSchemaContract
	if err := json.Unmarshal(definition.Parameters, &schema); err != nil {
		t.Fatalf("decode %s schema: %v", definition.Name, err)
	}
	if schema.Type != "object" {
		t.Fatalf("%s schema type = %q, want object", definition.Name, schema.Type)
	}
	return schema
}

func assertSchemaPropertyType(t *testing.T, schema toolSchemaContract, name, expected string) {
	t.Helper()
	property, ok := schema.Properties[name]
	if !ok {
		t.Fatalf("schema property %s is missing; properties = %#v", name, schema.Properties)
	}
	if property.Type != expected {
		t.Fatalf("schema property %s type = %q, want %q", name, property.Type, expected)
	}
}

func assertStringSet(t *testing.T, name string, actual []string, expected ...string) {
	t.Helper()
	actual = append([]string(nil), actual...)
	expected = append([]string(nil), expected...)
	slices.Sort(actual)
	slices.Sort(expected)
	if !slices.Equal(actual, expected) {
		t.Fatalf("%s = %#v, want %#v", name, actual, expected)
	}
}

func searchPaperForToolSchema(t *testing.T, runtime *research.Runtime, agentID string) string {
	t.Helper()
	result, err := runtime.Execute(context.Background(), agentID, "search_papers", json.RawMessage(`{"query":"AutoGen","limit":1}`))
	if err != nil {
		t.Fatalf("Execute(search_papers) error = %v", err)
	}
	var response struct {
		Papers []struct {
			ID string `json:"id"`
		} `json:"papers"`
	}
	if err := json.Unmarshal(result, &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Papers) != 1 || response.Papers[0].ID == "" {
		t.Fatalf("search papers = %#v, want one paper with an ID", response.Papers)
	}
	return response.Papers[0].ID
}

func assertStoredCitationClaim(t *testing.T, runtime *research.Runtime, agentID, paperID, summary, author string) {
	t.Helper()
	claims := readClaimsForToolSchema(t, runtime, agentID, paperID)
	for _, claim := range claims {
		if claim.Text != summary {
			continue
		}
		if claim.PaperID != paperID || claim.Type != knowledge.ClaimFromPaper || claim.Page != "12" || claim.Section != "Results" || claim.Author != author || !slices.Contains(claim.Evidence, "paper excerpt") {
			t.Fatalf("stored claim = %#v", claim)
		}
		return
	}
	t.Fatalf("stored claims do not contain %q: %#v", summary, claims)
}

func readClaimsForToolSchema(t *testing.T, runtime *research.Runtime, agentID, paperID string) []knowledge.Claim {
	t.Helper()
	result, err := runtime.Execute(context.Background(), agentID, "read_paper", json.RawMessage(`{"paper_id":`+strconv.Quote(paperID)+`}`))
	if err != nil {
		t.Fatalf("Execute(read_paper) error = %v", err)
	}
	var response struct {
		Claims []knowledge.Claim `json:"claims"`
	}
	if err := json.Unmarshal(result, &response); err != nil {
		t.Fatal(err)
	}
	return response.Claims
}
