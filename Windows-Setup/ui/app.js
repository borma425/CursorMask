'use strict';

const byId = (id) => document.getElementById(id);
const pathInput = byId('install-path');
const primary = byId('primary');
const scanButton = byId('scan');
const activity = byId('activity-log');
let snapshot;
let pending = false;
let editedPath = false;
let action = '';

function drawChip(id, text, color) {
  const chip = byId(id);
  chip.textContent = text;
  chip.className = 'chip' + (color ? ' ' + color : '');
}

function display(data) {
  const initial = !snapshot;
  const logChanged = initial || data.logs.join('\n') !== snapshot.logs.join('\n');
  snapshot = data;
  if (initial) byId('setup-version').textContent = `v${data.setup_version}`;
  document.body.dataset.phase = data.phase;
  document.body.dataset.busy = String(data.busy);
  byId('platform').textContent = data.platform;
  byId('summary').textContent = data.summary;
  byId('summary-detail').textContent = data.detail;
  byId('cursor-detail').textContent = data.cursor_detail;
  byId('node-detail').textContent = data.node_detail;
  byId('extension-detail').textContent = data.extension_detail;
  drawChip('cursor-state', data.cursor_state, data.cursor_color);
  drawChip('node-state', data.node_state, data.node_color);
  drawChip('extension-state', data.extension_state, data.extension_color);
  if (!editedPath && document.activeElement !== pathInput) pathInput.value = data.path;
  if (initial || data.candidates.join('\n') !== pathInput.dataset.options) {
    pathInput.dataset.options = data.candidates.join('\n');
    byId('known-installations').replaceChildren(...data.candidates.map((path) => {
      const option = document.createElement('option');
      option.value = path;
      return option;
    }));
  }
  if (logChanged) {
    activity.textContent = data.logs.join('\n\n');
    activity.scrollTop = activity.scrollHeight;
  }
  pathInput.disabled = data.busy || pending;
  scanButton.disabled = data.busy || pending;
  action = data.can_open && !data.can_install ? 'open' : 'install';
  const label = data.busy ? 'Working…' : editedPath ? 'Scan this folder' :
    data.can_open && !data.can_install ? 'Open Cursor' : data.can_install ? 'Install missing components' : 'Awaiting a valid selection';
  primary.firstChild.textContent = label;
  primary.disabled = data.busy || pending || (!editedPath && !data.can_install && !data.can_open);
}

async function refresh() {
  const response = await fetch('api/state', {cache: 'no-store'});
  if (!response.ok) throw new Error('Could not read local setup state.');
  display(await response.json());
}

async function run(name) {
  if (pending || (snapshot && snapshot.busy)) return;
  pending = true;
  if (snapshot) display(snapshot);
  const path = pathInput.value.trim();
  try {
    const response = await fetch('api/' + name, {
      method: 'POST',
      headers: {'Content-Type': 'application/json', 'X-Setup-Request': '1'},
      body: JSON.stringify({path}),
    });
    if (!response.ok) throw new Error((await response.text()).trim());
    editedPath = false;
    await refresh();
  } catch (error) {
    byId('summary').textContent = 'Setup needs attention';
    byId('summary-detail').textContent = error.message;
  } finally {
    pending = false;
    pathInput.disabled = Boolean(snapshot && snapshot.busy);
    scanButton.disabled = Boolean(snapshot && snapshot.busy);
    if (snapshot && !snapshot.busy) {
      primary.disabled = !editedPath && !snapshot.can_install && !snapshot.can_open;
    }
  }
}

pathInput.addEventListener('input', () => {
  editedPath = !snapshot || pathInput.value.trim() !== snapshot.path;
  if (snapshot) display(snapshot);
});
scanButton.addEventListener('click', () => run('scan'));
primary.addEventListener('click', () => run(editedPath ? 'scan' : action));
byId('project-website').addEventListener('click', async (event) => {
  const button = event.currentTarget;
  const status = byId('website-status');
  button.disabled = true;
  status.hidden = true;
  try {
    const response = await fetch('api/website', {
      method: 'POST',
      headers: {'X-Setup-Request': '1'},
    });
    if (!response.ok) throw new Error('Browser launch failed');
  } catch {
    status.textContent = 'Could not open your default browser. Visit borminto.com in your browser.';
    status.hidden = false;
  } finally {
    button.disabled = false;
  }
});
refresh().catch((error) => { byId('summary-detail').textContent = error.message; });
setInterval(() => {
  if (!pending) refresh().catch(() => {});
}, 800);
