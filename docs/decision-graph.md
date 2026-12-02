# Decision Trace Graph

**Branch design status:** This page specifies the approved decision-trace contract for `feat/decision-trace-graph`. Integrated implementation and acceptance are recorded separately; no runtime or browser check is claimed by this documentation.

The decision trace is a read-only operational projection of durable research events and current snapshots. It shows structure, dependencies, observed tool activity, dead work, and completion requirements. It is not a private reasoning trace, a causal model, or a replacement for the scientific research graph.

## Boundaries

- `GET /api/v1/graph` and the `/graph` page remain the scientific graph of claims, hypotheses, evidence, experiments, and conclusions.
- `GET /api/v1/trace/graph` and the `/trace` page expose the operational projection described here.
- The projection adds **no tables or migrations**, no writes, and no telemetry backend. It consumes ordered events plus current snapshots on demand.
- Runs persisted before tool instrumentation still return structural research/task/experiment/conclusion data. The projection never invents synthetic historical decisions or tool calls.
- Tool nodes contain sanitized outcome metadata only. Raw arguments, results, prompts, code, queries, errors, reasoning, tokens, and provider metadata are excluded.

See [ADR 0008](adr/0008-decision-trace-projection.md) for the architectural trade-offs and [Event Store and Persistence](event-store.md#decision-trace-events) for the event contract.

## Projection model

```mermaid
flowchart LR
    Research[Research run]
    Prerequisite[Prerequisite task]
    Task[Dependent task]
    Experiment[Experiment]
    Conclusion[Conclusion]
    Tool[Observed tool call]

    Research -->|contains| Task
    Research -->|contains| Experiment
    Research -->|contains| Conclusion
    Prerequisite -->|depends_on| Task
    Task -->|requires| Conclusion
    Experiment -->|requires| Conclusion
    Task -.->|has_activity: observed only| Tool
```

A merge is represented by multiple depends_on edges on the dependent task. That task is the merge point; there is no fake merge node. A tool associated only with a run, rather than a proven task, has a run-to-tool `has_activity` edge. Activity association is not causal proof.

### Node identity and fields

The response uses schema version `1` and the following envelope. The empty arrays illustrate JSON shape, not a completed run:

```json
{
  "schema_version": 1,
  "run_id": "run-123",
  "event_sequence": 42,
  "nodes": [],
  "edges": []
}
```

`event_sequence` identifies the durable sequence represented by the response. Every array is emitted as `[]`, never `null`, including `nodes`, `edges`, and the `node_ids`/`edge_ids` arrays when `success_path` is present.

Nodes have these fields:

| Field | Presence | Meaning |
| --- | --- | --- |
| `id` | Required | Stable projection identifier in the appropriate form below. |
| `kind` | Required | One of `research`, `task`, `experiment`, `conclusion`, or `tool_call`. |
| `label` | Required | Display label; it is untrusted display text, not HTML. |
| `status` | Required | Snapshot-truthful structural status or sanitized tool outcome. |
| `actor` | Optional | Existing agent actor, when available. |
| `task_id` | Optional | Proven task association only. |
| `tool` | Optional | Implemented tool name or `unknown` for a tool node. |
| `event_id` | Optional | Source tool event ID. |
| `sequence` | Optional | Source per-run event sequence for temporal metadata. |
| `dead` | Optional | Whether the node is a dead structural branch or failed tool leaf. |
| `dead_reason` | Optional | Sanitized reason for the dead state, including `dependency_dead` where applicable; never raw dispatcher error text. |

The compact node-kind sequence is **research/task/experiment/conclusion/tool_call**. IDs are:

| Node | ID |
| --- | --- |
| Research | `research:<runID>` |
| Task | `task:<taskID>` |
| Experiment | `experiment:<experimentID>` |
| Conclusion | `conclusion:<runID>` |
| Tool call | `tool:<eventID>` |

Optional fields are omitted when unavailable; the projection does not fabricate actors, task links, source events, or dead reasons.

### Edge semantics

Edges contain `id`, `source`, `target`, and `kind`. The compact edge-kind sequence is **contains/depends_on/has_activity/requires**:

| Kind | Direction and meaning |
| --- | --- |
| `contains` | Research run to its task, experiment, or conclusion. |
| `depends_on` | Explicit scheduler prerequisite task to dependent task. Several prerequisites appear as multiple edges, never a synthetic merge node. |
| `has_activity` | Proven task or run association to an observed tool call. It does not assert that the tool caused a domain result. |
| `requires` | Completed task or verified experiment to conclusion, when the conclusion exists. |

The scientific meaning of evidence and verification stays in the research graph. In particular, a successful tool call does not verify an experiment, hypothesis, claim, or conclusion.

## Success path

`success_path` is an object containing `node_ids` and `edge_ids`. It is present only when all of these conditions hold:

1. The run snapshot is `completed`.
2. A durable `research.completed` event exists.
3. Every task is `completed`.
4. Every experiment is `verified`.
5. Independent criticism exists.

The path includes structural research/task/experiment/conclusion nodes and only `contains`, `depends_on`, and `requires` edges. It excludes every tool node and every `has_activity` edge, even when a tool succeeded.

Existing finalization requires at least one delegated task, so a zero-task run cannot satisfy the path by treating an empty task set as successful. **Zero experiments** are allowed: the all-experiments-verified condition is satisfied for an empty experiment set only after the other completion and criticism invariants hold. These rules preserve existing completion invariants rather than weakening them.

The success path describes **operational completion, not scientific truth**. It does not prove that evidence is adequate, a hypothesis is true, or a result is reproducible beyond its recorded verification.

## Dead branches and recovery

| Observation | Projection meaning |
| --- | --- |
| `failed` or `cancelled` task | Dead with its own failure/cancellation reason. |
| Dependent of a dead task | Recursively dead with `dependency_dead`. |
| `task.failed` event followed by a recovered nonterminal snapshot | Not permanently dead merely because that event occurred. |
| `retry_wait` during an active recoverable run | Not permanently dead solely for that status. |
| Non-successful task on a terminal run | Dead; failed/cancelled tasks retain their more specific reason. |
| `failed`, `cancelled`, `refuted`, or `inconclusive` experiment | Dead. |
| `created`, `running`, or `completed` experiment during an active run | Not dead solely for that status. |
| Any non-verified experiment on a terminal run | Dead, including a merely `completed` experiment. |
| Failed tool call | Red/dead leaf with textual status; it does not kill the associated task or its dependents. |
| Successful tool call | Observed activity only; not scientific verification. |

Snapshot status remains authoritative for recovered work. Event history supplies temporal facts but does not override a later recovered snapshot.

## Ordering, validation, and snapshots

The projection consumes events in per-run `sequence` order for temporal metadata and state interpretation, then produces deterministic output:

- Nodes and edges are sorted by ID.
- `success_path.node_ids` and `success_path.edge_ids` are sorted lexicographically.
- An identical repeated event ID uses its first occurrence.
- A conflicting duplicate event ID is an error.
- Dependency cycles, self-dependencies, and missing dependencies return an error and no success path.
- Malformed input is rejected defensively rather than repaired into invented structure.

Experiments present only in current persistence snapshots still appear, including snapshot-only failed experiments. When execution is disabled, the projection uses existing experiment persistence rather than assuming an in-memory executor registry. Historical runs without `agent.tool_called` events remain structural-only.

## API and control center

The authenticated runtime endpoint is `GET /api/v1/trace/graph`; it follows the existing API middleware and Bearer boundaries. This contract does not add filtering query parameters to that endpoint.

The control center provides:

- authenticated page `/trace` and navigation, leaving `/graph` unchanged;
- server-side raw proxy `GET /runtime/trace/graph`;
- normalized Cytoscape proxy `GET /internal/trace/elements`;
- actor, status, dead, and success filters, where success means membership in `success_path`;
- large structural and Chief tool-decision nodes, smaller worker tool nodes, textual statuses, and a legend with solid dependency/required edges versus dotted observed activity;
- pan, zoom, fit, clickable node details, useful empty/error states, and an accessible semantic table of the same filtered nodes;
- safe text rendering for every untrusted label or status without sending the daemon Bearer token to the browser.

Live tool and relevant domain events trigger refresh. The client coalesces refreshes to one active request plus one queued request and ignores stale responses whose `event_sequence` would move the view backward. Filtering, table contents, and details operate on the same applied response.

**No playback or `until` support is included in this trace slice.** Existing event-sequence playback is a separate feature and does not create historical tool events.

## Acceptance expectations

Integrated tests must cover the event privacy allowlist, unchanged dispatcher results/errors, durable cancellation, deterministic merges and ordering, recovered failures, dead propagation, terminal experiments, all success-path gates and exclusions, validation failures, snapshot-only experiments, old history, authenticated API/proxy behavior, safe UI normalization, filters/table/details, and stale/coalesced refresh. Run the relevant race-enabled Go suites and `make web-lint web-test`, plus focused browser acceptance. See [Testing](testing.md#decision-trace-acceptance-branch-requirements); these expectations are not a claim that this documentation change ran those checks.
