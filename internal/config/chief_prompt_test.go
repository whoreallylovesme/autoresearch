package config_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/whoreallylovesme/autoresearch/internal/config"
)

func TestChiefPromptRootScaffoldParity(t *testing.T) {
	root := readChiefPrompt(t, filepath.Join("..", "..", "prompts", "chief-scientist.md"))
	scaffold := readChiefPrompt(t, "scaffold", "prompts", "chief-scientist.md")
	if !bytes.Equal(root, scaffold) {
		t.Fatal("root and scaffold Chief prompts differ")
	}
}

func TestLoadChiefDefaultPrompt(t *testing.T) {
	root := copyConfigs(t)
	agentPath := filepath.Join(root, "agents", "chief-scientist.yaml")
	replaceInFile(t, agentPath, "type: custom\n  path: ../../prompts/chief-scientist.md", "type: default")

	configuration, err := config.Load(filepath.Join(root, "autoresearch.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	expected := readChiefPrompt(t, filepath.Join(root, "..", "prompts", "chief-scientist.md"))
	if configuration.Chief.Prompt.Type != "default" || configuration.Chief.Prompt.Path != "" {
		t.Fatalf("Chief prompt configuration = %#v", configuration.Chief.Prompt)
	}
	if configuration.Chief.Prompt.Content != string(expected) {
		t.Fatal("default Chief prompt did not resolve to the role prompt")
	}
}

func TestScaffoldChiefDefaultPrompt(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "project")
	if err := config.Scaffold(directory); err != nil {
		t.Fatal(err)
	}
	agentPath := filepath.Join(directory, "configs", "agents", "chief-scientist.yaml")
	replaceInFile(t, agentPath, "type: custom\n  path: ../../prompts/chief-scientist.md", "type: default")

	configuration, err := config.Load(filepath.Join(directory, "configs", "autoresearch.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	expected := readChiefPrompt(t, filepath.Join(directory, "prompts", "chief-scientist.md"))
	if configuration.Chief.Prompt.Content != string(expected) {
		t.Fatal("scaffold default Chief prompt did not resolve to the role prompt")
	}
}

func TestChiefPromptSemanticContract(t *testing.T) {
	prompt := strings.ToLower(string(readChiefPrompt(t, filepath.Join("..", "..", "prompts", "chief-scientist.md"))))
	contracts := []struct {
		name     string
		concepts [][]string
	}{
		{name: "dynamic objective and completion-driven decomposition", concepts: [][]string{{"objective"}, {"completion criteria"}, {"deliverable"}, {"decompos"}, {"re-plan", "replan", "revise the plan"}}},
		{name: "configured worker roles", concepts: [][]string{{"list_agents"}, {"configured"}, {"role"}, {"invent", "assume"}}},
		{name: "scoped idempotent dependent tasks", concepts: [][]string{{"scope", "bounded"}, {"task_id"}, {"idempotency_key"}, {"dependencies"}, {"description"}}},
		{name: "intermediate evidence review", concepts: [][]string{{"intermediate", "during execution"}, {"query_knowledge"}, {"criteria"}, {"inspect_artifact"}, {"request_verification"}}},
		{name: "intentional global wait", concepts: [][]string{{"wait_for_tasks"}, {"every outstanding task", "all outstanding tasks"}, {"subset", "selected"}, {"failed"}, {"cancelled"}}},
		{name: "explicit claim taxonomy", concepts: [][]string{{"evidence"}, {"interpretation"}, {"speculation"}, {"negative result"}, {"unknown"}}},
		{name: "untrusted external and tool content", concepts: [][]string{{"untrusted"}, {"external"}, {"tool"}, {"instruction"}}},
		{name: "acceptance is not verification", concepts: [][]string{{"accept"}, {"not scientific verification", "not verification"}}},
		{name: "contradictions and negative results survive", concepts: [][]string{{"contradict"}, {"negative result"}, {"preserve", "retain"}, {"resolve", "unresolved"}}},
		{name: "independent criticism", concepts: [][]string{{"independent criticism"}, {"critic"}, {"author"}}},
		{name: "recovery uses durable state without assumed history", concepts: [][]string{{"durable findings"}, {"query_knowledge"}, {"runtime state"}, {"do not assume recovered conversation history", "never assume recovered conversation history"}}},
		{name: "recovery without duplicate work", concepts: [][]string{{"recover", "uncertain outcome", "timeout"}, {"duplicate"}, {"same logical task", "reuse"}, {"runtime owns retries", "runtime-controlled retries", "scheduler owns retries"}}},
		{name: "budget and operator boundaries", concepts: [][]string{{"get_budget_status"}, {"budget"}, {"operator"}, {"permission"}, {"secret"}}},
		{name: "authoritative finalization gate", concepts: [][]string{{"finalize_research"}, {"every completion criterion", "all completion criteria"}, {"every deliverable", "all deliverables"}, {"every task", "all tasks"}, {"runtime"}, {"reject"}}},
	}
	for _, contract := range contracts {
		t.Run(contract.name, func(t *testing.T) {
			for _, alternatives := range contract.concepts {
				if !containsAny(prompt, alternatives...) {
					t.Errorf("prompt is missing concept %q", alternatives)
				}
			}
		})
	}

	for _, forbidden := range []string{
		"openai", "anthropic", "kimi", "response_format", "max_output_tokens",
		"search_papers", "read_paper", "submit_finding", "submit_criticism",
		"this prompt enforces", "prose enforces", "this prompt guarantees",
		"any recovered task context", "recovered task context is supplied",
	} {
		if strings.Contains(prompt, forbidden) {
			t.Errorf("prompt contains forbidden provider-specific, inaccessible, or policy-enforcement text %q", forbidden)
		}
	}
	fixedCount := regexp.MustCompile(`\b(?:exactly\s+)?(?:[0-9]+|one|two|three|four|five|six|seven|eight|nine|ten)\s+(?:tasks?|retries|attempts|workers?|criticisms?)\b|\bat\s+least\s+(?:a|an|one|[0-9]+)\s+(?:tasks?|retries|attempts|workers?|criticisms?)\b`)
	if match := fixedCount.FindString(prompt); match != "" {
		t.Errorf("prompt contains a fixed task or retry count %q", match)
	}
}

func readChiefPrompt(t *testing.T, path ...string) []byte {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(path...))
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func containsAny(text string, alternatives ...string) bool {
	for _, alternative := range alternatives {
		if strings.Contains(text, alternative) {
			return true
		}
	}
	return false
}
