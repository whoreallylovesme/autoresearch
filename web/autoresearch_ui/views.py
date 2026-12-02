from __future__ import annotations

import html
from collections.abc import Iterable, Mapping
from typing import Any


def semantic_table(caption: str, headers: list[str], rows: Iterable[Iterable[Any]]) -> str:
    header_markup = "".join(f'<th scope="col">{html.escape(header)}</th>' for header in headers)
    body_markup = []
    for row in rows:
        cells = []
        for index, value in enumerate(row):
            tag = "th" if index == 0 else "td"
            scope = ' scope="row"' if index == 0 else ""
            cells.append(f"<{tag}{scope}>{html.escape(str(value))}</{tag}>")
        body_markup.append("<tr>" + "".join(cells) + "</tr>")
    labels = ", ".join(
        f'--label-{index}: "{html.escape(header, quote=True)}"' for index, header in enumerate(headers, 1)
    )
    return (
        '<div class="table-wrapper" tabindex="0" role="region" '
        f'aria-label="{html.escape(caption, quote=True)}">'
        f'<table style="{labels}"><caption>{html.escape(caption)}</caption>'
        f"<thead><tr>{header_markup}</tr></thead><tbody>{''.join(body_markup)}</tbody></table></div>"
    )


def graph_elements(snapshot: dict[str, Any]) -> list[dict[str, Any]]:
    elements = []
    for node in snapshot.get("nodes") or []:
        elements.append(
            {
                "group": "nodes",
                "data": {
                    "id": node["id"],
                    "label": (node.get("description") or node["id"])[:42],
                    "type": node.get("type", "unknown"),
                    "status": node.get("status", "unknown"),
                    "author": node.get("author", "unknown"),
                    "created_at": node.get("created_at", ""),
                    "revision": node.get("revision", 1),
                    "description": node.get("description", ""),
                },
                "classes": f"{node.get('type', 'unknown')} status-{node.get('status', 'unknown')}",
            }
        )
    for edge in snapshot.get("edges") or []:
        elements.append(
            {
                "group": "edges",
                "data": {
                    "id": edge["id"],
                    "source": edge["from_node"],
                    "target": edge["to_node"],
                    "label": edge.get("type", "related"),
                },
            }
        )
    return elements


def hypothesis_counts(snapshot: dict[str, Any]) -> dict[str, int]:
    counts = {"proposed": 0, "verified": 0, "refuted": 0}
    for node in snapshot.get("nodes") or []:
        if node.get("type") == "hypothesis" and node.get("status") in counts:
            counts[node["status"]] += 1
    return counts


def format_money(micros: int | float | None) -> str:
    if micros is None:
        return "Unavailable"
    return f"${micros / 1_000_000:.6f}"


def _trace_text(value: Any, default: str = "") -> str:
    if isinstance(value, str):
        return value or default
    if isinstance(value, int | float) and not isinstance(value, bool):
        return str(value)
    return default


def _trace_sequence(value: Any) -> int | None:
    if isinstance(value, int) and not isinstance(value, bool) and value >= 0:
        return value
    return None


def _trace_ids(value: Any) -> set[str]:
    if not isinstance(value, list):
        return set()
    return {identifier for item in value if (identifier := _trace_text(item))}


def trace_elements(snapshot: Any) -> dict[str, Any]:
    if not isinstance(snapshot, Mapping):
        snapshot = {}
    success_path = snapshot.get("success_path")
    if not isinstance(success_path, Mapping):
        success_path = {}
    success_nodes = _trace_ids(success_path.get("node_ids"))
    success_edges = _trace_ids(success_path.get("edge_ids"))
    elements = []
    node_ids = set()
    nodes = snapshot.get("nodes")
    for node in nodes if isinstance(nodes, list) else []:
        if not isinstance(node, Mapping):
            continue
        node_id = _trace_text(node.get("id"))
        if not node_id or node_id in node_ids:
            continue
        node_ids.add(node_id)
        kind = _trace_text(node.get("kind"), "unknown")
        actor = _trace_text(node.get("actor"))
        large = kind in {"research", "task", "experiment", "conclusion"} or (kind == "tool_call" and actor == "chief")
        size = "large" if large else "small"
        dead = node.get("dead") is True
        success = node_id in success_nodes
        classes = ["trace-node", f"trace-{size}"]
        if dead:
            classes.append("dead")
        if success:
            classes.append("success")
        elements.append(
            {
                "group": "nodes",
                "data": {
                    "id": node_id,
                    "kind": kind,
                    "label": _trace_text(node.get("label"), node_id),
                    "status": _trace_text(node.get("status"), "unknown"),
                    "actor": actor,
                    "task_id": _trace_text(node.get("task_id")),
                    "tool": _trace_text(node.get("tool")),
                    "event_id": _trace_text(node.get("event_id")),
                    "sequence": _trace_sequence(node.get("sequence")),
                    "dead": dead,
                    "dead_reason": _trace_text(node.get("dead_reason")),
                    "success": success,
                    "size": size,
                },
                "classes": " ".join(classes),
            }
        )
    edge_ids = set()
    edges = snapshot.get("edges")
    for edge in edges if isinstance(edges, list) else []:
        if not isinstance(edge, Mapping):
            continue
        edge_id = _trace_text(edge.get("id"))
        source = _trace_text(edge.get("source"))
        target = _trace_text(edge.get("target"))
        if (
            not edge_id
            or edge_id in node_ids
            or edge_id in edge_ids
            or source not in node_ids
            or target not in node_ids
        ):
            continue
        edge_ids.add(edge_id)
        kind = _trace_text(edge.get("kind"), "unknown")
        success = edge_id in success_edges
        classes = ["trace-edge"]
        if kind == "has_activity":
            classes.append("observed")
        if success:
            classes.append("success")
        elements.append(
            {
                "group": "edges",
                "data": {"id": edge_id, "source": source, "target": target, "kind": kind, "success": success},
                "classes": " ".join(classes),
            }
        )
    schema_version = snapshot.get("schema_version")
    if not isinstance(schema_version, str | int) or isinstance(schema_version, bool):
        schema_version = ""
    return {
        "schema_version": schema_version,
        "run_id": _trace_text(snapshot.get("run_id")),
        "event_sequence": _trace_sequence(snapshot.get("event_sequence")) or 0,
        "elements": elements,
    }
