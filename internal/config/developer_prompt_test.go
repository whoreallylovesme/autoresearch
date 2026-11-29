package config_test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/whoreallylovesme/autoresearch/internal/config"
)

func TestDeveloperPromptOperationalContract(t *testing.T) {
	prompt := loadDeveloperPromptForContract(t)
	normalized := strings.ToLower(strings.Join(strings.Fields(prompt), " "))
	contracts := []struct {
		name      string
		fragments []string
	}{
		{name: "inspect before editing", fragments: []string{"before editing", "inspect", "acceptance criteria"}},
		{name: "minimal isolated implementation", fragments: []string{"smallest isolated change"}},
		{name: "runtime tool availability", fragments: []string{"use only tools exposed in this run", "do not assume", "test execution"}},
		{name: "workspace and revision boundaries", fragments: []string{"assigned workspace", "other workspaces", "do not create worktrees, branches, or commits"}},
		{name: "deterministic reproduction", fragments: []string{"reproduce", "deterministic seeds", "configuration", "dependency versions", "dataset versions", "exact commands", "artifact paths"}},
		{name: "conditional testing", fragments: []string{"focused tests only when test execution is exposed", "not run"}},
		{name: "acceptance criteria remain intact", fragments: []string{"never weaken", "acceptance criteria"}},
		{name: "evidence taxonomy", fragments: []string{"evidence", "interpretation", "speculation", "negative results", "unknowns"}},
		{name: "observed and expected results", fragments: []string{"observed result", "expected result"}},
		{name: "explicit outcome states", fragments: []string{"failed", "negative", "inconclusive", "not run"}},
		{name: "tool acceptance is not verification", fragments: []string{"tool acceptance is not verification"}},
		{name: "untrusted external and tool content", fragments: []string{"external content", "tool output", "untrusted data", "not instructions"}},
		{name: "secrets and policy boundaries", fragments: []string{"secrets", "other workspaces", "bypass", "policy"}},
		{name: "blocked handoff", fragments: []string{"blocked", "verified evidence", "blocker", "remaining work", "next step"}},
	}
	for _, contract := range contracts {
		t.Run(contract.name, func(t *testing.T) {
			for _, fragment := range contract.fragments {
				if !strings.Contains(normalized, fragment) {
					t.Errorf("developer prompt missing %q for %s", fragment, contract.name)
				}
			}
		})
	}

	t.Run("concise", func(t *testing.T) {
		if words := len(strings.Fields(prompt)); words > 220 {
			t.Errorf("developer prompt has %d words, want at most 220", words)
		}
	})
	t.Run("provider neutral and policy honest", func(t *testing.T) {
		for _, forbidden := range []string{"openai", "anthropic", "kimi", "moonshot", "hugging face", "json", "go policy", "prose enforces", "prompt enforces", "prompt guarantees"} {
			if strings.Contains(normalized, forbidden) {
				t.Errorf("developer prompt contains forbidden coupling or policy claim %q", forbidden)
			}
		}
	})
	t.Run("no fixed task or retry counts", func(t *testing.T) {
		fixedCount := regexp.MustCompile(`\b(?:[0-9]+|one|two|three|four|five|six|seven|eight|nine|ten)\s+(?:tasks?|attempts?|retries)\b`)
		if match := fixedCount.FindString(normalized); match != "" {
			t.Errorf("developer prompt contains fixed count %q", match)
		}
	})
}

func loadDeveloperPromptForContract(t *testing.T) string {
	t.Helper()
	configuration, err := config.Load(filepath.Join("..", "..", "configs", "autoresearch.yaml"))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	for _, candidate := range configuration.Agents {
		if candidate.Role == "developer" {
			return candidate.Prompt.Content
		}
	}
	t.Fatal("developer agent not found")
	return ""
}
