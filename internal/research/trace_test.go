package research_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/whoreallylovesme/autoresearch/internal/experiment"
	"github.com/whoreallylovesme/autoresearch/internal/research"
	"github.com/whoreallylovesme/autoresearch/internal/scheduler"
	"github.com/whoreallylovesme/autoresearch/internal/storage"
)

func TestProjectTraceBuildsDeterministicStructuralGraph(t *testing.T) {
	input := research.TraceInput{
		Run: research.Status{ID: "run-1", Name: "Run One", State: research.StateCompleted},
		Tasks: []scheduler.Task{
			{ID: "task-merge", Title: "Merge results", State: scheduler.StateCompleted, Dependencies: []string{"task-b", "task-a"}},
			{ID: "task-b", Title: "Task B", State: scheduler.StateCompleted},
			{ID: "task-a", Title: "Task A", State: scheduler.StateCompleted},
		},
		Experiments: []experiment.Record{{ID: "experiment-1", Status: experiment.StatusVerified}},
		Events: []research.Event{
			{ID: "event-completed", Sequence: 2, Type: "research.completed", Actor: "chief"},
			{ID: "event-created", Sequence: 1, Type: "research.created", Actor: "runtime"},
		},
	}

	got, err := research.ProjectTrace(input)
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != 1 || got.RunID != "run-1" || got.EventSequence != 2 {
		t.Fatalf("graph metadata = %#v", got)
	}
	wantNodes := []research.TraceNode{
		{ID: "conclusion:run-1", Kind: "conclusion", Label: "Conclusion", Status: "completed"},
		{ID: "experiment:experiment-1", Kind: "experiment", Label: "experiment-1", Status: "verified"},
		{ID: "research:run-1", Kind: "research", Label: "Run One", Status: "completed"},
		{ID: "task:task-a", Kind: "task", Label: "Task A", Status: "completed"},
		{ID: "task:task-b", Kind: "task", Label: "Task B", Status: "completed"},
		{ID: "task:task-merge", Kind: "task", Label: "Merge results", Status: "completed"},
	}
	if !reflect.DeepEqual(got.Nodes, wantNodes) {
		t.Fatalf("nodes = %#v, want %#v", got.Nodes, wantNodes)
	}
	wantEdges := []research.TraceEdge{
		{ID: "contains:research:run-1->conclusion:run-1", Source: "research:run-1", Target: "conclusion:run-1", Kind: "contains"},
		{ID: "contains:research:run-1->experiment:experiment-1", Source: "research:run-1", Target: "experiment:experiment-1", Kind: "contains"},
		{ID: "contains:research:run-1->task:task-a", Source: "research:run-1", Target: "task:task-a", Kind: "contains"},
		{ID: "contains:research:run-1->task:task-b", Source: "research:run-1", Target: "task:task-b", Kind: "contains"},
		{ID: "contains:research:run-1->task:task-merge", Source: "research:run-1", Target: "task:task-merge", Kind: "contains"},
		{ID: "depends_on:task:task-a->task:task-merge", Source: "task:task-a", Target: "task:task-merge", Kind: "depends_on"},
		{ID: "depends_on:task:task-b->task:task-merge", Source: "task:task-b", Target: "task:task-merge", Kind: "depends_on"},
		{ID: "requires:experiment:experiment-1->conclusion:run-1", Source: "experiment:experiment-1", Target: "conclusion:run-1", Kind: "requires"},
		{ID: "requires:task:task-a->conclusion:run-1", Source: "task:task-a", Target: "conclusion:run-1", Kind: "requires"},
		{ID: "requires:task:task-b->conclusion:run-1", Source: "task:task-b", Target: "conclusion:run-1", Kind: "requires"},
		{ID: "requires:task:task-merge->conclusion:run-1", Source: "task:task-merge", Target: "conclusion:run-1", Kind: "requires"},
	}
	if !reflect.DeepEqual(got.Edges, wantEdges) {
		t.Fatalf("edges = %#v, want %#v", got.Edges, wantEdges)
	}
	for _, node := range got.Nodes {
		if node.Kind == "merge" || strings.Contains(node.ID, "merge:task") {
			t.Fatalf("synthetic merge node = %#v", node)
		}
	}
	if got.SuccessPath != nil {
		t.Fatalf("success path exists without criticism: %#v", got.SuccessPath)
	}

	reversed := input
	reversed.Tasks = []scheduler.Task{input.Tasks[2], input.Tasks[1], input.Tasks[0]}
	reversed.Events = []research.Event{input.Events[1], input.Events[0]}
	again, err := research.ProjectTrace(reversed)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again, got) {
		t.Fatalf("projection changed with input order:\nfirst %#v\nsecond %#v", got, again)
	}
}

func TestProjectTraceHistoricalRunHasOnlyObservedStructure(t *testing.T) {
	got, err := research.ProjectTrace(research.TraceInput{
		Run:    research.Status{ID: "old-run", State: research.StateRunning},
		Tasks:  []scheduler.Task{{ID: "old-task", Title: "Historical task", State: scheduler.StatePending}},
		Events: []research.Event{{ID: "old-created", Sequence: 1, Type: "research.created"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 2 || len(got.Edges) != 1 {
		t.Fatalf("historical graph = %#v", got)
	}
	for _, node := range got.Nodes {
		if node.Kind == "tool_call" || node.Kind == "conclusion" {
			t.Fatalf("synthetic historical node = %#v", node)
		}
	}
	if got.SuccessPath != nil {
		t.Fatalf("historical success path = %#v", got.SuccessPath)
	}

	empty, err := research.ProjectTrace(research.TraceInput{Run: research.Status{ID: "empty-run", State: research.StateCreated}})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(empty)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"nodes":[`) || !strings.Contains(string(encoded), `"edges":[]`) || strings.Contains(string(encoded), "success_path") {
		t.Fatalf("empty graph JSON = %s", encoded)
	}
}

func TestProjectTraceUsesSnapshotsForRecoveredFailuresAndDependencyDeath(t *testing.T) {
	graph, err := research.ProjectTrace(research.TraceInput{
		Run: research.Status{ID: "run", State: research.StateRunning},
		Tasks: []scheduler.Task{
			{ID: "recovered", State: scheduler.StateCompleted},
			{ID: "failed", State: scheduler.StateFailed, LastError: "provider failed"},
			{ID: "child", State: scheduler.StatePending, Dependencies: []string{"failed"}},
			{ID: "grandchild", State: scheduler.StateRunning, Dependencies: []string{"child"}},
			{ID: "retry", State: scheduler.StateRetryWait, LastError: "temporary"},
			{ID: "cancelled", State: scheduler.StateCancelled},
		},
		Events: []research.Event{
			{ID: "created", Sequence: 1, Type: "research.created"},
			{ID: "old-failure", Sequence: 2, Type: "task.failed", TaskID: "recovered"},
			{ID: "recovered", Sequence: 3, Type: "task.started", TaskID: "recovered"},
			{ID: "retry-failure", Sequence: 4, Type: "task.failed", TaskID: "retry"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		id         string
		wantDead   bool
		wantReason string
	}{
		{id: "task:recovered"},
		{id: "task:retry"},
		{id: "task:failed", wantDead: true, wantReason: "failed"},
		{id: "task:cancelled", wantDead: true, wantReason: "cancelled"},
		{id: "task:child", wantDead: true, wantReason: "dependency_dead"},
		{id: "task:grandchild", wantDead: true, wantReason: "dependency_dead"},
	} {
		node := requireTraceNode(t, graph, test.id)
		if node.Dead != test.wantDead || node.DeadReason != test.wantReason {
			t.Errorf("%s dead = %t, reason = %q; want %t, %q", test.id, node.Dead, node.DeadReason, test.wantDead, test.wantReason)
		}
	}
}

func TestProjectTraceMarksExperimentDeathByRunPhase(t *testing.T) {
	statuses := []experiment.Status{
		experiment.StatusCreated,
		experiment.StatusRunning,
		experiment.StatusCompleted,
		experiment.StatusVerified,
		experiment.StatusFailed,
		experiment.StatusCancelled,
		experiment.StatusRefuted,
		experiment.StatusInconclusive,
	}
	records := make([]experiment.Record, 0, len(statuses))
	for _, status := range statuses {
		records = append(records, experiment.Record{ID: string(status), Status: status})
	}

	active, err := research.ProjectTrace(research.TraceInput{Run: research.Status{ID: "active", State: research.StateRunning}, Experiments: records})
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range statuses {
		node := requireTraceNode(t, active, "experiment:"+string(status))
		ownFailure := status == experiment.StatusFailed || status == experiment.StatusCancelled || status == experiment.StatusRefuted || status == experiment.StatusInconclusive
		if node.Dead != ownFailure {
			t.Errorf("active %s dead = %t, want %t", status, node.Dead, ownFailure)
		}
		if ownFailure && node.DeadReason != string(status) {
			t.Errorf("active %s reason = %q", status, node.DeadReason)
		}
	}

	for _, state := range []research.State{research.StateCompleted, research.StateFailed, research.StateCancelled} {
		t.Run(string(state), func(t *testing.T) {
			terminal, err := research.ProjectTrace(research.TraceInput{
				Run:         research.Status{ID: "terminal", State: state},
				Tasks:       []scheduler.Task{{ID: "running", State: scheduler.StateRunning}, {ID: "failed", State: scheduler.StateFailed}},
				Experiments: records,
			})
			if err != nil {
				t.Fatal(err)
			}
			wantTerminalReason := "run_" + string(state)
			for _, status := range statuses {
				node := requireTraceNode(t, terminal, "experiment:"+string(status))
				switch status {
				case experiment.StatusVerified:
					if node.Dead {
						t.Errorf("verified experiment is dead: %#v", node)
					}
				case experiment.StatusFailed, experiment.StatusCancelled, experiment.StatusRefuted, experiment.StatusInconclusive:
					if !node.Dead || node.DeadReason != string(status) {
						t.Errorf("terminal %s node = %#v", status, node)
					}
				default:
					if !node.Dead || node.DeadReason != wantTerminalReason {
						t.Errorf("terminal %s node = %#v, want reason %q", status, node, wantTerminalReason)
					}
				}
			}
			running := requireTraceNode(t, terminal, "task:running")
			if !running.Dead || running.DeadReason != wantTerminalReason {
				t.Errorf("running task = %#v, want reason %q", running, wantTerminalReason)
			}
			failed := requireTraceNode(t, terminal, "task:failed")
			if !failed.Dead || failed.DeadReason != "failed" {
				t.Errorf("failed task lost its own reason: %#v", failed)
			}
		})
	}
}

func requireTraceNode(t *testing.T, graph research.TraceGraph, id string) research.TraceNode {
	t.Helper()
	for _, node := range graph.Nodes {
		if node.ID == id {
			return node
		}
	}
	t.Fatalf("node %s is missing from %#v", id, graph.Nodes)
	return research.TraceNode{}
}

func TestProjectTraceProjectsObservedToolAssociationsAndOutcomes(t *testing.T) {
	graph, err := research.ProjectTrace(research.TraceInput{
		Run:   research.Status{ID: "run", State: research.StateRunning},
		Tasks: []scheduler.Task{{ID: "worker", State: scheduler.StateRunning}},
		Events: []research.Event{
			{ID: "tool-run", Sequence: 4, Type: "agent.tool_called", SchemaVersion: 1, Actor: "chief", Payload: json.RawMessage(`{"tool":"search_papers","outcome":"succeeded"}`)},
			{ID: "created", Sequence: 1, Type: "research.created"},
			{ID: "tool-failed", Sequence: 3, Type: "agent.tool_called", SchemaVersion: 1, Actor: "worker-1", TaskID: "worker", Payload: json.RawMessage(`{"tool":"unknown","outcome":"failed"}`)},
			{ID: "tool-success", Sequence: 2, Type: "agent.tool_called", SchemaVersion: 1, Actor: "worker-1", TaskID: "worker", Payload: json.RawMessage(`{"tool":"query_knowledge","outcome":"succeeded"}`)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if graph.EventSequence != 4 {
		t.Fatalf("event sequence = %d", graph.EventSequence)
	}
	succeeded := requireTraceNode(t, graph, "tool:tool-success")
	if succeeded.Kind != "tool_call" || succeeded.Label != "query_knowledge" || succeeded.Status != "succeeded" || succeeded.Actor != "worker-1" || succeeded.TaskID != "worker" || succeeded.Tool != "query_knowledge" || succeeded.EventID != "tool-success" || succeeded.Sequence != 2 || succeeded.Dead {
		t.Errorf("successful tool node = %#v", succeeded)
	}
	failed := requireTraceNode(t, graph, "tool:tool-failed")
	if failed.Status != "failed" || !failed.Dead || failed.DeadReason != "failed" || failed.Sequence != 3 {
		t.Errorf("failed tool node = %#v", failed)
	}
	runTool := requireTraceNode(t, graph, "tool:tool-run")
	if runTool.TaskID != "" || runTool.Dead {
		t.Errorf("run tool node = %#v", runTool)
	}
	requireTraceEdge(t, graph, "has_activity:task:worker->tool:tool-success", "task:worker", "tool:tool-success", "has_activity")
	requireTraceEdge(t, graph, "has_activity:task:worker->tool:tool-failed", "task:worker", "tool:tool-failed", "has_activity")
	requireTraceEdge(t, graph, "has_activity:research:run->tool:tool-run", "research:run", "tool:tool-run", "has_activity")
	worker := requireTraceNode(t, graph, "task:worker")
	if worker.Dead || worker.Status != "running" {
		t.Errorf("failed tool killed its task: %#v", worker)
	}
	for _, edge := range graph.Edges {
		if edge.Kind == "requires" && (edge.Source == "tool:tool-success" || edge.Source == "tool:tool-failed") {
			t.Errorf("tool call became verification evidence: %#v", edge)
		}
	}
}

func requireTraceEdge(t *testing.T, graph research.TraceGraph, id, source, target, kind string) {
	t.Helper()
	for _, edge := range graph.Edges {
		if edge.ID == id {
			if edge.Source != source || edge.Target != target || edge.Kind != kind {
				t.Fatalf("edge = %#v", edge)
			}
			return
		}
	}
	t.Fatalf("edge %s is missing from %#v", id, graph.Edges)
}

func TestProjectTraceSuccessPathRequiresOperationalCompletion(t *testing.T) {
	input := successfulTraceInput()
	graph, err := research.ProjectTrace(input)
	if err != nil {
		t.Fatal(err)
	}
	if graph.SuccessPath == nil {
		t.Fatal("operational success path is missing")
	}
	wantNodes := []string{"conclusion:run", "experiment:experiment", "research:run", "task:a", "task:b"}
	wantEdges := []string{
		"contains:research:run->conclusion:run",
		"contains:research:run->experiment:experiment",
		"contains:research:run->task:a",
		"contains:research:run->task:b",
		"depends_on:task:a->task:b",
		"requires:experiment:experiment->conclusion:run",
		"requires:task:a->conclusion:run",
		"requires:task:b->conclusion:run",
	}
	if !reflect.DeepEqual(graph.SuccessPath.NodeIDs, wantNodes) || !reflect.DeepEqual(graph.SuccessPath.EdgeIDs, wantEdges) {
		t.Fatalf("success path = %#v", graph.SuccessPath)
	}
	for _, id := range graph.SuccessPath.NodeIDs {
		if id == "tool:decision" {
			t.Error("success path contains a tool decision")
		}
	}
	for _, id := range graph.SuccessPath.EdgeIDs {
		if strings.HasPrefix(id, "has_activity:") {
			t.Errorf("success path contains observed activity: %s", id)
		}
	}

	withoutExperiments := successfulTraceInput()
	withoutExperiments.Experiments = nil
	graph, err = research.ProjectTrace(withoutExperiments)
	if err != nil {
		t.Fatal(err)
	}
	if graph.SuccessPath == nil {
		t.Fatal("zero-experiment run should retain the existing completion invariant")
	}

	for _, test := range []struct {
		name   string
		mutate func(*research.TraceInput)
	}{
		{name: "run not completed", mutate: func(input *research.TraceInput) { input.Run.State = research.StateRunning }},
		{name: "completion event missing", mutate: func(input *research.TraceInput) { input.Events = input.Events[:1] }},
		{name: "zero tasks", mutate: func(input *research.TraceInput) { input.Tasks = nil }},
		{name: "task not completed", mutate: func(input *research.TraceInput) { input.Tasks[0].State = scheduler.StateRunning }},
		{name: "experiment not verified", mutate: func(input *research.TraceInput) { input.Experiments[0].Status = experiment.StatusCompleted }},
		{name: "criticism missing", mutate: func(input *research.TraceInput) { input.Findings[0].Kind = "finding" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := successfulTraceInput()
			test.mutate(&input)
			graph, err := research.ProjectTrace(input)
			if err != nil {
				t.Fatal(err)
			}
			if graph.SuccessPath != nil {
				t.Fatalf("unexpected success path = %#v", graph.SuccessPath)
			}
		})
	}
}

func successfulTraceInput() research.TraceInput {
	return research.TraceInput{
		Run: research.Status{ID: "run", Name: "Run", State: research.StateCompleted},
		Tasks: []scheduler.Task{
			{ID: "a", Title: "A", State: scheduler.StateCompleted},
			{ID: "b", Title: "B", State: scheduler.StateCompleted, Dependencies: []string{"a"}},
		},
		Experiments: []experiment.Record{{ID: "experiment", Status: experiment.StatusVerified}},
		Findings:    []research.Finding{{ID: "criticism", Kind: "criticism"}},
		Events: []research.Event{
			{ID: "created", Sequence: 1, Type: "research.created"},
			{ID: "completed", Sequence: 2, Type: "research.completed"},
			{ID: "decision", Sequence: 3, Type: "agent.tool_called", SchemaVersion: 1, Actor: "chief", TaskID: "a", Payload: json.RawMessage(`{"tool":"finalize_research","outcome":"succeeded"}`)},
		},
	}
}

func TestProjectTraceDeduplicatesRepeatedPrerequisites(t *testing.T) {
	input := successfulTraceInput()
	input.Tasks[1].Dependencies = []string{"a", "a"}

	graph, err := research.ProjectTrace(input)
	if err != nil {
		t.Fatal(err)
	}
	const edgeID = "depends_on:task:a->task:b"
	edgeCount := 0
	for _, edge := range graph.Edges {
		if edge.ID == edgeID {
			edgeCount++
		}
	}
	successEdgeCount := 0
	for _, id := range graph.SuccessPath.EdgeIDs {
		if id == edgeID {
			successEdgeCount++
		}
	}
	if edgeCount != 1 || successEdgeCount != 1 {
		t.Fatalf("repeated prerequisite produced %d raw edges and %d success-path edges, want one each", edgeCount, successEdgeCount)
	}
}

func TestProjectTraceRejectsMalformedToolEventsWithoutEchoingPayload(t *testing.T) {
	for _, test := range []struct {
		name          string
		schemaVersion int
		payload       string
	}{
		{name: "missing tool", schemaVersion: 1, payload: `{"outcome":"succeeded"}`},
		{name: "empty tool", schemaVersion: 1, payload: `{"tool":"  ","outcome":"succeeded"}`},
		{name: "missing outcome", schemaVersion: 1, payload: `{"tool":"search_papers"}`},
		{name: "invalid outcome", schemaVersion: 1, payload: `{"tool":"search_papers","outcome":"private-outcome"}`},
		{name: "unknown field", schemaVersion: 1, payload: `{"tool":"search_papers","outcome":"succeeded","private-field":"private-value"}`},
		{name: "trailing bracket", schemaVersion: 1, payload: `{"tool":"search_papers","outcome":"succeeded"}]`},
		{name: "trailing brace", schemaVersion: 1, payload: `{"tool":"search_papers","outcome":"succeeded"}}`},
		{name: "multiple JSON values", schemaVersion: 1, payload: `{"tool":"search_papers","outcome":"succeeded"}{"tool":"read_paper","outcome":"failed"}`},
		{name: "mixed-case Tool key", schemaVersion: 1, payload: `{"Tool":"search_papers","outcome":"succeeded"}`},
		{name: "mixed-case Outcome key", schemaVersion: 1, payload: `{"tool":"search_papers","Outcome":"succeeded"}`},
		{name: "unsupported version", schemaVersion: 2, payload: `{"tool":"search_papers","outcome":"succeeded","private-version-marker":true}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := successfulTraceInput()
			input.Events[2].SchemaVersion = test.schemaVersion
			input.Events[2].Payload = json.RawMessage(test.payload)

			graph, err := research.ProjectTrace(input)
			if err == nil {
				t.Fatal("malformed tool event was accepted")
			}
			if graph.SuccessPath != nil {
				t.Fatalf("malformed tool event returned a success path: %#v", graph.SuccessPath)
			}
			for _, private := range []string{"private-outcome", "private-field", "private-value", "private-version-marker"} {
				if strings.Contains(err.Error(), private) {
					t.Fatalf("error echoes payload data %q: %v", private, err)
				}
			}
		})
	}
}

func TestProjectTraceRejectsInvalidTaskDependencies(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*research.TraceInput)
	}{
		{name: "self", mutate: func(input *research.TraceInput) { input.Tasks[0].Dependencies = []string{"a"} }},
		{name: "missing", mutate: func(input *research.TraceInput) { input.Tasks[1].Dependencies = []string{"missing"} }},
		{name: "cycle", mutate: func(input *research.TraceInput) {
			input.Tasks[0].Dependencies = []string{"b"}
			input.Tasks[1].Dependencies = []string{"a"}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := successfulTraceInput()
			test.mutate(&input)
			graph, err := research.ProjectTrace(input)
			if err == nil {
				t.Fatal("invalid dependency graph was accepted")
			}
			if graph.SuccessPath != nil {
				t.Fatalf("invalid graph returned a success path: %#v", graph.SuccessPath)
			}
		})
	}
}

func TestProjectTraceDeduplicatesIdenticalEventIDs(t *testing.T) {
	input := successfulTraceInput()
	identical := input.Events[2]
	input.Events = append(input.Events, identical)
	graph, err := research.ProjectTrace(input)
	if err != nil {
		t.Fatalf("identical event retry: %v", err)
	}
	toolNodes := 0
	activityEdges := 0
	for _, node := range graph.Nodes {
		if node.ID == "tool:decision" {
			toolNodes++
		}
	}
	for _, edge := range graph.Edges {
		if edge.Kind == "has_activity" && edge.Target == "tool:decision" {
			activityEdges++
		}
	}
	if toolNodes != 1 || activityEdges != 1 {
		t.Fatalf("duplicate retry produced %d nodes and %d edges", toolNodes, activityEdges)
	}
}

func TestProjectTraceRejectsConflictingDuplicateEventID(t *testing.T) {
	input := successfulTraceInput()
	conflict := input.Events[2]
	conflict.Actor = "different-actor"
	input.Events = append(input.Events, conflict)
	graph, err := research.ProjectTrace(input)
	if err == nil {
		t.Fatal("conflicting duplicate event ID was accepted")
	}
	if graph.SuccessPath != nil {
		t.Fatalf("conflicting events returned a success path: %#v", graph.SuccessPath)
	}
}

func TestRuntimeTraceGraphLoadsSnapshotOnlyExperimentsWithoutExecutor(t *testing.T) {
	configuration := loadConfig(t)
	configuration.Runtime.DataDir = t.TempDir()
	runtime, err := research.NewPersistent(configuration, research.DemoFactory())
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	store, err := storage.Open(filepath.Join(configuration.Runtime.DataDir, "autoresearch.db"))
	if err != nil {
		t.Fatal(err)
	}
	record := experiment.Record{ID: "snapshot-failed", RunID: configuration.Name, Status: experiment.StatusFailed}
	if err := store.SaveExperiment(context.Background(), record); err != nil {
		store.Close()
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	graph, err := runtime.TraceGraph(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	node := requireTraceNode(t, graph, "experiment:snapshot-failed")
	if node.Status != "failed" || !node.Dead || node.DeadReason != "failed" {
		t.Fatalf("snapshot-only experiment = %#v", node)
	}
	if graph.RunID != configuration.Name || graph.EventSequence != uint64(len(runtime.Events())) {
		t.Fatalf("runtime graph metadata = %#v", graph)
	}
}
