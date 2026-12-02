(() => {
  let cy = null;
  let latestSnapshot = null;
  let latestSequence = -1;
  let hasRenderedSnapshot = false;
  let activeRequest = null;
  let requestQueued = false;
  let refreshFailed = false;

  function nodeElements() {
    return (latestSnapshot?.elements || []).filter(element => element.group === 'nodes');
  }

  function updateFilterOptions(id, values, allLabel) {
    const control = document.getElementById(id);
    if (!control) return;
    const selected = control.value;
    const all = document.createElement('option');
    all.value = '';
    all.textContent = allLabel;
    const options = [all];
    for (const value of values) {
      const option = document.createElement('option');
      option.value = value;
      option.textContent = value;
      options.push(option);
    }
    control.replaceChildren(...options);
    control.value = values.has(selected) ? selected : '';
  }

  function filteredElements() {
    const actor = document.getElementById('trace-actor-filter')?.value || '';
    const status = document.getElementById('trace-status-filter')?.value || '';
    const dead = document.getElementById('trace-dead-filter')?.value || '';
    const success = document.getElementById('trace-success-filter')?.value || '';
    const nodes = nodeElements().filter(element => {
      const data = element.data;
      return (!actor || data.actor === actor)
        && (!status || data.status === status)
        && (!dead || String(data.dead) === dead)
        && (!success || String(data.success) === success);
    });
    const visible = new Set(nodes.map(element => element.data.id));
    const edges = (latestSnapshot?.elements || []).filter(element => element.group === 'edges'
      && visible.has(element.data.source) && visible.has(element.data.target));
    return { nodes, edges };
  }

  function showDetails(data) {
    const details = document.getElementById('trace-details');
    if (details) details.textContent = JSON.stringify(data, null, 2);
  }

  function appendCell(row, tagName, value) {
    const cell = document.createElement(tagName);
    if (tagName === 'th') cell.setAttribute('scope', 'row');
    cell.textContent = value;
    row.appendChild(cell);
    return cell;
  }

  function emptyTableRow(message) {
    const row = document.createElement('tr');
    const cell = appendCell(row, 'td', message);
    cell.setAttribute('colspan', '8');
    return row;
  }

  function renderTable(nodes) {
    const body = document.getElementById('trace-table-body');
    if (!body) return;
    if (!nodes.length) {
      const message = nodeElements().length
        ? 'No decision trace nodes match the current filters.'
        : 'No decision trace data is available yet.';
      body.replaceChildren(emptyTableRow(message));
      return;
    }
    const rows = nodes.map(element => {
      const data = element.data;
      const row = document.createElement('tr');
      const heading = document.createElement('th');
      heading.setAttribute('scope', 'row');
      const button = document.createElement('button');
      button.setAttribute('type', 'button');
      button.setAttribute('aria-label', `Inspect ${data.label}`);
      button.className = 'trace-node-button';
      button.dataset.nodeId = data.id;
      button.textContent = data.label;
      button.addEventListener('click', () => showDetails(data));
      heading.appendChild(button);
      row.appendChild(heading);
      appendCell(row, 'td', data.kind);
      appendCell(row, 'td', data.status);
      appendCell(row, 'td', data.actor || '—');
      appendCell(row, 'td', data.task_id || '—');
      appendCell(row, 'td', data.tool || '—');
      appendCell(row, 'td', data.dead ? `Dead${data.dead_reason ? `: ${data.dead_reason}` : ''}` : 'Active');
      appendCell(row, 'td', data.success ? 'On success path' : 'Off success path');
      return row;
    });
    body.replaceChildren(...rows);
  }

  function render(fit = false) {
    const { nodes, edges } = filteredElements();
    const allNodes = nodeElements();
    const status = document.getElementById('trace-status');
    if (status && refreshFailed) {
      status.textContent = latestSnapshot
        ? 'Unable to load decision trace. Existing data may be stale.'
        : 'Unable to load decision trace. Try again.';
    } else if (status && latestSnapshot) {
      status.textContent = allNodes.length
        ? `Run ${latestSnapshot.run_id || 'unknown'} · event ${latestSequence} · Showing ${nodes.length} of ${allNodes.length} nodes.`
        : 'No decision trace data is available yet.';
    }
    renderTable(nodes);
    if (!cy) return;
    const viewport = { zoom: cy.zoom(), pan: cy.pan() };
    cy.elements().remove();
    const graphNodes = nodes.map(element => ({
      ...element,
      data: {
        ...element.data,
        display_label: `${element.data.label}\n${element.data.status}${element.data.dead ? ' · DEAD' : ''}${element.data.success ? ' · success path' : ''}`,
      },
    }));
    cy.add([...graphNodes, ...edges]);
    cy.layout({ name: 'breadthfirst', directed: true, spacingFactor: 1.25, animate: false, fit: true, padding: 35 }).run();
    if (!fit && latestSnapshot.elements.length) {
      cy.zoom(viewport.zoom);
      cy.pan(viewport.pan);
    }
  }

  function applySnapshot(payload) {
    if (!payload || !Array.isArray(payload.elements) || !Number.isInteger(payload.event_sequence)) {
      throw new Error('Invalid decision trace response');
    }
    const newRun = latestSnapshot !== null && latestSnapshot.run_id !== payload.run_id;
    if (!newRun && payload.event_sequence < latestSequence) return;
    if (newRun) {
      latestSequence = -1;
      hasRenderedSnapshot = false;
    }
    latestSnapshot = payload;
    latestSequence = payload.event_sequence;
    refreshFailed = false;
    const nodes = nodeElements();
    updateFilterOptions('trace-actor-filter', new Set(nodes.map(element => element.data.actor).filter(Boolean).sort()), 'All actors');
    updateFilterOptions('trace-status-filter', new Set(nodes.map(element => element.data.status).filter(Boolean).sort()), 'All statuses');
    render(!hasRenderedSnapshot);
    hasRenderedSnapshot = true;
  }

  async function loadLatest() {
    try {
      const result = await fetch('/internal/trace/elements', { headers: { Accept: 'application/json' } });
      if (!result.ok) throw new Error('Decision trace request failed');
      applySnapshot(await result.json());
    } catch (_error) {
      refreshFailed = true;
      const status = document.getElementById('trace-status');
      if (status) {
        status.textContent = latestSnapshot
          ? 'Unable to load decision trace. Existing data may be stale.'
          : 'Unable to load decision trace. Try again.';
      }
    }
  }

  function refreshDecisionTrace() {
    if (!document.getElementById('decision-trace')) return Promise.resolve();
    if (activeRequest) {
      requestQueued = true;
      return activeRequest;
    }
    activeRequest = (async () => {
      do {
        requestQueued = false;
        await loadLatest();
      } while (requestQueued);
    })().finally(() => {
      activeRequest = null;
    });
    return activeRequest;
  }

  function zoomBy(factor) {
    if (cy) cy.zoom(cy.zoom() * factor);
  }

  function fitDecisionTrace() {
    if (cy) {
      cy.fit();
      cy.center();
    }
  }

  function initDecisionTrace() {
    const container = document.getElementById('decision-trace');
    if (!container) return Promise.resolve();
    if (typeof cytoscape !== 'undefined') {
      cy = cytoscape({
        container,
        elements: [],
        wheelSensitivity: 0.2,
        style: [
          { selector: 'node', style: { label: 'data(display_label)', color: '#e5e7eb', 'font-size': 10, 'text-wrap': 'wrap', 'text-max-width': 150, 'text-valign': 'bottom', 'text-margin-y': 7, 'background-color': '#5b8def', 'border-width': 2, 'border-color': '#9bc7ff', width: 72, height: 72 } },
          { selector: 'node.trace-small', style: { width: 34, height: 34, 'font-size': 8, 'text-max-width': 110 } },
          { selector: 'node[kind = "research"]', style: { shape: 'round-rectangle' } },
          { selector: 'node[kind = "task"]', style: { shape: 'rectangle', 'background-color': '#9bc7ff' } },
          { selector: 'node[kind = "experiment"]', style: { shape: 'hexagon', 'background-color': '#b49cff' } },
          { selector: 'node[kind = "conclusion"]', style: { shape: 'diamond', 'background-color': '#63e6be' } },
          { selector: 'node[status = "failed"], node.dead', style: { 'background-color': '#a94f5b', 'border-color': '#ff9f9f' } },
          { selector: 'node.success', style: { 'border-width': 5, 'border-color': '#63e6be' } },
          { selector: 'edge', style: { width: 2, 'line-color': '#a7b2c4', 'target-arrow-color': '#a7b2c4', 'target-arrow-shape': 'triangle', 'curve-style': 'bezier' } },
          { selector: 'edge.observed', style: { 'line-style': 'dotted', 'target-arrow-shape': 'circle', 'line-color': '#8b98ab' } },
          { selector: 'edge.success', style: { width: 4, 'line-color': '#63e6be', 'target-arrow-color': '#63e6be' } },
        ],
      });
      cy.on('tap', 'node', event => showDetails(event.target.data()));
    }
    for (const id of ['trace-actor-filter', 'trace-status-filter', 'trace-dead-filter', 'trace-success-filter']) {
      document.getElementById(id)?.addEventListener('change', () => render(false));
    }
    document.getElementById('trace-fit')?.addEventListener('click', fitDecisionTrace);
    document.getElementById('trace-zoom-in')?.addEventListener('click', () => zoomBy(1.25));
    document.getElementById('trace-zoom-out')?.addEventListener('click', () => zoomBy(0.8));
    return refreshDecisionTrace();
  }

  window.initDecisionTrace = initDecisionTrace;
  window.refreshDecisionTrace = refreshDecisionTrace;
  window.fitDecisionTrace = fitDecisionTrace;
})();
