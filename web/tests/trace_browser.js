const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { spawn } = require('node:child_process');

const token = 'unit-trace-browser-token-7f3a9c5e1b8d4f6a2c0e';
const rawSnapshot = {
  schema_version: 1,
  run_id: 'browser-run',
  event_sequence: 1,
  nodes: [
    {
      id: 'research', kind: 'research', label: 'Research <img src=x onerror="window.__xss=1">',
      status: 'running', actor: 'chief', event_id: 'event-1', sequence: 1,
    },
    {
      id: 'chief-tool', kind: 'tool_call', label: 'Chief tool', status: 'completed', actor: 'chief',
      task_id: 'task-1', tool: 'delegate', event_id: 'event-2', sequence: 2,
    },
    {
      id: 'worker', kind: 'tool_call', label: 'Worker tool', status: 'failed', actor: 'worker-1',
      task_id: 'task-1', tool: 'shell', event_id: 'event-3', sequence: 3,
      dead: true, dead_reason: 'Budget exhausted',
    },
  ],
  edges: [
    { id: 'required', source: 'research', target: 'chief-tool', kind: 'required' },
    { id: 'activity', source: 'chief-tool', target: 'worker', kind: 'has_activity' },
  ],
  success_path: { node_ids: ['research'], edge_ids: ['required'] },
};

function json(response, payload, status = 200) {
  response.writeHead(status, { 'Content-Type': 'application/json' });
  response.end(JSON.stringify(payload));
}

async function freePort() {
  const server = http.createServer();
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;
  await new Promise(resolve => server.close(resolve));
  return port;
}

(async () => {
  const upstreamRequests = [];
  const runtime = http.createServer((request, response) => {
    upstreamRequests.push(request);
    const routes = {
      '/api/v1/messages': { messages: [] },
      '/api/v1/trace/graph': rawSnapshot,
      '/api/v1/run/status': { name: 'Browser test', state: 'running', objective: 'Trace UI', budget: {} },
      '/api/v1/agents': { agents: [] },
      '/api/v1/tasks': { tasks: [] },
      '/api/v1/graph': { nodes: [], edges: [] },
      '/api/v1/experiments': { experiments: [] },
      '/api/v1/papers': { papers: [] },
      '/api/v1/events': { events: [] },
    };
    if (routes[request.url]) json(response, routes[request.url]);
    else json(response, { detail: 'Not found' }, 404);
  });
  await new Promise(resolve => runtime.listen(0, '127.0.0.1', resolve));
  const runtimePort = runtime.address().port;
  const uiPort = await freePort();
  const storage = fs.mkdtempSync(path.join(os.tmpdir(), 'autoresearch-trace-browser-'));
  const env = { ...process.env };
  delete env.AUTORESEARCH_OPERATOR_TOKEN_FILE;
  Object.assign(env, {
    AUTORESEARCH_OPERATOR_TOKEN: token,
    AUTORESEARCH_API: `http://127.0.0.1:${runtimePort}/api/v1`,
    AUTORESEARCH_UI_HOST: '127.0.0.1',
    AUTORESEARCH_UI_PORT: String(uiPort),
    NICEGUI_STORAGE_PATH: storage,
  });
  const child = spawn('uv', ['run', '--frozen', '--project', '.', 'python', '-m', 'autoresearch_ui.main'], {
    cwd: process.cwd(), env, stdio: ['ignore', 'pipe', 'pipe'],
  });
  let childOutput = '';
  child.stdout.on('data', chunk => { childOutput += chunk.toString(); });
  child.stderr.on('data', chunk => { childOutput += chunk.toString(); });
  const baseURL = `http://127.0.0.1:${uiPort}`;
  let browser;
  try {
    let healthy = false;
    for (let attempt = 0; attempt < 100; attempt += 1) {
      if (child.exitCode !== null) throw new Error(`UI exited before startup: ${childOutput}`);
      try {
        if ((await fetch(`${baseURL}/health`)).ok) {
          healthy = true;
          break;
        }
      } catch (_) {}
      await new Promise(resolve => setTimeout(resolve, 100));
    }
    if (!healthy) throw new Error(`UI did not become healthy: ${childOutput}`);

    browser = await chromium.launch({ headless: true });
    const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.addInitScript(() => {
      window.EventSource = class {
        constructor() {
          this.listeners = {};
          window.__traceEventSource = this;
        }
        addEventListener(type, listener) { this.listeners[type] = listener; }
        close() {}
      };
      let cytoscapeFactory;
      Object.defineProperty(window, 'cytoscape', {
        configurable: true,
        get: () => cytoscapeFactory,
        set: factory => {
          cytoscapeFactory = new Proxy(factory, {
            apply(target, thisArg, args) {
              const graph = Reflect.apply(target, thisArg, args);
              window.__traceGraph = graph;
              return graph;
            },
          });
        },
      });
    });

    await page.goto(`${baseURL}/trace`, { waitUntil: 'networkidle' });
    assert.equal(page.url(), `${baseURL}/login`);
    await page.getByLabel('Operator token', { exact: true }).fill(token);
    await Promise.all([
      page.waitForURL(`${baseURL}/`, { waitUntil: 'networkidle' }),
      page.getByRole('button', { name: 'Sign in', exact: true }).click(),
    ]);
    await page.goto(`${baseURL}/events`, { waitUntil: 'networkidle' });
    const traceLink = page.locator('a[href="/trace"]');
    assert.equal(await traceLink.count(), 1, 'Primary navigation must include Trace');
    await traceLink.click();
    await page.waitForURL(`${baseURL}/trace`, { waitUntil: 'networkidle' });
    await page.waitForSelector('#decision-trace canvas');
    await page.waitForFunction(() => window.__traceGraph?.nodes().length === 3);
    assert.equal(await page.getByRole('heading', { name: 'Decision trace', level: 1 }).count(), 1);
    assert.match(await page.title(), /Decision trace/);
    assert.match(await page.locator('.trace-legend').innerText(), /Solid arrows show dependency\/required/);
    assert.match(await page.locator('.trace-legend').innerText(), /Dotted arrows show observed activity, not causation/);
    assert.match(await page.locator('.trace-legend').innerText(), /Operational completion only—not scientific truth/);

    const sizes = await page.evaluate(() => window.__traceGraph.nodes().map(node => ({ id: node.id(), width: node.width() })));
    assert.equal(sizes.find(node => node.id === 'research').width, 72);
    assert.equal(sizes.find(node => node.id === 'chief-tool').width, 72);
    assert.equal(sizes.find(node => node.id === 'worker').width, 34);
    const edgeStyles = await page.evaluate(() => window.__traceGraph.edges().map(edge => ({
      id: edge.id(), line: edge.style('line-style'),
    })));
    assert.equal(edgeStyles.find(edge => edge.id === 'required').line, 'solid');
    assert.equal(edgeStyles.find(edge => edge.id === 'activity').line, 'dotted');

    const table = page.getByRole('table', { name: 'Decision trace nodes', exact: true });
    assert.equal(await table.locator('tbody tr').count(), 3);
    assert.equal(await table.locator('th[scope="col"]').count(), 8);
    const unsafeButton = page.getByRole('button', { name: 'Inspect Research <img src=x onerror="window.__xss=1">', exact: true });
    assert.equal(await unsafeButton.locator('img').count(), 0);
    await unsafeButton.focus();
    await page.keyboard.press('Enter');
    assert.match(await page.locator('#trace-details').innerText(), /Research <img src=x/);
    assert.equal(await page.evaluate(() => window.__xss), undefined);
    await page.evaluate(() => window.__traceGraph.getElementById('worker').emit('tap'));
    assert.match(await page.locator('#trace-details').innerText(), /Budget exhausted/);

    await page.getByLabel('Actor', { exact: true }).selectOption('worker-1');
    await page.getByLabel('Status', { exact: true }).selectOption('failed');
    await page.getByLabel('Dead state', { exact: true }).selectOption('true');
    await page.getByLabel('Success path', { exact: true }).selectOption('false');
    assert.equal(await table.locator('tbody tr').count(), 1);
    assert.deepEqual(await page.evaluate(() => window.__traceGraph.nodes().map(node => node.id())), ['worker']);
    await page.getByLabel('Status', { exact: true }).selectOption('running');
    assert.match(await table.locator('tbody').innerText(), /No decision trace nodes match/);
    for (const label of ['Actor', 'Status', 'Dead state', 'Success path']) {
      await page.getByLabel(label, { exact: true }).selectOption('');
    }
    const oldZoom = await page.evaluate(() => window.__traceGraph.zoom());
    await page.getByRole('button', { name: 'Zoom in', exact: true }).click();
    assert.ok(await page.evaluate(() => window.__traceGraph.zoom()) > oldZoom);
    await page.getByRole('button', { name: 'Zoom out', exact: true }).click();
    await page.getByRole('button', { name: 'Fit graph', exact: true }).click();

    await page.setViewportSize({ width: 500, height: 900 });
    assert.equal(await table.locator('thead').evaluate(element => getComputedStyle(element).display), 'none');
    await page.setViewportSize({ width: 1440, height: 1000 });

    const normalizedResponse = await page.request.get(`${baseURL}/internal/trace/elements`);
    const refreshed = await normalizedResponse.json();
    refreshed.event_sequence = 2;
    refreshed.elements.find(element => element.group === 'nodes' && element.data.id === 'research').data.label = 'Live research';
    await page.route('**/internal/trace/elements', route => route.fulfill({
      status: 200, contentType: 'application/json', body: JSON.stringify(refreshed),
    }));
    await page.evaluate(() => window.__traceEventSource.listeners['agent.tool_called']({
      lastEventId: '10',
      data: JSON.stringify({ type: 'agent.tool_called', actor: 'chief', timestamp: '2026-01-01T00:00:00Z' }),
    }));
    await page.getByRole('button', { name: 'Inspect Live research', exact: true }).waitFor();
    assert.match(await page.locator('#trace-status').innerText(), /event 2/);

    assert.ok(upstreamRequests.length > 0);
    assert.ok(upstreamRequests.every(request => request.headers.authorization === `Bearer ${token}`));
    assert.ok(upstreamRequests.every(request => !request.headers.cookie));
    assert.deepEqual(errors, []);
    console.log('Trace browser acceptance passed: navigation, proxy, Cytoscape, filters, details, safe text, live refresh, and responsive table');
  } finally {
    if (browser) await browser.close();
    child.kill('SIGTERM');
    await new Promise(resolve => {
      if (child.exitCode !== null) resolve();
      else {
        child.once('exit', resolve);
        setTimeout(resolve, 3000);
      }
    });
    await new Promise(resolve => runtime.close(resolve));
    fs.rmSync(storage, { recursive: true, force: true });
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
