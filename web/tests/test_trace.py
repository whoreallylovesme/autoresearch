from __future__ import annotations

from autoresearch_ui import views


def test_trace_elements_preserve_sequence_and_normalize_contract():
    snapshot = {
        "schema_version": 1,
        "run_id": "run-7",
        "event_sequence": 42,
        "nodes": [
            {
                "id": "research-1",
                "kind": "research",
                "label": "Research <unsafe>",
                "status": "running",
                "actor": "chief",
                "event_id": "event-1",
                "sequence": 1,
            },
            {
                "id": "chief-tool",
                "kind": "tool_call",
                "label": "Chief decision",
                "status": "completed",
                "actor": "chief",
                "task_id": "task-1",
                "tool": "delegate",
                "event_id": "event-2",
                "sequence": 2,
            },
            {
                "id": "worker-tool",
                "kind": "tool_call",
                "label": "Worker decision",
                "status": "failed",
                "actor": "worker-1",
                "tool": "shell",
                "dead": True,
                "dead_reason": "Budget exhausted",
            },
            {"id": "task-1", "kind": "task", "label": "Task", "status": "completed"},
        ],
        "edges": [
            {"id": "required-1", "source": "research-1", "target": "task-1", "kind": "required"},
            {"id": "dependency-1", "source": "task-1", "target": "chief-tool", "kind": "dependency"},
            {"id": "activity-1", "source": "chief-tool", "target": "worker-tool", "kind": "has_activity"},
        ],
        "success_path": {"node_ids": ["research-1", "task-1"], "edge_ids": ["required-1"]},
    }

    normalized = views.trace_elements(snapshot)

    assert normalized["schema_version"] == 1
    assert normalized["run_id"] == "run-7"
    assert normalized["event_sequence"] == 42
    nodes = {element["data"]["id"]: element for element in normalized["elements"] if element["group"] == "nodes"}
    edges = {element["data"]["id"]: element for element in normalized["elements"] if element["group"] == "edges"}
    assert nodes["research-1"]["data"] == {
        "id": "research-1",
        "kind": "research",
        "label": "Research <unsafe>",
        "status": "running",
        "actor": "chief",
        "task_id": "",
        "tool": "",
        "event_id": "event-1",
        "sequence": 1,
        "dead": False,
        "dead_reason": "",
        "success": True,
        "size": "large",
    }
    assert nodes["research-1"]["classes"] == "trace-node trace-large success"
    assert nodes["chief-tool"]["data"]["kind"] == "tool_call"
    assert nodes["chief-tool"]["data"]["size"] == "large"
    assert nodes["worker-tool"]["data"]["kind"] == "tool_call"
    assert nodes["worker-tool"]["data"]["size"] == "small"
    assert nodes["worker-tool"]["data"]["dead"] is True
    assert nodes["worker-tool"]["data"]["dead_reason"] == "Budget exhausted"
    assert nodes["worker-tool"]["classes"] == "trace-node trace-small dead"
    assert edges["required-1"] == {
        "group": "edges",
        "data": {
            "id": "required-1",
            "source": "research-1",
            "target": "task-1",
            "kind": "required",
            "success": True,
        },
        "classes": "trace-edge success",
    }
    assert edges["dependency-1"]["classes"] == "trace-edge"
    assert edges["activity-1"]["classes"] == "trace-edge observed"


def test_trace_elements_normalizes_malformed_payloads_and_dangling_edges():
    snapshot = {
        "schema_version": {"invalid": True},
        "run_id": ["invalid"],
        "event_sequence": "invalid",
        "nodes": [
            None,
            {"id": None},
            {"id": "node-1", "label": {"invalid": True}, "dead": "false", "sequence": -1},
            {"id": "node-1", "label": "duplicate"},
            {"id": 7, "kind": "conclusion", "status": None},
        ],
        "edges": [
            None,
            {"id": "missing-endpoint", "source": "node-1", "target": "absent"},
            {"id": "valid", "source": "node-1", "target": 7, "kind": "has_activity"},
            {"id": "valid", "source": 7, "target": "node-1"},
        ],
        "success_path": {"node_ids": "node-1", "edge_ids": ["valid", "valid"]},
    }

    normalized = views.trace_elements(snapshot)

    assert normalized["schema_version"] == ""
    assert normalized["run_id"] == ""
    assert normalized["event_sequence"] == 0
    assert [element["data"]["id"] for element in normalized["elements"]] == ["node-1", "7", "valid"]
    first, second, edge = normalized["elements"]
    assert first["data"]["label"] == "node-1"
    assert first["data"]["kind"] == "unknown"
    assert first["data"]["status"] == "unknown"
    assert first["data"]["dead"] is False
    assert first["data"]["sequence"] is None
    assert first["data"]["success"] is False
    assert second["data"]["success"] is False
    assert edge["data"]["success"] is True


def test_trace_elements_accepts_non_mapping_payload():
    assert views.trace_elements(None) == {
        "schema_version": "",
        "run_id": "",
        "event_sequence": 0,
        "elements": [],
    }


def test_trace_elements_uses_tool_call_contract_for_node_size():
    snapshot = {
        "nodes": [
            {"id": "chief", "kind": "tool_call", "actor": "chief"},
            {"id": "worker", "kind": "tool_call", "actor": "worker-1"},
        ]
    }

    normalized = views.trace_elements(snapshot)

    chief, worker = normalized["elements"]
    assert chief["data"]["kind"] == "tool_call"
    assert chief["data"]["size"] == "large"
    assert worker["data"]["kind"] == "tool_call"
    assert worker["data"]["size"] == "small"


def test_trace_elements_marks_has_activity_as_observed_activity():
    snapshot = {
        "nodes": [{"id": "a", "kind": "task"}, {"id": "b", "kind": "tool_call", "actor": "worker"}],
        "edges": [{"id": "activity", "source": "a", "target": "b", "kind": "has_activity"}],
    }

    normalized = views.trace_elements(snapshot)

    edge = normalized["elements"][-1]
    assert edge["data"]["kind"] == "has_activity"
    assert edge["classes"] == "trace-edge observed"


def test_trace_elements_rejects_edge_ids_that_collide_with_node_ids():
    snapshot = {
        "nodes": [{"id": "node-a"}, {"id": "node-b"}],
        "edges": [
            {"id": "node-a", "source": "node-a", "target": "node-b"},
            {"id": "edge-1", "source": "node-a", "target": "node-b"},
            {"id": "edge-1", "source": "node-b", "target": "node-a"},
        ],
    }

    normalized = views.trace_elements(snapshot)

    edges = [element for element in normalized["elements"] if element["group"] == "edges"]
    assert [edge["data"]["id"] for edge in edges] == ["edge-1"]
