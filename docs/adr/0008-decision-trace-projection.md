# ADR 0008: Project sanitized decision traces from durable events

Status: Accepted

This ADR records the approved design for `feat/decision-trace-graph`. Implementation and integrated acceptance are verified separately; this document is not a test result.

## Context

Operators need to inspect delegation, dependencies, completion requirements, observed tool activity, and dead branches without treating agent output as private reasoning or scientific proof. The existing scientific graph represents claims and evidence, while the event store and current snapshots already contain the operational facts needed for a trace.

Tool telemetry can easily leak sensitive arguments, source code, queries, outputs, provider details, or error text. A second telemetry store would also create another consistency and retention boundary. Historical runs cannot gain tool events retroactively, and an observed association between a task and a tool call does not prove causation.

## Decision

### Record minimal operational events

Emit exactly one durable `agent.tool_called` event after each normal `Runtime.Execute` dispatcher return. Use the existing agent ID as `actor`, include `task_id` only when the task association is proven, and restrict the payload to the implemented `tool` name (or `unknown`) and an outcome of `succeeded` or `failed`. Preserve the dispatcher's original result and error. If a dispatcher records a domain event, that event precedes the tool event; the ordering does not establish causation.

Permission and malformed-JSON rejections made before dispatch are outside this event's coverage. Do not persist raw arguments, results, prompts, code, queries, error strings, reasoning, tokens, or provider metadata. Do not invent correlation or causation identifiers.

Persist `task.cancelled` through the existing task event path only on a real scheduler transition. Repeated cancellation or cancellation of a terminal task is a no-op and emits no `task.cancelled` event. Do not backfill cancellations for historical runs.

### Build a read-only projection

Derive `GET /api/v1/trace/graph` from ordered durable events plus current snapshots. Add no trace tables, migrations, write path, or telemetry backend. Keep `GET /api/v1/graph` as the scientific graph API.

The trace response contains `research`, `task`, `experiment`, `conclusion`, and `tool_call` nodes connected by `contains`, `depends_on`, `has_activity`, and `requires` edges. Explicit scheduler prerequisites may converge as multiple `depends_on` edges on one node; never introduce a synthetic merge node. `has_activity` records an observed task/run association only, not causal proof.

Use per-run event sequence for temporal input ordering, then sort projection output deterministically. Reject dependency cycles, self-dependencies, missing dependencies, and conflicting duplicate event IDs. An identical repeated event ID uses its first occurrence. Include snapshot-only experiments and retain snapshot-truthful statuses.

Expose `success_path` only for a completed run with `research.completed`, all tasks completed, all experiments verified, and independent criticism. It contains structural nodes and `contains`/`depends_on`/`requires` edges only, excluding tool nodes and `has_activity`. It certifies operational completion, not scientific truth.

Mark failed and cancelled tasks dead and propagate `dependency_dead` to their dependents. Recovery-aware snapshots prevent an isolated `task.failed` or `retry_wait` event from permanently killing recovered work. Terminal non-verified experiments are dead. Failed tool calls are dead leaves but do not kill their associated tasks; successful tool calls are not scientific verification.

### Provide a separate control-center view

Add authenticated `/trace` with server-side `GET /runtime/trace/graph` and normalized `GET /internal/trace/elements` proxy routes. Use the existing vendored Cytoscape library and an accessible semantic table of the same filtered nodes. Provide actor, status, dead, and success filters, textual status, node details, pan/zoom/fit controls, and a legend distinguishing dependency/required edges from dotted observed-activity edges.

Refresh on tool and relevant domain events with at most one active request plus one queued request. Ignore stale `event_sequence` responses. Preserve the existing `/graph` scientific view and its behavior.

## Consequences

### Benefits

- Operators receive a deterministic operational explanation without exposing chain-of-thought or raw tool data.
- The projection reuses durable ordering and snapshot recovery semantics without adding storage or write consistency risks.
- Structural completion, observed activity, dead work, and scientific evidence remain distinct concepts.
- Historical runs remain useful through structural nodes without fabricated historical tool decisions.

### Costs and limitations

- Events and snapshots can grow the work required to build a projection; this slice favors a simple read-only implementation over a new indexed store.
- Tool coverage begins when instrumentation is deployed. Pre-dispatch rejections and historical uninstrumented calls are absent.
- `has_activity` cannot explain why an agent chose a tool, and `success_path` cannot establish scientific correctness.
- The trace has no `until` parameter or playback in this slice. Existing event playback remains separate.
- Snapshot/status defects or invalid dependency data can limit or reject projection; the view must not repair them silently.

## Alternatives considered

### Enrich the scientific graph with operational activity

Rejected. Scientific claims/evidence and operational execution answer different questions and have different verification semantics. Separate APIs and views prevent tool activity from appearing to verify a claim.

### Store raw tool envelopes or private reasoning

Rejected. Raw envelopes create unnecessary confidentiality and retention risk, while private reasoning is neither required nor an authoritative operational record. The two-field payload is sufficient for observed activity.

### Add projection tables or a telemetry backend

Deferred. Ordered events and snapshots satisfy this slice without migrations or another consistency boundary. A persisted projection would require separate evidence of query or scaling need.

### Infer causation from event adjacency

Rejected. A domain event followed by a tool event is deterministic emission order, not proof of causation. No synthetic correlation/causation IDs or edges are added.

## Verification requirements

The integrated implementation must demonstrate the following. These are acceptance expectations, not checks claimed by this documentation change:

1. Tool success, dispatcher error, and unknown-name calls each emit exactly one sanitized durable event with unchanged results/errors and proven-only task association. Domain events precede tool events, rejected pre-dispatch calls remain uncovered, and cancellation survives reload without historical backfill.
2. Deterministic projection tests cover merges, recovered failures, recursive dead dependencies, terminal experiments, tool association/outcomes, success-path prerequisites and exclusions, zero-task/zero-experiment invariants, and historical structural-only runs.
3. Cycle, self-dependency, missing-dependency, identical/conflicting duplicate-ID, malformed-input, and snapshot-only experiment cases behave according to this ADR. Repeated builds produce identical sorted output.
4. The authenticated runtime handler and both UI proxy routes preserve existing authentication and error boundaries. `/api/v1/graph` and `/graph` remain unchanged.
5. Python and browser tests cover normalization, safe untrusted text, all filters, details, semantic-table parity, accessibility, refresh coalescing, stale-response suppression, empty/error states, and navigation without exposing operator credentials.
6. Run the relevant race-enabled Go suites, `make web-lint`, `make web-test`, and focused browser acceptance on the integrated branch. Record unrun checks explicitly rather than treating this ADR as evidence.
