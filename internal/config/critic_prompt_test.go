package config_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/whoreallylovesme/autoresearch/internal/config"
)

func TestCriticPromptIndependentReviewContract(t *testing.T) {
	prompt := readCriticPrompt(t, filepath.Join("..", "..", "prompts", "critic.md"))
	contracts := []struct {
		name     string
		patterns []string
	}{
		{
			name: "primary evidence over summaries and confidence",
			patterns: []string{
				`(?is)inspect.*(?:evidence|papers|artifacts)`,
				`(?is)(?:not|rather than).*(?:summaries|confidence)`,
			},
		},
		{
			name:     "claim citations and locations",
			patterns: []string{`(?i)citations?`, `(?i)locations?`},
		},
		{
			name:     "methods controls and statistics",
			patterns: []string{`(?i)methods?`, `(?i)controls?`, `(?i)statistics?|statistical`},
		},
		{
			name:     "alternatives and counterexamples",
			patterns: []string{`(?i)alternative explanations?`, `(?i)counterexamples?`},
		},
		{
			name:     "leakage and contamination",
			patterns: []string{`(?i)data leakage`, `(?i)benchmark contamination`},
		},
		{
			name:     "reproducibility inputs",
			patterns: []string{`(?i)seeds?`, `(?i)versions?`, `(?i)artifacts?`, `(?i)reproducib`},
		},
		{
			name:     "exact verification scope",
			patterns: []string{`(?i)exact verification scope`, `(?i)not checked|not-checked`},
		},
		{
			name: "actionable criticism fields",
			patterns: []string{
				`(?i)\bclaim\b`,
				`(?i)\bfinding\b`,
				`(?i)\bevidence\b`,
				`(?i)\bimpact\b`,
				`(?i)\brequired action\b`,
				`(?i)specific|actionable`,
			},
		},
		{
			name: "calibrated claim states",
			patterns: []string{
				`(?i)supported`,
				`(?i)unsupported`,
				`(?i)contradicted`,
				`(?i)inconclusive`,
				`(?i)not.checked`,
			},
		},
		{
			name: "contradictions and supported points",
			patterns: []string{
				`(?is)preserve.*contradictions?`,
				`(?is)acknowledge.*supported`,
				`(?is)(?:avoid|do not|never).*(?:manufactured|invented|invent).*objections?`,
			},
		},
		{
			name: "epistemic distinctions",
			patterns: []string{
				`(?i)evidence`,
				`(?i)interpretations?`,
				`(?i)speculation`,
				`(?i)negative results?`,
				`(?i)unknowns?`,
			},
		},
		{
			name: "runtime tools and untrusted content",
			patterns: []string{
				`(?i)(?:runtime-exposed tools|tools exposed (?:by|at|in) (?:the )?runtime)`,
				`(?is)(?:external|tool).*(?:content|output).*untrusted`,
			},
		},
		{
			name: "existing experiment verification only",
			patterns: []string{
				`(?i)request_verification`,
				`(?i)existing experiments?`,
				`(?is)request_verification.*(?:available|exposed)|(?:available|exposed).*request_verification`,
			},
		},
		{
			name: "no self wait or polling",
			patterns: []string{
				`(?is)(?:do not|never).*(?:wait|poll)`,
				`(?i)poll`,
			},
		},
		{
			name: "bounded tool error recovery",
			patterns: []string{
				`(?is)tool.*(?:fail|error)`,
				`(?i)bounded`,
				`(?is)(?:record|report).*(?:error|failure|limitation)`,
			},
		},
		{
			name: "tool acceptance is not verification",
			patterns: []string{
				`(?i)tool acceptance`,
				`(?is)tool acceptance.*(?:not|never).*verification`,
			},
		},
	}
	for _, contract := range contracts {
		t.Run(contract.name, func(t *testing.T) {
			for _, pattern := range contract.patterns {
				if !regexp.MustCompile(pattern).MatchString(prompt) {
					t.Errorf("critic prompt does not satisfy %s; missing pattern %q", contract.name, pattern)
				}
			}
		})
	}
}

func TestCriticPromptAvoidsProviderAndPolicyCoupling(t *testing.T) {
	prompt := readCriticPrompt(t, filepath.Join("..", "..", "prompts", "critic.md"))
	forbidden := []struct {
		name    string
		pattern string
	}{
		{name: "provider-specific syntax", pattern: `(?i)\b(?:openai|anthropic|claude|gpt|kimi|json)\b`},
		{name: "fixed task or retry counts", pattern: `(?i)\b(?:[0-9]+|one|two|three|four|five)\s+(?:tasks?|retries|retry|attempts?)\b`},
		{name: "prompt policy enforcement claims", pattern: `(?i)(?:prose|prompts?)\s+(?:can\s+)?enforce`},
	}
	for _, check := range forbidden {
		t.Run(check.name, func(t *testing.T) {
			if match := regexp.MustCompile(check.pattern).FindString(prompt); match != "" {
				t.Fatalf("critic prompt contains forbidden %s: %q", check.name, match)
			}
		})
	}
}

func TestCriticScaffoldMatchesDefaultPrompt(t *testing.T) {
	want := readCriticPrompt(t, filepath.Join("..", "..", "prompts", "critic.md"))
	directory := filepath.Join(t.TempDir(), "project")
	if err := config.Scaffold(directory); err != nil {
		t.Fatalf("Scaffold() error = %v", err)
	}
	got := readCriticPrompt(t, filepath.Join(directory, "prompts", "critic.md"))
	if got != want {
		t.Fatal("scaffolded critic prompt differs from the default critic prompt")
	}
}

func readCriticPrompt(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
