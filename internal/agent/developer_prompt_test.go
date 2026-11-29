package agent_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/whoreallylovesme/autoresearch/internal/agent"
	"github.com/whoreallylovesme/autoresearch/internal/config"
	"github.com/whoreallylovesme/autoresearch/internal/provider"
)

func TestDeveloperPromptIsFirstSystemMessage(t *testing.T) {
	configuration, err := config.Load(filepath.Join("..", "..", "configs", "autoresearch.yaml"))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	var developer config.AgentConfig
	found := false
	for _, candidate := range configuration.Agents {
		if candidate.Role == "developer" {
			developer = candidate
			found = true
			break
		}
	}
	if !found {
		t.Fatal("developer agent not found")
	}

	model := provider.NewMock(provider.Response{Content: "done"})
	runner := agent.New("developer-contract", developer, model, nil, 1)
	if _, err := runner.Execute(context.Background(), agent.Assignment{Objective: "implement the requested change"}); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	requests := model.Requests()
	if len(requests) != 1 || len(requests[0].Messages) == 0 {
		t.Fatalf("requests = %#v", requests)
	}
	first := requests[0].Messages[0]
	if first.Role != "system" {
		t.Fatalf("first message role = %q, want system", first.Role)
	}
	if first.Content != developer.Prompt.Content {
		t.Fatal("first system message does not contain the loaded developer prompt")
	}
	if !strings.Contains(strings.ToLower(first.Content), "before editing") {
		t.Fatal("delivered developer prompt lacks inspection-before-editing guidance")
	}
}
