const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

class FakeElement {
  constructor(tagName, id = '') {
    this.tagName = tagName.toUpperCase();
    this.id = id;
    this.value = '';
    this.children = [];
    this.attributes = {};
    this.listeners = {};
    this.dataset = {};
    this.className = '';
    this._text = '';
  }

  set textContent(value) {
    this._text = String(value);
    this.children = [];
  }

  get textContent() {
    return this._text + this.children.map(child => child.textContent).join('');
  }

  appendChild(child) {
    this.children.push(child);
    return child;
  }

  prepend(child) {
    this.children.unshift(child);
  }

  replaceChildren(...children) {
    this.children = children;
  }

  setAttribute(name, value) {
    this.attributes[name] = String(value);
  }

  addEventListener(type, listener) {
    (this.listeners[type] ||= []).push(listener);
  }

  dispatch(type) {
    for (const listener of this.listeners[type] || []) listener({ target: this });
  }

  click() {
    this.dispatch('click');
  }
}

class FakeDocument {
  constructor(ids) {
    this.elements = new Map(ids.map(id => [id, new FakeElement('div', id)]));
    this.listeners = {};
    this.hidden = false;
    this.documentElement = new FakeElement('html');
    this.documentElement.style = {};
  }

  getElementById(id) {
    return this.elements.get(id) || null;
  }

  createElement(tagName) {
    return new FakeElement(tagName);
  }

  addEventListener(type, listener) {
    (this.listeners[type] ||= []).push(listener);
  }

  querySelector() {
    return null;
  }
}

function fakeCytoscape(sandbox, options) {
  let elements = [];
  let zoom = 1;
  const pan = { x: 0, y: 0 };
  const handlers = {};
  const cy = {
    options,
    fitCount: 0,
    layoutCount: 0,
    elements() {
      return { remove: () => { elements = []; } };
    },
    add(additions) {
      elements.push(...additions);
    },
    layout(options) {
      return { run: () => {
        cy.layoutCount += 1;
        if (options.fit) zoom = 1;
      } };
    },
    on(event, selector, listener) {
      handlers[`${event}:${selector}`] = listener;
    },
    fit() {
      cy.fitCount += 1;
    },
    center() {},
    zoom(value) {
      if (value === undefined) return zoom;
      zoom = value;
      return zoom;
    },
    pan(value) {
      if (value === undefined) return { ...pan };
      Object.assign(pan, value);
      return pan;
    },
    getElements() {
      return elements;
    },
    tapNode(id) {
      const node = elements.find(element => element.group === 'nodes' && element.data.id === id);
      handlers['tap:node']({ target: { data: () => node.data } });
    },
  };
  sandbox.__traceGraph = cy;
  return cy;
}

function traceHarness(fetch) {
  const ids = [
    'decision-trace', 'trace-actor-filter', 'trace-status-filter', 'trace-dead-filter',
    'trace-success-filter', 'trace-fit', 'trace-zoom-in', 'trace-zoom-out', 'trace-status',
    'trace-details', 'trace-table-body',
  ];
  const document = new FakeDocument(ids);
  const sandbox = { document, fetch, console };
  sandbox.window = sandbox;
  sandbox.cytoscape = options => fakeCytoscape(sandbox, options);
  vm.createContext(sandbox);
  const source = fs.readFileSync('autoresearch_ui/static/trace.js', 'utf8');
  vm.runInContext(source, sandbox, { filename: 'trace.js' });
  return sandbox;
}

function response(payload) {
  return { ok: true, json: async () => structuredClone(payload) };
}

function snapshot(sequence = 1) {
  return {
    schema_version: 1,
    run_id: 'run-js',
    event_sequence: sequence,
    elements: [
      {
        group: 'nodes',
        data: {
          id: 'research', kind: 'research', label: 'Research <img src=x onerror=alert(1)>',
          status: 'running', actor: 'chief', task_id: '', tool: '', event_id: 'event-1', sequence: 1,
          dead: false, dead_reason: '', success: true, size: 'large',
        },
        classes: 'trace-node trace-large success',
      },
      {
        group: 'nodes',
        data: {
          id: 'chief-tool', kind: 'tool_call', label: 'Chief tool', status: 'completed', actor: 'chief',
          task_id: 'task-1', tool: 'delegate', event_id: 'event-2', sequence: 2,
          dead: false, dead_reason: '', success: false, size: 'large',
        },
        classes: 'trace-node trace-large',
      },
      {
        group: 'nodes',
        data: {
          id: 'worker', kind: 'tool_call', label: 'Worker tool', status: 'failed', actor: 'worker-1',
          task_id: 'task-1', tool: 'shell', event_id: 'event-3', sequence: 3,
          dead: true, dead_reason: 'Budget exhausted', success: false, size: 'small',
        },
        classes: 'trace-node trace-small dead',
      },
      {
        group: 'edges',
        data: { id: 'edge-1', source: 'research', target: 'worker', kind: 'has_activity', success: false },
        classes: 'trace-edge observed',
      },
    ],
  };
}

function setFilter(harness, id, value) {
  const control = harness.document.getElementById(id);
  control.value = value;
  control.dispatch('change');
}

function visibleNodeIds(harness) {
  return harness.__traceGraph.getElements()
    .filter(element => element.group === 'nodes')
    .map(element => element.data.id);
}

test('trace filters graph and table together and exposes safe clickable details and controls', async () => {
  const harness = traceHarness(async () => response(snapshot()));
  await harness.initDecisionTrace();

  assert.deepEqual(visibleNodeIds(harness), ['research', 'chief-tool', 'worker']);
  assert.equal(harness.document.getElementById('trace-table-body').children.length, 3);
  assert.match(harness.__traceGraph.getElements()[0].data.display_label, /running/);
  assert.match(harness.__traceGraph.getElements()[0].data.display_label, /success path/);

  setFilter(harness, 'trace-actor-filter', 'worker-1');
  setFilter(harness, 'trace-status-filter', 'failed');
  setFilter(harness, 'trace-dead-filter', 'true');
  setFilter(harness, 'trace-success-filter', 'false');
  assert.deepEqual(visibleNodeIds(harness), ['worker']);
  assert.equal(harness.document.getElementById('trace-table-body').children.length, 1);

  setFilter(harness, 'trace-actor-filter', '');
  setFilter(harness, 'trace-status-filter', '');
  setFilter(harness, 'trace-dead-filter', '');
  setFilter(harness, 'trace-success-filter', '');
  const firstButton = harness.document.getElementById('trace-table-body').children[0].children[0].children[0];
  assert.equal(firstButton.tagName, 'BUTTON');
  assert.equal(firstButton.textContent, 'Research <img src=x onerror=alert(1)>');
  firstButton.click();
  assert.match(harness.document.getElementById('trace-details').textContent, /<img src=x onerror=alert\(1\)>/);

  harness.__traceGraph.tapNode('worker');
  assert.match(harness.document.getElementById('trace-details').textContent, /Budget exhausted/);
  harness.document.getElementById('trace-fit').click();
  harness.document.getElementById('trace-zoom-in').click();
  harness.document.getElementById('trace-zoom-out').click();
  assert.equal(harness.__traceGraph.fitCount, 1);
  assert.equal(harness.__traceGraph.zoom(), 1);

  setFilter(harness, 'trace-status-filter', 'failed');
  setFilter(harness, 'trace-dead-filter', 'false');
  assert.deepEqual(visibleNodeIds(harness), []);
  assert.match(harness.document.getElementById('trace-table-body').textContent, /No decision trace nodes match/);
});

test('trace refresh coalesces to one active plus one queued request and ignores stale sequences', async () => {
  const pending = [];
  const harness = traceHarness(() => new Promise((resolve, reject) => pending.push({ resolve, reject })));
  const initial = harness.initDecisionTrace();
  const queued = harness.refreshDecisionTrace();
  const duplicate = harness.refreshDecisionTrace();
  assert.equal(pending.length, 1);

  pending[0].resolve(response(snapshot(10)));
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(pending.length, 2);
  assert.match(harness.document.getElementById('trace-status').textContent, /event 10/);

  pending[1].resolve(response(snapshot(9)));
  await Promise.all([initial, queued, duplicate]);
  assert.equal(pending.length, 2);
  assert.match(harness.document.getElementById('trace-status').textContent, /event 10/);
  assert.doesNotMatch(harness.document.getElementById('trace-status').textContent, /event 9/);
});

test('trace reports empty and error states without discarding current data', async () => {
  let payload = response({ schema_version: 1, run_id: 'empty', event_sequence: 0, elements: [] });
  const harness = traceHarness(async () => payload);
  await harness.initDecisionTrace();
  assert.match(harness.document.getElementById('trace-status').textContent, /No decision trace data/);

  await harness.refreshDecisionTrace();
  payload = { ok: false, status: 503, json: async () => ({}) };
  await harness.refreshDecisionTrace();
  assert.match(harness.document.getElementById('trace-status').textContent, /Unable to load decision trace/);
});

test('live tool and task events refresh trace and the Events feed while heartbeat does not', () => {
  const document = new FakeDocument(['event-list']);
  document.querySelector = selector => selector === '.live-panel' ? {} : null;
  const sandbox = { document, console, setTimeout, clearTimeout };
  sandbox.window = sandbox;
  let refreshCount = 0;
  sandbox.refreshDecisionTrace = () => { refreshCount += 1; };
  sandbox.EventSource = class {
    constructor() {
      this.listeners = {};
      sandbox.source = this;
    }
    addEventListener(type, listener) { this.listeners[type] = listener; }
    close() {}
  };
  vm.createContext(sandbox);
  vm.runInContext(fs.readFileSync('autoresearch_ui/static/live.js', 'utf8'), sandbox, { filename: 'live.js' });
  sandbox.AutoResearchLive.connect();
  const emit = type => sandbox.source.listeners[type]({
    lastEventId: '1', data: JSON.stringify({ type, actor: 'chief', timestamp: '2026-01-01T00:00:00Z' }),
  });

  emit('agent.tool_called');
  assert.equal(refreshCount, 1);
  emit('agent.heartbeat');
  assert.equal(refreshCount, 1);
  emit('task.completed');
  assert.equal(refreshCount, 2);
  assert.ok(sandbox.AutoResearchLive.eventTypes.includes('task.cancelled'));
  emit('task.cancelled');
  assert.equal(refreshCount, 3);
  assert.match(document.getElementById('event-list').textContent, /task\.cancelled/);
});

test('trace accepts a new run with a restarted sequence and resets render state', async () => {
  let current = snapshot(10);
  current.run_id = 'run-a';
  const harness = traceHarness(async () => response(current));
  await harness.initDecisionTrace();
  harness.__traceGraph.zoom(2);

  current = snapshot(1);
  current.run_id = 'run-b';
  current.elements[0].data.label = 'Run B research';
  await harness.refreshDecisionTrace();

  assert.match(harness.document.getElementById('trace-status').textContent, /run-b · event 1/);
  assert.equal(harness.__traceGraph.getElements()[0].data.label, 'Run B research');
  assert.equal(harness.__traceGraph.zoom(), 1);
});

test('trace preserves failed-refresh warning across filters until a fresh snapshot succeeds', async () => {
  let currentResponse = response(snapshot(1));
  const harness = traceHarness(async () => currentResponse);
  await harness.initDecisionTrace();
  currentResponse = { ok: false, status: 503, json: async () => ({}) };
  await harness.refreshDecisionTrace();
  assert.match(harness.document.getElementById('trace-status').textContent, /Existing data may be stale/);

  setFilter(harness, 'trace-actor-filter', 'worker-1');
  assert.deepEqual(visibleNodeIds(harness), ['worker']);
  assert.match(harness.document.getElementById('trace-status').textContent, /Existing data may be stale/);

  currentResponse = response(snapshot(2));
  await harness.refreshDecisionTrace();
  assert.match(harness.document.getElementById('trace-status').textContent, /event 2/);
  assert.doesNotMatch(harness.document.getElementById('trace-status').textContent, /stale/);
});
