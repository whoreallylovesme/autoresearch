# Event Store and Persistence

**Implementation status:** Milestone 2 implements the SQLite WAL schema, ordered migrations, transactional task/finding/message/event completion, run and budget snapshots, content-addressed artifact metadata, checkpoints, and restart recovery. Runtime events carry stable IDs, run IDs, per-run sequences, schema versions, timestamps, actors, and JSON payloads.

## Contract

Every event contains a stable UUID, run ID, monotonically increasing per-run sequence, UTC timestamp, event type, schema version, actor, optional correlation and causation IDs, and structured JSON payload. The per-run sequence is the UI and replay ordering key; wall time is not unique.

Events are append-only. Payload schemas are versioned and decoded strictly for runtime consumers. Sensitive values, authorization headers, and raw secret-bearing configuration are redacted before persistence.

## Transaction model

A state transition, its outbox/message changes, budget accounting, and corresponding events commit in one SQLite transaction. The API streams committed events by sequence and supports resume with `Last-Event-ID`. A client reconnects with its last sequence rather than relying on a lossy in-memory channel.

## Snapshots versus replay

Current agent, task, message, graph, budget, and experiment tables are transactional snapshots optimized for queries and scheduling. The event log provides audit, replay, debugging, and metrics. Full event sourcing is intentionally avoided where it would complicate correctness without benefit.

## SQLite

Migrations are ordered, transactional, and recorded in a schema table. WAL mode, foreign keys, busy timeout, and a single process writer are required. Checkpoints coordinate SQLite backup with artifact manifests. Filesystem artifacts are content-addressed and checksummed; database references become visible only after durable file writes.

## Recovery

Graceful shutdown cancels contexts, stops new leases, waits for bounded cleanup, and checkpoints. Forced termination tests verify that committed work remains, partial reservations follow recovery policy, stale leases are fenced, and uncommitted transitions disappear atomically.

## Event families

Research, agent, task, hypothesis, paper, experiment, budget, human, executor, verification, and artifact events use dot-separated names such as `task.completed` and `budget.threshold_reached`. Unknown event types remain preserved for forward-compatible audit even if an older UI cannot render them richly.

## Decision trace events

**Branch design status:** the following event additions are part of the approved decision-trace design; their integrated acceptance is tracked separately.

### Sanitized tool outcome

After each normal dispatcher return from `Runtime.Execute`, the runtime emits exactly one durable `agent.tool_called` event. This applies to success and dispatcher error returns without changing the original result and error. The event uses the existing agent ID as `actor` and the existing `research.Event` envelope; it does not add correlation or causation IDs.

```json
{
  "id": "event-123",
  "run_id": "run-123",
  "schema_version": 1,
  "sequence": 42,
  "type": "agent.tool_called",
  "timestamp": "2026-01-01T00:00:00Z",
  "actor": "chief",
  "task_id": "task-7",
  "payload": {
    "tool": "delegate_task",
    "outcome": "succeeded"
  }
}
```

The payload allowlist contains only `tool` and `outcome`. The tool is the implemented tool name, or `unknown` for an unknown dispatcher name; the outcome is `succeeded` or `failed`. Do not add raw arguments, results, prompts, code, queries, error strings, reasoning, tokens, or provider metadata.

`task_id` is optional and appears only for a proven association: the worker's current task, a valid task ID for a task-scoped tool, or the returned task ID after successful create/delegate. Failed creation has no new task link. Experiment and hypothesis IDs are never reinterpreted as task IDs.

If the dispatcher records a domain event, the domain event precedes the tool event. This deterministic ordering does not create a causal relationship. Calls rejected by `agent.executeTool` before `Runtime.Execute`—including permission and malformed-JSON pre-dispatch rejections—are outside this event's coverage, so the trace is not a record of every proposed call.

### Durable cancellation

The existing `cancel_task` transition records `task.cancelled` through the existing task event path, making new cancellations durable across reload. When cancellation is invoked through the dispatcher, this domain event precedes its `agent.tool_called` event. A `task.cancelled` event is emitted only on a real scheduler transition; repeated or terminal no-op cancellation emits none. History is not backfilled, and cancellations are not synthesized for old runs.
