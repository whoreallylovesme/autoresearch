package research

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/whoreallylovesme/autoresearch/internal/scheduler"
)

func TestExecuteRecordsSuccessfulToolEvent(t *testing.T) {
	runtime := newToolRuntime(t)
	expected, err := json.Marshal(runtime.budget.Status())
	if err != nil {
		t.Fatal(err)
	}
	before := len(runtime.Events())

	result, err := runtime.Execute(context.Background(), "chief", "get_budget_status", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if string(result) != string(expected) {
		t.Fatalf("Execute() result = %s, want %s", result, expected)
	}
	events := runtime.Events()
	if len(events) != before+1 {
		t.Fatalf("events after one dispatch = %d, want %d", len(events), before+1)
	}
	event := requireSingleToolEvent(t, events, "chief", "get_budget_status", "succeeded")
	if event.TaskID != "" {
		t.Fatalf("task_id = %q, want empty", event.TaskID)
	}
}

func TestExecuteRecordsFailedToolEvent(t *testing.T) {
	runtime := newToolRuntime(t)
	before := len(runtime.Events())

	result, err := runtime.Execute(context.Background(), "chief", "get_agent_status", json.RawMessage(`{"agent_id":"missing-private-agent"}`))
	if result != nil {
		t.Fatalf("Execute() result = %s, want nil", result)
	}
	if err == nil || err.Error() != "agent not found" {
		t.Fatalf("Execute() error = %v, want agent not found", err)
	}
	events := runtime.Events()
	if len(events) != before+1 {
		t.Fatalf("events after one dispatch = %d, want %d", len(events), before+1)
	}
	event := requireSingleToolEvent(t, events, "chief", "get_agent_status", "failed")
	if strings.Contains(string(event.Payload), "missing-private-agent") || strings.Contains(string(event.Payload), "agent not found") {
		t.Fatalf("tool payload contains sensitive input or error text: %s", event.Payload)
	}
}

func TestExecuteSanitizesUnknownToolName(t *testing.T) {
	runtime := newToolRuntime(t)
	const name = "unimplemented_private_tool"

	result, err := runtime.Execute(context.Background(), "chief", name, json.RawMessage(`{"query":"private-query","code":"private-code"}`))
	if result != nil {
		t.Fatalf("Execute() result = %s, want nil", result)
	}
	expectedError := "tool " + name + " is not available in the minimal runtime"
	if err == nil || err.Error() != expectedError {
		t.Fatalf("Execute() error = %v, want %q", err, expectedError)
	}
	event := requireSingleToolEvent(t, runtime.Events(), "chief", "unknown", "failed")
	if strings.Contains(string(event.Payload), name) || strings.Contains(string(event.Payload), "private-query") || strings.Contains(string(event.Payload), "private-code") {
		t.Fatalf("tool payload contains unapproved data: %s", event.Payload)
	}
	if event.TaskID != "" {
		t.Fatalf("task_id = %q, want empty", event.TaskID)
	}
}

func TestExecuteToolEventTaskAssociation(t *testing.T) {
	t.Run("worker current task", func(t *testing.T) {
		runtime := newToolRuntime(t)
		task := scheduler.Task{ID: "worker-current", Role: "baby-scientist"}
		if err := runtime.scheduler.Submit(task); err != nil {
			t.Fatal(err)
		}
		runtime.agents["worker-1"].status.CurrentTask = task.ID

		if _, err := runtime.Execute(context.Background(), "worker-1", "get_budget_status", json.RawMessage(`{}`)); err != nil {
			t.Fatal(err)
		}
		event := requireSingleToolEvent(t, runtime.Events(), "worker-1", "get_budget_status", "succeeded")
		if event.TaskID != task.ID {
			t.Fatalf("task_id = %q, want %q", event.TaskID, task.ID)
		}
	})

	t.Run("valid task scoped argument", func(t *testing.T) {
		runtime := newToolRuntime(t)
		task := scheduler.Task{ID: "scoped-task", Role: "baby-scientist"}
		if err := runtime.scheduler.Submit(task); err != nil {
			t.Fatal(err)
		}

		result, err := runtime.Execute(context.Background(), "chief", "reprioritize_task", json.RawMessage(`{"task_id":"scoped-task","priority":7}`))
		if err != nil || string(result) != `{"reprioritized":true}` {
			t.Fatalf("Execute() = %s, %v", result, err)
		}
		event := requireSingleToolEvent(t, runtime.Events(), "chief", "reprioritize_task", "succeeded")
		if event.TaskID != task.ID {
			t.Fatalf("task_id = %q, want %q", event.TaskID, task.ID)
		}
	})

	t.Run("invalid task scoped argument", func(t *testing.T) {
		runtime := newToolRuntime(t)

		if _, err := runtime.Execute(context.Background(), "chief", "reprioritize_task", json.RawMessage(`{"task_id":"not-a-task","priority":7}`)); err == nil {
			t.Fatal("Execute() error = nil")
		}
		event := requireSingleToolEvent(t, runtime.Events(), "chief", "reprioritize_task", "failed")
		if event.TaskID != "" {
			t.Fatalf("task_id = %q, want empty", event.TaskID)
		}
	})

	t.Run("returned new task ID", func(t *testing.T) {
		runtime := newToolRuntime(t)
		runtime.status.State = StateRunning

		result, err := runtime.Execute(context.Background(), "chief", "delegate_task", json.RawMessage(`{"title":"Trace task","description":"Exercise task association","role":"baby-scientist","idempotency_key":"trace-association"}`))
		if err != nil {
			t.Fatal(err)
		}
		var response struct {
			TaskID string `json:"task_id"`
		}
		if err := json.Unmarshal(result, &response); err != nil {
			t.Fatal(err)
		}
		if response.TaskID == "" {
			t.Fatal("created task ID is empty")
		}
		event := requireSingleToolEvent(t, runtime.Events(), "chief", "delegate_task", "succeeded")
		if event.TaskID != response.TaskID {
			t.Fatalf("task_id = %q, want returned %q", event.TaskID, response.TaskID)
		}
	})

	t.Run("failed creation has no phantom task", func(t *testing.T) {
		runtime := newToolRuntime(t)
		runtime.status.State = StateRunning

		if _, err := runtime.Execute(context.Background(), "chief", "create_task", json.RawMessage(`{"task_id":"phantom-create","title":"Incomplete task","role":"baby-scientist","idempotency_key":"failed-create"}`)); err == nil {
			t.Fatal("Execute() error = nil")
		}
		event := requireSingleToolEvent(t, runtime.Events(), "chief", "create_task", "failed")
		if event.TaskID != "" {
			t.Fatalf("task_id = %q, want empty", event.TaskID)
		}
		if _, ok := runtime.scheduler.Get("phantom-create"); ok {
			t.Fatal("failed creation submitted phantom-create")
		}
	})

	t.Run("hypothesis ID is not a task ID", func(t *testing.T) {
		runtime := newToolRuntime(t)

		if _, err := runtime.Execute(context.Background(), "chief", "register_hypothesis", json.RawMessage(`{"id":"hypothesis-not-a-task","description":"No task link should be inferred","task_ids":["also-not-a-task"]}`)); err != nil {
			t.Fatal(err)
		}
		event := requireSingleToolEvent(t, runtime.Events(), "chief", "register_hypothesis", "succeeded")
		if event.TaskID != "" {
			t.Fatalf("task_id = %q, want empty", event.TaskID)
		}
	})
}

func TestCancelTaskEventPersistsAcrossReload(t *testing.T) {
	configuration := loadConfigForDirective(t)
	configuration.Runtime.DataDir = t.TempDir()
	runtime, err := NewPersistent(configuration, DemoFactory())
	if err != nil {
		t.Fatal(err)
	}
	runtime.status.State = StateRunning
	_, err = runtime.Execute(context.Background(), "chief", "create_task", json.RawMessage(`{"task_id":"cancel-durable","title":"Durable cancellation","description":"Verify cancellation survives reload","role":"baby-scientist","idempotency_key":"cancel-durable"}`))
	if err != nil {
		t.Fatal(err)
	}
	before := len(runtime.Events())

	result, err := runtime.Execute(context.Background(), "chief", "cancel_task", json.RawMessage(`{"task_id":"cancel-durable"}`))
	if err != nil || string(result) != `{"cancelled":true}` {
		t.Fatalf("Execute() = %s, %v", result, err)
	}
	events := runtime.Events()
	if len(events) != before+2 {
		t.Fatalf("events added by cancellation = %d, want task.cancelled and agent.tool_called", len(events)-before)
	}
	if events[before].Type != "task.cancelled" || events[before].TaskID != "cancel-durable" || events[before].Actor != "chief" {
		t.Fatalf("cancellation domain event = %#v", events[before])
	}
	if events[before+1].Type != "agent.tool_called" || events[before+1].TaskID != "cancel-durable" {
		t.Fatalf("cancellation tool event = %#v", events[before+1])
	}
	if runtime.persistentErr != nil {
		t.Fatalf("persistence error = %v", runtime.persistentErr)
	}
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := NewPersistent(configuration, DemoFactory())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	task, ok := reopened.scheduler.Get("cancel-durable")
	if !ok || task.State != scheduler.StateCancelled {
		t.Fatalf("reloaded task = %#v, present = %t", task, ok)
	}
	var cancellations []Event
	for _, event := range reopened.Events() {
		if event.Type == "task.cancelled" && event.TaskID == "cancel-durable" {
			cancellations = append(cancellations, event)
		}
	}
	if len(cancellations) != 1 || cancellations[0].Actor != "chief" {
		t.Fatalf("reloaded task.cancelled events = %#v", cancellations)
	}
}

func TestToolEventUsesPreDispatchTaskAssociation(t *testing.T) {
	runtime := newToolRuntime(t)
	arguments := json.RawMessage(`{"task_id":"created-after-return","priority":7}`)
	runtime.mu.Lock()
	taskID := runtime.captureToolTaskIDLocked("chief", "reprioritize_task", arguments)
	runtime.mu.Unlock()

	result, executeErr := runtime.executeDispatcher(context.Background(), "chief", "reprioritize_task", arguments)
	if result != nil || !errors.Is(executeErr, scheduler.ErrTaskNotFound) {
		t.Fatalf("executeDispatcher() = %s, %v, want nil, ErrTaskNotFound", result, executeErr)
	}
	if err := runtime.scheduler.Submit(scheduler.Task{ID: "created-after-return", Role: "baby-scientist"}); err != nil {
		t.Fatal(err)
	}
	runtime.mu.Lock()
	runtime.recordEventLocked("agent.tool_called", "chief", taskID, map[string]string{"tool": "reprioritize_task", "outcome": "failed"})
	runtime.mu.Unlock()

	event := requireSingleToolEvent(t, runtime.Events(), "chief", "reprioritize_task", "failed")
	if event.TaskID != "" {
		t.Fatalf("task_id = %q, want empty pre-dispatch association", event.TaskID)
	}
}

func TestRepeatedCancelTaskDoesNotPersistAnotherEvent(t *testing.T) {
	runtime := newPersistentCancellationRuntime(t, "cancel-repeat")
	result, err := runtime.Execute(context.Background(), "chief", "cancel_task", json.RawMessage(`{"task_id":"cancel-repeat"}`))
	if err != nil || string(result) != `{"cancelled":true}` {
		t.Fatalf("first Execute() = %s, %v", result, err)
	}
	before := len(runtime.Events())

	result, err = runtime.Execute(context.Background(), "chief", "cancel_task", json.RawMessage(`{"task_id":"cancel-repeat"}`))
	if err != nil || string(result) != `{"cancelled":true}` {
		t.Fatalf("repeated Execute() = %s, %v", result, err)
	}
	events := runtime.Events()
	if len(events) != before+1 || events[len(events)-1].Type != "agent.tool_called" {
		t.Fatalf("repeated cancellation added events = %#v, want only agent.tool_called", events[before:])
	}
	if runtime.persistentErr != nil {
		t.Fatalf("persistence error = %v", runtime.persistentErr)
	}
	configuration := runtime.configuration
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewPersistent(configuration, DemoFactory())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var cancellations int
	for _, event := range reopened.Events() {
		if event.Type == "task.cancelled" && event.TaskID == "cancel-repeat" {
			cancellations++
		}
	}
	if cancellations != 1 {
		t.Fatalf("persisted task.cancelled count = %d, want 1", cancellations)
	}
}

func TestCancelTerminalTaskDoesNotPersistCancellation(t *testing.T) {
	for _, state := range []scheduler.State{scheduler.StateCompleted, scheduler.StateFailed} {
		t.Run(string(state), func(t *testing.T) {
			taskID := "cancel-terminal-" + string(state)
			runtime := newPersistentCancellationRuntime(t, taskID)
			lease, err := runtime.scheduler.Lease(context.Background(), scheduler.Worker{ID: "test-worker", Roles: []string{"baby-scientist"}})
			if err != nil {
				t.Fatal(err)
			}
			runtime.mu.Lock()
			switch state {
			case scheduler.StateCompleted:
				err = runtime.scheduler.Complete(lease.ID, lease.FencingToken, scheduler.Result{Output: "done"})
				runtime.persistTaskEventLocked(taskID, "task.completed", "test-worker", nil)
			case scheduler.StateFailed:
				err = runtime.scheduler.Fail(lease.ID, lease.FencingToken, errors.New("terminal failure"), false)
				runtime.persistTaskEventLocked(taskID, "task.failed", "test-worker", nil)
			}
			runtime.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			before := len(runtime.Events())

			result, err := runtime.Execute(context.Background(), "chief", "cancel_task", json.RawMessage(`{"task_id":"`+taskID+`"}`))
			if err != nil || string(result) != `{"cancelled":true}` {
				t.Fatalf("Execute() = %s, %v", result, err)
			}
			events := runtime.Events()
			if len(events) != before+1 || events[len(events)-1].Type != "agent.tool_called" {
				t.Fatalf("terminal cancellation added events = %#v, want only agent.tool_called", events[before:])
			}
			task, _ := runtime.scheduler.Get(taskID)
			if task.State != state {
				t.Fatalf("task state = %s, want %s", task.State, state)
			}
			if runtime.persistentErr != nil {
				t.Fatalf("persistence error = %v", runtime.persistentErr)
			}
			configuration := runtime.configuration
			if err := runtime.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := NewPersistent(configuration, DemoFactory())
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			task, ok := reopened.scheduler.Get(taskID)
			if !ok || task.State != state {
				t.Fatalf("reloaded task = %#v, present = %t, want state %s", task, ok, state)
			}
			for _, event := range reopened.Events() {
				if event.Type == "task.cancelled" && event.TaskID == taskID {
					t.Fatalf("false task.cancelled persisted after %s: %#v", state, event)
				}
			}
		})
	}
}

func newPersistentCancellationRuntime(t *testing.T, taskID string) *Runtime {
	t.Helper()
	configuration := loadConfigForDirective(t)
	configuration.Runtime.DataDir = t.TempDir()
	runtime, err := NewPersistent(configuration, DemoFactory())
	if err != nil {
		t.Fatal(err)
	}
	runtime.status.State = StateRunning
	arguments, err := json.Marshal(map[string]string{
		"task_id": taskID, "title": "Cancellation regression", "description": "Exercise durable cancellation transitions",
		"role": "baby-scientist", "idempotency_key": "setup-" + taskID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Execute(context.Background(), "chief", "create_task", arguments); err != nil {
		t.Fatal(err)
	}
	return runtime
}

func newToolRuntime(t *testing.T) *Runtime {
	t.Helper()
	runtime, err := New(loadConfigForDirective(t), DemoFactory())
	if err != nil {
		t.Fatal(err)
	}
	return runtime
}

func requireSingleToolEvent(t *testing.T, events []Event, actor, tool, outcome string) Event {
	t.Helper()
	var matches []Event
	for _, event := range events {
		if event.Type == "agent.tool_called" {
			matches = append(matches, event)
		}
	}
	if len(matches) != 1 {
		t.Fatalf("agent.tool_called events = %d, want 1; all events = %#v", len(matches), events)
	}
	event := matches[0]
	if event.SchemaVersion != 1 || event.Actor != actor {
		t.Fatalf("event schema_version = %d, actor = %q; want 1, %q", event.SchemaVersion, event.Actor, actor)
	}
	var payload map[string]string
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		t.Fatalf("decode tool payload: %v", err)
	}
	expected := map[string]string{"tool": tool, "outcome": outcome}
	if !reflect.DeepEqual(payload, expected) {
		t.Fatalf("tool payload = %#v, want %#v", payload, expected)
	}
	return event
}
