package research_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/whoreallylovesme/autoresearch/internal/config"
	"github.com/whoreallylovesme/autoresearch/internal/provider"
	"github.com/whoreallylovesme/autoresearch/internal/research"
)

func TestRunPopulatesChiefAssignmentAndPreservesCustomPrompt(t *testing.T) {
	configuration := loadConfig(t)
	configuration.Task.Objective = "captured objective"
	configuration.Task.Restrictions = "captured restrictions"
	configuration.Task.CompletionCriteria = "captured completion criteria"
	configuration.Task.Deliverables = []string{"captured-report", "captured-metrics"}
	configuration.Chief.Prompt.Content = "custom Chief prompt must remain first"

	providerErr := errors.New("stop after capturing the Chief request")
	var chief *provider.MockProvider
	factory := func(_ string, agentConfig config.AgentConfig) (provider.Provider, error) {
		if agentConfig.Role != "chief-scientist" {
			return provider.NewMock(), nil
		}
		chief = provider.NewMockHandler(func(context.Context, provider.Request) (provider.Response, error) {
			return provider.Response{}, providerErr
		})
		return chief, nil
	}
	runtime, err := research.New(configuration, factory)
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.Run(context.Background()); !errors.Is(err, providerErr) {
		t.Fatalf("Run() error = %v, want captured provider error", err)
	}

	requests := chief.Requests()
	if len(requests) != 1 {
		t.Fatalf("Chief requests = %d, want 1", len(requests))
	}
	messages := requests[0].Messages
	if len(messages) < 2 || messages[0].Role != "system" || messages[0].Content != configuration.Chief.Prompt.Content {
		t.Fatalf("first message does not preserve the custom system prompt: %#v", messages)
	}
	assignment := messages[len(messages)-1]
	if assignment.Role != "user" {
		t.Fatalf("assignment role = %q, want user", assignment.Role)
	}
	for _, expected := range []string{
		configuration.Task.Objective,
		configuration.Task.Restrictions,
		configuration.Task.CompletionCriteria,
		configuration.Task.Deliverables[0],
		configuration.Task.Deliverables[1],
	} {
		if !strings.Contains(assignment.Content, expected) {
			t.Errorf("Chief assignment is missing %q: %q", expected, assignment.Content)
		}
	}
}

func TestChatPopulatesChiefAssignmentAndPreservesCustomPrompt(t *testing.T) {
	configuration := loadConfig(t)
	configuration.Runtime.DataDir = t.TempDir()
	configuration.Task.Restrictions = "chat restriction marker"
	configuration.Task.CompletionCriteria = "chat criterion marker"
	configuration.Task.Deliverables = []string{"chat-report-marker", "chat-artifact-marker"}
	configuration.Chief.Prompt.Content = "custom chat Chief system prompt"

	chief := provider.NewMock(provider.Response{Content: "operator reply"})
	factory := func(_ string, agentConfig config.AgentConfig) (provider.Provider, error) {
		if agentConfig.Role == "chief-scientist" {
			return chief, nil
		}
		return provider.NewMock(), nil
	}
	runtime, err := research.NewPersistent(configuration, factory)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	}()

	response, err := runtime.Chat(context.Background(), "operator question marker", false)
	if err != nil || response != "operator reply" {
		t.Fatalf("Chat() = %q, %v", response, err)
	}
	if messages := runtime.Messages(); len(messages) != 2 {
		t.Fatalf("operator messages = %#v, want request and response", messages)
	}

	requests := chief.Requests()
	if len(requests) != 1 {
		t.Fatalf("Chief chat requests = %d, want 1", len(requests))
	}
	messages := requests[0].Messages
	if len(messages) != 3 {
		t.Fatalf("Chief chat messages = %#v, want system, context, and assignment", messages)
	}
	if messages[0].Role != "system" || messages[0].Content != configuration.Chief.Prompt.Content {
		t.Fatalf("custom prompt is not the first chat system message: %#v", messages[0])
	}
	if messages[1].Role != "user" || messages[1].Content != "Respond to the operator using durable runtime facts. Do not invent metrics or reasoning traces." {
		t.Fatalf("existing operator context changed: %#v", messages[1])
	}
	assignment := messages[2]
	if assignment.Role != "user" {
		t.Fatalf("chat assignment role = %q, want user", assignment.Role)
	}
	for _, expected := range []string{
		"operator question marker",
		"Restrictions:", configuration.Task.Restrictions,
		"Completion criteria:", configuration.Task.CompletionCriteria,
		"Deliverables:", configuration.Task.Deliverables[0], configuration.Task.Deliverables[1],
	} {
		if !strings.Contains(assignment.Content, expected) {
			t.Errorf("Chief chat assignment is missing %q: %q", expected, assignment.Content)
		}
	}
}
