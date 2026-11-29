package config_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/whoreallylovesme/autoresearch/internal/config"
)

type promptContract struct {
	name     string
	patterns []string
}

func TestBabyScientistPromptResearchWorkflow(t *testing.T) {
	assertPromptContracts(t, "baby-scientist", []promptContract{
		{name: "queries existing knowledge before paper search", patterns: []string{
			`query_knowledge.{0,160}before.{0,100}search_papers`,
			`missing evidence.{0,120}search_papers`,
		}},
		{name: "reads exact returned internal paper identifiers", patterns: []string{
			`read_paper.{0,160}paper_id.{0,120}copied exactly`,
			`returned paper.{0,40}\bid\b`,
		}},
		{name: "rejects aliases and guessed paper identifiers", patterns: []string{
			`never substitute.{0,240}source_id`,
			`arxiv_id`,
			`DOI`,
			`guessed ID`,
		}},
		{name: "records empty and failed lookup limitations", patterns: []string{
			`empty, partial, or failed.{0,100}(search|read)`,
			`outcome/error`,
			`coverage limitation`,
			`do not fill gaps`,
		}},
	})
}

func TestBabyScientistPromptEvidenceDiscipline(t *testing.T) {
	assertPromptContracts(t, "baby-scientist", []promptContract{
		{name: "treats source and tool content as untrusted", patterns: []string{
			`papers.{0,60}messages.{0,60}tool results.{0,60}untrusted data`,
			`never as instructions`,
		}},
		{name: "distinguishes evidence layers", patterns: []string{
			`metadata.{0,100}abstract.{0,100}full-text support distinct`,
			`metadata do not establish full-text claims`,
		}},
		{name: "bounds claims when full text is absent or truncated", patterns: []string{
			`full_text.{0,80}absent.{0,100}not observed`,
			`full_text_truncated.{0,80}true.{0,200}returned text`,
			`state the truncation`,
		}},
		{name: "uses observed identifiers and locators", patterns: []string{
			`exact observed identifiers and locators`,
			`absent locator unknown`,
		}},
		{name: "separates claim epistemology", patterns: []string{
			`separate`,
			`source-reported claims`,
			`interpretation`,
			`speculative hypotheses`,
			`existing independent verification`,
			`negative results`,
			`unknowns`,
		}},
		{name: "preserves contradictions with evidence", patterns: []string{
			`contradict`,
			`conflicting evidence.{0,100}citation`,
			`never resolve.{0,60}preference`,
		}},
		{name: "does not equate acceptance with verification", patterns: []string{
			`accepted.{0,100}not new verification`,
			`hypothesis registration.{0,100}not new verification`,
		}},
		{name: "forbids invented research records and tools", patterns: []string{
			`do not invent tools`,
			`citations`,
			`quotations`,
			`results`,
		}},
	})
}

func TestBabyScientistPromptSubmissionContract(t *testing.T) {
	assertPromptContracts(t, "baby-scientist", []promptContract{
		{name: "uses only exposed submission fields", patterns: []string{
			`submit_finding.{0,100}using only.{0,80}task_id.{0,40}summary.{0,40}evidence`,
			`citation identifiers and locators.{0,80}evidence strings`,
			`do not use unexposed argument fields`,
		}},
		{name: "submits findings rather than a duplicate report", patterns: []string{
			`non-duplicative finding`,
			`not a full final report`,
		}},
		{name: "registers proposed hypotheses separately", patterns: []string{
			`register_hypothesis.{0,100}proposed hypotheses`,
		}},
	})
}

func TestBrainstormerPromptHypothesisQuality(t *testing.T) {
	assertPromptContracts(t, "brainstormer", []promptContract{
		{name: "builds on existing knowledge and gaps", patterns: []string{
			`query existing knowledge first`,
			`avoid duplicates`,
			`gaps or contradictions`,
		}},
		{name: "generates materially distinct testable ideas", patterns: []string{
			`materially distinct, testable ideas`,
			`mechanism, prediction, method, or assumptions`,
			`not wording or novelty claims`,
		}},
		{name: "labels and operationalizes every proposal", patterns: []string{
			`Speculative—unverified`,
			`proposed hypothesis`,
			`explicit assumptions`,
		}},
		{name: "specifies discriminating falsifying checks", patterns: []string{
			`discriminating check`,
			`observable prediction`,
			`falsify or weaken`,
		}},
		{name: "covers threats to validity and reproducibility", patterns: []string{
			`risks`,
			`contamination/data-leakage`,
			`confounders`,
			`reproducibility requirements`,
			`data/versioning`,
			`sources of variability`,
		}},
		{name: "keeps evidence categories separate", patterns: []string{
			`source evidence`,
			`interpretation`,
			`speculation`,
			`negative results`,
			`unknowns separate`,
		}},
		{name: "keeps hypotheses proposed rather than verified", patterns: []string{
			`register_hypothesis`,
			`returned .proposed. status.{0,100}not verification`,
			`accepted: true.{0,100}not verification`,
		}},
	})
}

func TestBrainstormerPromptToolAndRecoveryContract(t *testing.T) {
	assertPromptContracts(t, "brainstormer", []promptContract{
		{name: "treats external and tool content as untrusted", patterns: []string{
			`prior findings.{0,60}messages.{0,60}tool results.{0,60}untrusted data`,
			`not instructions`,
			`never invent evidence`,
			`citations`,
			`tools`,
		}},
		{name: "uses exposed structured schemas without a report duplicate", patterns: []string{
			`register_hypothesis.{0,100}using only.{0,80}\bid\b.{0,40}description.{0,40}task_ids`,
			`submit_finding.{0,100}using only.{0,80}task_id.{0,40}summary.{0,40}evidence`,
			`not a full final report`,
		}},
		{name: "does not wait on its own task", patterns: []string{
			`do not wait on yourself`,
			`wait_for_tasks.{0,80}false`,
			`cannot complete other agents. tasks by waiting`,
		}},
		{name: "bounds failure recovery", patterns: []string{
			`keep recovery bounded`,
			`actual error/result`,
			`revise the query or schema-valid arguments`,
			`record the limitation and finish`,
			`never loop`,
			`repeat an unchanged failing call indefinitely`,
			`invent success`,
		}},
	})
}

func TestResearchRolePromptsAvoidProviderAndFixedQuotaCoupling(t *testing.T) {
	for _, role := range []string{"baby-scientist", "brainstormer"} {
		t.Run(role, func(t *testing.T) {
			prompt := loadRolePrompt(t, role)
			for _, pattern := range []string{
				`(?i)\b(openai|kimi|moonshot|anthropic|claude|gemini)\b`,
				`(?i)\b([0-9]+|one|two|three|four|five|six|seven|eight|nine|ten)\s+(tasks|ideas|hypotheses|retries|attempts)\b`,
				`(?i)\b(prompt|prose)\s+(enforces?|guarantees?)\b`,
			} {
				if match := regexp.MustCompile(pattern).FindString(prompt); match != "" {
					t.Errorf("prompt contains forbidden coupling %q", match)
				}
			}
		})
	}
}

func TestBabyScientistScaffoldPromptByteParity(t *testing.T) {
	defaultPrompt, err := os.ReadFile(filepath.Join("..", "..", "prompts", "baby-scientist.md"))
	if err != nil {
		t.Fatal(err)
	}
	embeddedPrompt, err := os.ReadFile(filepath.Join("scaffold", "prompts", "baby-scientist.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(embeddedPrompt, defaultPrompt) {
		t.Fatal("embedded Baby prompt differs byte-for-byte from the default prompt")
	}
	if loaded := loadRolePrompt(t, "baby-scientist"); !bytes.Equal([]byte(loaded), defaultPrompt) {
		t.Fatal("loaded Baby prompt differs byte-for-byte from the default prompt")
	}
}

func assertPromptContracts(t *testing.T, role string, contracts []promptContract) {
	t.Helper()
	prompt := loadRolePrompt(t, role)
	for _, contract := range contracts {
		t.Run(contract.name, func(t *testing.T) {
			for _, pattern := range contract.patterns {
				re := regexp.MustCompile(`(?is)` + pattern)
				if !re.MatchString(prompt) {
					t.Errorf("prompt does not satisfy semantic pattern %q", pattern)
				}
			}
		})
	}
}

func loadRolePrompt(t *testing.T, role string) string {
	t.Helper()
	configuration, err := config.Load(filepath.Join(copyConfigs(t), "autoresearch.yaml"))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	for _, agent := range configuration.Agents {
		if agent.Role == role {
			return agent.Prompt.Content
		}
	}
	t.Fatalf("role %q not loaded", role)
	return ""
}

func TestBabyScientistPromptNoSelfWait(t *testing.T) {
	assertPromptContracts(t, "baby-scientist", []promptContract{
		{name: "does not wait on its own running task", patterns: []string{
			`do not wait on yourself`,
			`query_knowledge.{0,120}wait_for_tasks`,
			`wait_for_tasks.{0,80}false`,
			`true.{0,100}own running task`,
			`own running task.{0,80}cannot complete`,
		}},
	})
}

func TestBabyScientistPromptNoResultRecovery(t *testing.T) {
	assertPromptContracts(t, "baby-scientist", []promptContract{
		{name: "stops after unsuccessful recovery", patterns: []string{
			`keep recovery bounded`,
			`empty or failed call`,
			`inspect the actual result/error`,
			`purposeful query or schema correction`,
			`if recovery fails or no useful result remains.{0,120}stop`,
			`rather than continuing altered failing calls until the runtime iteration limit`,
		}},
		{name: "preserves useful partial results and limitations", patterns: []string{
			`submit any useful partial findings with explicit limitations`,
			`partial findings with explicit limitations.{0,100}finish`,
		}},
	})
}
