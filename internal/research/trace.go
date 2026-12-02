package research

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/whoreallylovesme/autoresearch/internal/experiment"
	"github.com/whoreallylovesme/autoresearch/internal/scheduler"
)

type TraceInput struct {
	Run         Status
	Tasks       []scheduler.Task
	Experiments []experiment.Record
	Findings    []Finding
	Events      []Event
}

type TraceGraph struct {
	SchemaVersion int               `json:"schema_version"`
	RunID         string            `json:"run_id"`
	EventSequence uint64            `json:"event_sequence"`
	Nodes         []TraceNode       `json:"nodes"`
	Edges         []TraceEdge       `json:"edges"`
	SuccessPath   *TraceSuccessPath `json:"success_path,omitempty"`
}

type TraceNode struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	Status     string `json:"status"`
	Actor      string `json:"actor,omitempty"`
	TaskID     string `json:"task_id,omitempty"`
	Tool       string `json:"tool,omitempty"`
	EventID    string `json:"event_id,omitempty"`
	Sequence   uint64 `json:"sequence,omitempty"`
	Dead       bool   `json:"dead,omitempty"`
	DeadReason string `json:"dead_reason,omitempty"`
}

type TraceEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
}

type TraceSuccessPath struct {
	NodeIDs []string `json:"node_ids"`
	EdgeIDs []string `json:"edge_ids"`
}

func ProjectTrace(input TraceInput) (TraceGraph, error) {
	if err := validateTraceDependencies(input.Tasks); err != nil {
		return TraceGraph{}, err
	}
	graph := TraceGraph{
		SchemaVersion: 1,
		RunID:         input.Run.ID,
		Nodes:         make([]TraceNode, 0),
		Edges:         make([]TraceEdge, 0),
	}
	researchID := "research:" + input.Run.ID
	researchLabel := input.Run.Name
	if researchLabel == "" {
		researchLabel = input.Run.ID
	}
	graph.Nodes = append(graph.Nodes, TraceNode{ID: researchID, Kind: "research", Label: researchLabel, Status: string(input.Run.State)})

	events := append([]Event(nil), input.Events...)
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].Sequence != events[j].Sequence {
			return events[i].Sequence < events[j].Sequence
		}
		return events[i].ID < events[j].ID
	})
	seenEvents := make(map[string]Event, len(events))
	uniqueEvents := make([]Event, 0, len(events))
	for _, event := range events {
		if first, exists := seenEvents[event.ID]; exists {
			if !traceSameEvent(first, event) {
				return TraceGraph{}, fmt.Errorf("conflicting duplicate event ID %s", event.ID)
			}
			continue
		}
		seenEvents[event.ID] = event
		uniqueEvents = append(uniqueEvents, event)
	}
	events = uniqueEvents

	taskIDs := make(map[string]bool, len(input.Tasks))
	for _, task := range input.Tasks {
		taskIDs[task.ID] = true
	}
	completed := false
	for _, event := range events {
		graph.EventSequence = event.Sequence
		if event.Type == "research.completed" {
			completed = true
		}
		if event.Type != "agent.tool_called" {
			continue
		}
		if event.SchemaVersion != 1 {
			return TraceGraph{}, fmt.Errorf("unsupported schema version for tool event %s", event.ID)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(event.Payload, &fields); err != nil || len(fields) != 2 {
			return TraceGraph{}, fmt.Errorf("invalid tool event payload for event %s", event.ID)
		}
		rawTool, hasTool := fields["tool"]
		rawOutcome, hasOutcome := fields["outcome"]
		if !hasTool || !hasOutcome {
			return TraceGraph{}, fmt.Errorf("invalid tool event payload for event %s", event.ID)
		}
		var tool, outcome string
		if json.Unmarshal(rawTool, &tool) != nil || json.Unmarshal(rawOutcome, &outcome) != nil {
			return TraceGraph{}, fmt.Errorf("invalid tool event payload for event %s", event.ID)
		}
		if strings.TrimSpace(tool) == "" || (outcome != "succeeded" && outcome != "failed") {
			return TraceGraph{}, fmt.Errorf("invalid tool event payload for event %s", event.ID)
		}
		toolID := "tool:" + event.ID
		node := TraceNode{ID: toolID, Kind: "tool_call", Label: tool, Status: outcome, Actor: event.Actor, TaskID: event.TaskID, Tool: tool, EventID: event.ID, Sequence: event.Sequence}
		if outcome == "failed" {
			node.Dead = true
			node.DeadReason = "failed"
		}
		graph.Nodes = append(graph.Nodes, node)
		source := researchID
		if taskIDs[event.TaskID] {
			source = "task:" + event.TaskID
		}
		graph.Edges = append(graph.Edges, traceEdge("has_activity", source, toolID))
	}

	taskDeadReasons := traceTaskDeadReasons(input.Tasks)
	if traceTerminal(input.Run.State) {
		for _, task := range input.Tasks {
			if task.State != scheduler.StateCompleted && taskDeadReasons[task.ID] == "" {
				taskDeadReasons[task.ID] = "run_" + string(input.Run.State)
			}
		}
	}
	for _, task := range input.Tasks {
		node := TraceNode{ID: "task:" + task.ID, Kind: "task", Label: traceTaskLabel(task), Status: string(task.State), Actor: task.AssignedAgent, DeadReason: taskDeadReasons[task.ID]}
		node.Dead = node.DeadReason != ""
		graph.Nodes = append(graph.Nodes, node)
		graph.Edges = append(graph.Edges, traceEdge("contains", researchID, "task:"+task.ID))
		for _, dependency := range task.Dependencies {
			graph.Edges = append(graph.Edges, traceEdge("depends_on", "task:"+dependency, "task:"+task.ID))
		}
	}
	for _, record := range input.Experiments {
		node := TraceNode{ID: "experiment:" + record.ID, Kind: "experiment", Label: record.ID, Status: string(record.Status), DeadReason: traceExperimentDeadReason(record.Status, input.Run.State)}
		node.Dead = node.DeadReason != ""
		graph.Nodes = append(graph.Nodes, node)
		graph.Edges = append(graph.Edges, traceEdge("contains", researchID, "experiment:"+record.ID))
	}
	if completed {
		conclusionID := "conclusion:" + input.Run.ID
		graph.Nodes = append(graph.Nodes, TraceNode{ID: conclusionID, Kind: "conclusion", Label: "Conclusion", Status: "completed"})
		graph.Edges = append(graph.Edges, traceEdge("contains", researchID, conclusionID))
		for _, task := range input.Tasks {
			if task.State == scheduler.StateCompleted {
				graph.Edges = append(graph.Edges, traceEdge("requires", "task:"+task.ID, conclusionID))
			}
		}
		for _, record := range input.Experiments {
			if record.Status == experiment.StatusVerified {
				graph.Edges = append(graph.Edges, traceEdge("requires", "experiment:"+record.ID, conclusionID))
			}
		}
	}

	seenEdges := make(map[string]bool, len(graph.Edges))
	uniqueEdges := make([]TraceEdge, 0, len(graph.Edges))
	for _, edge := range graph.Edges {
		if seenEdges[edge.ID] {
			continue
		}
		seenEdges[edge.ID] = true
		uniqueEdges = append(uniqueEdges, edge)
	}
	graph.Edges = uniqueEdges
	sort.Slice(graph.Nodes, func(i, j int) bool { return graph.Nodes[i].ID < graph.Nodes[j].ID })
	sort.Slice(graph.Edges, func(i, j int) bool { return graph.Edges[i].ID < graph.Edges[j].ID })
	if traceOperationallySuccessful(input, completed) {
		graph.SuccessPath = &TraceSuccessPath{NodeIDs: make([]string, 0), EdgeIDs: make([]string, 0)}
		for _, node := range graph.Nodes {
			if node.Kind != "tool_call" {
				graph.SuccessPath.NodeIDs = append(graph.SuccessPath.NodeIDs, node.ID)
			}
		}
		for _, edge := range graph.Edges {
			if edge.Kind != "has_activity" {
				graph.SuccessPath.EdgeIDs = append(graph.SuccessPath.EdgeIDs, edge.ID)
			}
		}
		sort.Strings(graph.SuccessPath.NodeIDs)
		sort.Strings(graph.SuccessPath.EdgeIDs)
	}
	return graph, nil
}

func traceOperationallySuccessful(input TraceInput, completionEvent bool) bool {
	if input.Run.State != StateCompleted || !completionEvent || len(input.Tasks) == 0 {
		return false
	}
	criticism := false
	for _, finding := range input.Findings {
		if finding.Kind == "criticism" {
			criticism = true
			break
		}
	}
	if !criticism {
		return false
	}
	for _, task := range input.Tasks {
		if task.State != scheduler.StateCompleted {
			return false
		}
	}
	for _, record := range input.Experiments {
		if record.Status != experiment.StatusVerified {
			return false
		}
	}
	return true
}

func (r *Runtime) TraceGraph(ctx context.Context) (TraceGraph, error) {
	r.mu.Lock()
	input := TraceInput{
		Run:      r.status,
		Tasks:    r.scheduler.List(),
		Findings: append([]Finding(nil), r.findings...),
		Events:   append([]Event(nil), r.events...),
	}
	input.Run.Budget = r.budget.Status()
	execution := r.execution
	persistence := r.persistence
	runID := r.status.ID
	r.mu.Unlock()

	var err error
	if execution != nil {
		input.Experiments, err = execution.manager.List(ctx)
	} else if persistence != nil {
		input.Experiments, err = persistence.store.LoadExperiments(ctx, runID)
	}
	if err != nil {
		return TraceGraph{}, fmt.Errorf("read trace experiments: %w", err)
	}
	return ProjectTrace(input)
}

func validateTraceDependencies(tasks []scheduler.Task) error {
	byID := make(map[string]scheduler.Task, len(tasks))
	ids := make([]string, 0, len(tasks))
	for _, task := range tasks {
		byID[task.ID] = task
		ids = append(ids, task.ID)
	}
	for _, task := range tasks {
		for _, dependency := range task.Dependencies {
			if dependency == task.ID {
				return fmt.Errorf("task %s cannot depend on itself", task.ID)
			}
			if _, exists := byID[dependency]; !exists {
				return fmt.Errorf("task %s dependency %s does not exist", task.ID, dependency)
			}
		}
	}
	sort.Strings(ids)
	visiting := make(map[string]bool, len(tasks))
	visited := make(map[string]bool, len(tasks))
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("task dependency cycle includes %s", id)
		}
		if visited[id] {
			return nil
		}
		visiting[id] = true
		dependencies := append([]string(nil), byID[id].Dependencies...)
		sort.Strings(dependencies)
		for _, dependency := range dependencies {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		visiting[id] = false
		visited[id] = true
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func traceSameEvent(first, other Event) bool {
	return first.ID == other.ID && first.RunID == other.RunID && first.SchemaVersion == other.SchemaVersion && first.Sequence == other.Sequence && first.Type == other.Type && first.Timestamp.Equal(other.Timestamp) && first.Actor == other.Actor && first.TaskID == other.TaskID && bytes.Equal(first.Payload, other.Payload)
}

func traceTaskDeadReasons(tasks []scheduler.Task) map[string]string {
	reasons := make(map[string]string, len(tasks))
	for _, task := range tasks {
		switch task.State {
		case scheduler.StateFailed:
			reasons[task.ID] = "failed"
		case scheduler.StateCancelled:
			reasons[task.ID] = "cancelled"
		}
	}
	for {
		changed := false
		for _, task := range tasks {
			if reasons[task.ID] != "" {
				continue
			}
			for _, dependency := range task.Dependencies {
				if reasons[dependency] != "" {
					reasons[task.ID] = "dependency_dead"
					changed = true
					break
				}
			}
		}
		if !changed {
			return reasons
		}
	}
}

func traceExperimentDeadReason(status experiment.Status, runState State) string {
	switch status {
	case experiment.StatusFailed, experiment.StatusCancelled, experiment.StatusRefuted, experiment.StatusInconclusive:
		return string(status)
	}
	if traceTerminal(runState) && status != experiment.StatusVerified {
		return "run_" + string(runState)
	}
	return ""
}

func traceTerminal(state State) bool {
	return state == StateCompleted || state == StateFailed || state == StateCancelled
}

func traceTaskLabel(task scheduler.Task) string {
	if task.Title != "" {
		return task.Title
	}
	return task.ID
}

func traceEdge(kind, source, target string) TraceEdge {
	return TraceEdge{ID: kind + ":" + source + "->" + target, Source: source, Target: target, Kind: kind}
}
