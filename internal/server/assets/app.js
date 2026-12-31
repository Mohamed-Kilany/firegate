'use strict';
const $ = s => document.querySelector(s);
const $$ = s => [...document.querySelectorAll(s)];
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));

let token = new URLSearchParams(location.search).get('token') || sessionStorage.getItem('fg-token') || '';
if (token) sessionStorage.setItem('fg-token', token);

async function api(path, opts = {}) {
  const res = await fetch(path, {
    ...opts,
    headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + token, ...(opts.headers || {}) },
  });
  const text = await res.text();
  let data = null;
  try { data = JSON.parse(text); } catch { data = text; }
  if (!res.ok) throw new Error((data && data.error && data.error.message) || text || res.status);
  return data;
}

const state = {
  ws: null, suites: [], suiteData: {}, // file -> {content, suite}
  sel: null, // {file, phase, phaseIndex, scenarioIndex(flat), stepIndex}
  openTabs: [], env: '', tab: 'params', rtab: 'body',
  lastRun: null, lastStep: null, settings: {},
  collapsed: new Set(JSON.parse(localStorage.getItem('fg-collapsed') || '[]')),
  focusedKey: null, context: null, statusMap: new Map(),
};

function log(msg) {
  const el = $('#consoleLog');
  el.textContent += `[${new Date().toLocaleTimeString()}] ${msg}\n`;
  el.scrollTop = el.scrollHeight;
}

async function loadWorkspace() {
  state.ws = await api('/api/workspace');
  $('#wsName').textContent = state.ws.name || 'Workspace';
  $('#wsPath').textContent = state.ws.dir || '';
  $('#wsPath').title = state.ws.dir || '';
  const envSel = $('#envSelect');
  envSel.innerHTML = (state.ws.environments || []).map(e => `<option>${esc(e)}</option>`).join('');
  if (state.settings.defaultEnv && state.ws.environments.includes(state.settings.defaultEnv)) {
    envSel.value = state.settings.defaultEnv;
  }
  state.env = envSel.value;
  renderTree();
  renderIssues();
  log(`Loaded workspace ${state.ws.name} (${state.ws.suites.length} suites)`);
}

function renderIssues() {
  const issues = (state.ws && state.ws.issues) || [];
  $('#issuesBox').innerHTML = issues.map(i =>
    `<div>${i.warning ? '⚠' : '✗'} ${esc(i.file)}${i.line ? ':' + i.line : ''} ${esc(i.message)}</div>`).join('');
}

// ---- tree ----
const suiteKey = file => `suite:${file}`;
const scenKey = (file, phase, i) => `scen:${file}|${phase}|${i}`;
const stepKey = (file, phase, i, j) => `step:${file}|${phase}|${i}|${j}`;

function persistCollapsed() {
  try { localStorage.setItem('fg-collapsed', JSON.stringify([...state.collapsed])); } catch {}
}
function toggleCollapsed(key) {
  if (state.collapsed.has(key)) state.collapsed.delete(key);
  else state.collapsed.add(key);
  persistCollapsed();
  renderTree();
}
function expandAncestors(file, phase, phaseIndex) {
  state.collapsed.delete(suiteKey(file));
  state.collapsed.delete(scenKey(file, phase, phaseIndex));
  persistCollapsed();
}

function highlight(text, q) {
  if (!q) return esc(text);
  const lower = String(text).toLowerCase();
  let out = '', i = 0;
  for (;;) {
    const at = lower.indexOf(q, i);
    if (at < 0) return out + esc(String(text).slice(i));
    out += esc(String(text).slice(i, at)) + '<mark>' + esc(String(text).slice(at, at + q.length)) + '</mark>';
    i = at + q.length;
  }
}

// Status lookup built once per run: "suite|scenario|step|occurrence".
function buildStatusMap(result) {
  const map = new Map();
  for (const suite of result?.suites || []) {
    for (const sc of suite.scenarios || []) {
      const seen = {};
      for (const st of sc.steps || []) {
        const occ = seen[st.name] = (seen[st.name] ?? -1) + 1;
        map.set(`${suite.name}|${sc.name}|${st.name}|${occ}`,
          st.skipped ? 'skip' : (st.passed ? 'pass' : 'fail'));
      }
    }
  }
  return map;
}
function aggregateStatus(statuses) {
  const present = statuses.filter(Boolean);
  if (!present.length) return '';
  if (present.includes('fail')) return 'fail';
  if (present.every(s => s === 'skip')) return 'skip';
  return 'pass';
}

let visibleRows = []; // [{key, kind, file, phase, phaseIndex, stepIndex, parentKey}] in render order

function renderTree() {
  const tree = $('#tree');
  const scrollTop = tree.scrollTop;
  const q = $('#treeSearch').value.trim().toLowerCase();
  visibleRows = [];
  tree.innerHTML = '';
  let anyVisible = false;

  for (const suite of state.ws?.suites || []) {
    const suiteMatch = !q || suite.name.toLowerCase().includes(q);
    // Pre-compute scenario/step visibility + statuses.
    const phaseCount = {};
    const scenInfos = suite.scenarios.map(sc => {
      const phaseIndex = phaseCount[sc.phase] = (phaseCount[sc.phase] ?? -1) + 1;
      const scenMatch = suiteMatch || sc.name.toLowerCase().includes(q);
      const seen = {};
      const steps = sc.steps.map((st, stepIndex) => {
        const occ = seen[st.name] = (seen[st.name] ?? -1) + 1;
        const status = state.statusMap.get(`${suite.name}|${sc.name}|${st.name}|${occ}`) || '';
        const visible = !q || scenMatch || st.name.toLowerCase().includes(q) ||
          st.method.toLowerCase() === q;
        return { st, stepIndex, status, visible };
      });
      return { sc, phaseIndex, steps, visible: !q || scenMatch || steps.some(s => s.visible) };
    });
    if (q && !suiteMatch && !scenInfos.some(s => s.visible)) continue;
    anyVisible = true;

    const suiteStatuses = scenInfos.flatMap(s => s.steps.map(x => x.status));
    const suiteStatus = aggregateStatus(suiteStatuses);
    const totalSteps = scenInfos.reduce((n, s) => n + s.steps.length, 0);
    const passedSteps = suiteStatuses.filter(s => s === 'pass').length;
    const suiteCollapsed = !q && state.collapsed.has(suiteKey(suite.file));

    const suiteEl = document.createElement('div');
    suiteEl.className = 'tree-node';
    const sRow = treeRow({
      kind: 'suite', key: suiteKey(suite.file), file: suite.file,
      label: suite.name, q, collapsed: suiteCollapsed, hasChildren: scenInfos.length > 0,
      status: suiteStatus,
      count: suiteStatus ? `${passedSteps}/${totalSteps}` : `${totalSteps}`,
      title: suite.file,
      onToggle: () => toggleCollapsed(suiteKey(suite.file)),
      onClick: () => { state.context = { file: suite.file }; state.focusedKey = suiteKey(suite.file); toggleCollapsed(suiteKey(suite.file)); },
      onDblClick: () => selectSuite(suite.file),
      menu: () => [
        { label: '▶ Run suite', run: () => runGate({ suite: suite.file }, `suite ${suite.name}`) },
        { label: 'Open first step', run: () => selectSuite(suite.file) },
        { label: suiteCollapsed ? 'Expand' : 'Collapse', run: () => toggleCollapsed(suiteKey(suite.file)) },
        { label: 'View YAML', run: async () => { await selectSuite(suite.file); if ($('#yamlPane').hidden) toggleYAML(); } },
        { sep: true },
        { label: '＋ Add scenario', run: () => addScenario(suite.file) },
        { label: '＋ New suite…', run: newSuite },
      ],
      runAction: () => runGate({ suite: suite.file }, `suite ${suite.name}`),
    });
    suiteEl.appendChild(sRow);
    visibleRows.push({ key: suiteKey(suite.file), kind: 'suite', file: suite.file, parentKey: null });

    if (!suiteCollapsed) {
      const kids = document.createElement('div');
      kids.className = 'tree-children';
      for (const info of scenInfos) {
        if (!info.visible) continue;
        const { sc, phaseIndex } = info;
        const key = scenKey(suite.file, sc.phase, phaseIndex);
        const scenCollapsed = !q && state.collapsed.has(key);
        const scenStatus = aggregateStatus(info.steps.map(s => s.status));
        const scenPassed = info.steps.filter(s => s.status === 'pass').length;
        const scEl = document.createElement('div');
        scEl.className = 'tree-node';
        scEl.appendChild(treeRow({
          kind: 'scenario', key, file: suite.file, label: sc.name, q,
          collapsed: scenCollapsed, hasChildren: info.steps.length > 0,
          status: scenStatus,
          badge: sc.phase !== 'scenario' ? sc.phase : '',
          count: scenStatus ? `${scenPassed}/${info.steps.length}` : '',
          onToggle: () => toggleCollapsed(key),
          onClick: () => {
            state.context = { file: suite.file, phase: sc.phase, phaseIndex, scenarioName: sc.name };
            state.focusedKey = key;
            toggleCollapsed(key);
          },
          onDblClick: () => { if (sc.steps[0]) selectStep(suite.file, sc.phase, phaseIndex, 0, sc.name, sc.steps[0].name); },
          menu: () => [
            { label: '▶ Run scenario', run: () => runGate({ suite: suite.file, scenario: sc.name }, `scenario ${sc.name}`) },
            { label: scenCollapsed ? 'Expand' : 'Collapse', run: () => toggleCollapsed(key) },
            { sep: true },
            { label: '＋ Add step', run: () => addStep(suite.file, sc.phase, phaseIndex) },
          ],
          runAction: () => runGate({ suite: suite.file, scenario: sc.name }, `scenario ${sc.name}`),
        }));
        visibleRows.push({ key, kind: 'scenario', file: suite.file, phase: sc.phase, phaseIndex, parentKey: suiteKey(suite.file) });

        if (!scenCollapsed) {
          const stepKids = document.createElement('div');
          stepKids.className = 'tree-children';
          for (const { st, stepIndex, status, visible } of info.steps) {
            if (!visible) continue;
            const sKey = stepKey(suite.file, sc.phase, phaseIndex, stepIndex);
            const selected = state.sel && state.sel.file === suite.file && state.sel.phase === sc.phase &&
              state.sel.phaseIndex === phaseIndex && state.sel.stepIndex === stepIndex;
            stepKids.appendChild(treeRow({
              kind: 'step', key: sKey, file: suite.file, label: st.name, q,
              method: st.method, status, selected,
              badge: st.cleanup ? 'cleanup' : (st.skip ? 'skip' : ''),
              title: `${st.method} ${st.url || ''}`,
              onClick: () => selectStep(suite.file, sc.phase, phaseIndex, stepIndex, sc.name, st.name),
              menu: () => [
                { label: '▶ Run step', run: async () => { await selectStep(suite.file, sc.phase, phaseIndex, stepIndex, sc.name, st.name); runGate({ suite: suite.file, scenario: sc.name, step: st.name }, `step ${st.name}`); } },
                { label: 'Open', run: () => selectStep(suite.file, sc.phase, phaseIndex, stepIndex, sc.name, st.name) },
                { label: 'View YAML', run: async () => { await selectStep(suite.file, sc.phase, phaseIndex, stepIndex, sc.name, st.name); if ($('#yamlPane').hidden) toggleYAML(); } },
                { sep: true },
                { label: 'Duplicate step', run: () => duplicateStep(suite.file, sc.phase, phaseIndex, stepIndex) },
                { label: 'Delete step', danger: true, run: () => deleteStep(suite.file, sc.phase, phaseIndex, stepIndex) },
              ],
              runAction: async () => { await selectStep(suite.file, sc.phase, phaseIndex, stepIndex, sc.name, st.name); runGate({ suite: suite.file, scenario: sc.name, step: st.name }, `step ${st.name}`); },
            }));
            visibleRows.push({ key: sKey, kind: 'step', file: suite.file, phase: sc.phase, phaseIndex, stepIndex, scenarioName: sc.name, stepName: st.name, parentKey: key });
          }
          scEl.appendChild(stepKids);
        }
        kids.appendChild(scEl);
      }
      suiteEl.appendChild(kids);
    }
    tree.appendChild(suiteEl);
  }

  if (!anyVisible) {
    tree.innerHTML = `<div class="tree-empty">${q
      ? `No suites, scenarios or steps match “${esc(q)}”.`
      : 'No suites yet. Create one with ＋ or import a collection.'}</div>`;
  }
  tree.scrollTop = scrollTop;
}

function treeRow(o) {
  const row = document.createElement('div');
  row.className = `tree-row ${o.kind}` + (o.selected ? ' selected' : '') +
    (state.focusedKey === o.key ? ' focused' : '');
  row.dataset.key = o.key;
  row.setAttribute('role', 'treeitem');
  if (o.title) row.title = o.title;
  let html = '';
  if (o.kind === 'step') {
    html += `<span class="twisty leaf">▶</span>`;
    html += `<span class="method ${esc(o.method)}">${esc(o.method)}</span>`;
  } else {
    html += `<span class="twisty${o.collapsed ? '' : ' open'}${o.hasChildren ? '' : ' leaf'}">▶</span>`;
    html += `<span class="folder-ico"><svg width="15" height="13" viewBox="0 0 16 14" fill="none" stroke="currentColor" stroke-width="1.3"><path d="M1 3.5A1.5 1.5 0 0 1 2.5 2h3l1.7 2H13.5A1.5 1.5 0 0 1 15 5.5v6A1.5 1.5 0 0 1 13.5 13h-11A1.5 1.5 0 0 1 1 11.5v-8z"/></svg></span>`;
    if (o.status) html += `<span class="status-dot ${o.status}" title="${o.status}"></span>`;
  }
  html += `<span class="label">${highlight(o.label, o.q)}</span>`;
  if (o.badge) html += `<span class="badge ${esc(o.badge)}">${esc(o.badge)}</span>`;
  if (o.kind === 'step' && o.status) html += `<span class="lozenge ${o.status}">${o.status.toUpperCase()}</span>`;
  if (o.count) html += `<span class="count">${esc(o.count)}</span>`;
  html += `<span class="row-actions"><button data-act="run" title="Run">▶</button><button data-act="menu" title="More actions">⋯</button></span>`;
  row.innerHTML = html;

  const twisty = row.querySelector('.twisty');
  if (o.onToggle) twisty.onclick = e => { e.stopPropagation(); o.onToggle(); };
  row.onclick = e => {
    const act = e.target.closest('[data-act]')?.dataset.act;
    if (act === 'run') { e.stopPropagation(); o.runAction?.(); return; }
    if (act === 'menu') { e.stopPropagation(); openCtxMenu(e.clientX, e.clientY, o.menu()); return; }
    state.focusedKey = o.key;
    o.onClick?.();
  };
  if (o.onDblClick) row.ondblclick = e => { e.preventDefault(); o.onDblClick(); };
  row.oncontextmenu = e => { e.preventDefault(); state.focusedKey = o.key; openCtxMenu(e.clientX, e.clientY, o.menu()); };
  return row;
}

function openCtxMenu(x, y, items) {
  const menu = $('#ctxMenu');
  menu.innerHTML = '';
  for (const item of items) {
    if (item.sep) { const d = document.createElement('div'); d.className = 'ctx-sep'; menu.appendChild(d); continue; }
    const b = document.createElement('button');
    b.className = 'ctx-item' + (item.danger ? ' danger' : '');
    b.textContent = item.label;
    b.onclick = () => { menu.hidden = true; item.run(); };
    menu.appendChild(b);
  }
  menu.hidden = false;
  const r = menu.getBoundingClientRect();
  menu.style.left = Math.min(x, innerWidth - r.width - 8) + 'px';
  menu.style.top = Math.min(y, innerHeight - r.height - 8) + 'px';
}
function closeCtxMenu() { $('#ctxMenu').hidden = true; }

async function addScenario(file) {
  await api('/api/edit', { method: 'POST', body: JSON.stringify({
    file, path: ['scenarios'],
    append: { name: 'New scenario', steps: [{ name: 'GET health',
      request: { method: 'GET', url: '{{baseUrl}}/health' }, expect: { status: 200 } }] } }) });
  state.collapsed.delete(suiteKey(file)); persistCollapsed();
  await refreshSuiteModel(file);
  log('Scenario added');
}
async function addStep(file, phase, phaseIndex) {
  await api('/api/edit', { method: 'POST', body: JSON.stringify({
    file, path: [phaseKey(phase), phaseIndex, 'steps'],
    append: { name: 'New step', request: { method: 'GET', url: '{{baseUrl}}/' }, expect: { status: 200 } } }) });
  expandAncestors(file, phase, phaseIndex);
  await refreshSuiteModel(file);
  log('Step added');
}
async function duplicateStep(file, phase, phaseIndex, stepIndex) {
  const data = await ensureSuite(file);
  const step = data.suite[phaseKey(phase)][phaseIndex].steps[stepIndex];
  await api('/api/edit', { method: 'POST', body: JSON.stringify({
    file, path: [phaseKey(phase), phaseIndex, 'steps'],
    append: JSON.parse(JSON.stringify(step)) }) });
  await refreshSuiteModel(file);
  log('Step duplicated');
}
async function deleteStep(file, phase, phaseIndex, stepIndex) {
  await api('/api/edit', { method: 'POST', body: JSON.stringify({
    file, path: [phaseKey(phase), phaseIndex, 'steps', stepIndex], delete: true }) });
  state.openTabs = state.openTabs.filter(t => t.id !== `${file}|${phase}|${phaseIndex}|${stepIndex}`);
  await refreshSuiteModel(file);
  if (state.sel && state.sel.file === file) { state.sel.stepIndex = 0; renderTabs(); renderEditor(); }
  log('Step deleted');
}

function treeKeydown(e) {
  if (!visibleRows.length) return;
  const idx = visibleRows.findIndex(r => r.key === state.focusedKey);
  const focusRow = i => {
    const row = visibleRows[Math.max(0, Math.min(i, visibleRows.length - 1))];
    if (!row) return;
    state.focusedKey = row.key;
    renderTree();
    document.querySelector(`.tree-row[data-key="${CSS.escape(row.key)}"]`)
      ?.scrollIntoView({ block: 'nearest' });
  };
  switch (e.key) {
    case 'ArrowDown': e.preventDefault(); focusRow(idx < 0 ? 0 : idx + 1); break;
    case 'ArrowUp': e.preventDefault(); focusRow(idx < 0 ? 0 : idx - 1); break;
    case 'Home': e.preventDefault(); focusRow(0); break;
    case 'End': e.preventDefault(); focusRow(visibleRows.length - 1); break;
    case 'ArrowRight': {
      e.preventDefault();
      const row = visibleRows[idx];
      if (row && row.kind !== 'step' && state.collapsed.has(row.key)) toggleCollapsed(row.key);
      else if (row) focusRow(idx + 1);
      break;
    }
    case 'ArrowLeft': {
      e.preventDefault();
      const row = visibleRows[idx];
      if (row && row.kind !== 'step' && !state.collapsed.has(row.key)) toggleCollapsed(row.key);
      else if (row?.parentKey) focusRow(visibleRows.findIndex(r => r.key === row.parentKey));
      break;
    }
    case 'Enter':
    case ' ': {
      e.preventDefault();
      const row = visibleRows[idx];
      if (!row) break;
      if (row.kind === 'step') selectStep(row.file, row.phase, row.phaseIndex, row.stepIndex, row.scenarioName, row.stepName);
      else toggleCollapsed(row.key);
      break;
    }
  }
}

async function ensureSuite(file) {
  if (!state.suiteData[file]) {
    state.suiteData[file] = await api('/api/suites/' + file);
  }
  return state.suiteData[file];
}

async function selectSuite(file) {
  state.collapsed.delete(suiteKey(file)); persistCollapsed();
  state.context = { file };
  const data = await ensureSuite(file);
  const suite = data.suite;
  const phases = [['setup', suite.setup], ['scenarios', suite.scenarios], ['teardown', suite.teardown]];
  for (const [phase, list] of phases) {
    if (list && list.length && list[0].steps && list[0].steps.length) {
      const phaseName = phase === 'scenarios' ? 'scenario' : phase;
      return selectStep(file, phaseName, 0, 0, list[0].name, list[0].steps[0].name);
    }
  }
}

function phaseKey(phase) { return phase === 'scenario' ? 'scenarios' : phase; }

function currentStep() {
  if (!state.sel) return null;
  const data = state.suiteData[state.sel.file];
  if (!data) return null;
  const list = data.suite[phaseKey(state.sel.phase)] || [];
  const sc = list[state.sel.phaseIndex];
  if (!sc) return null;
  return { suite: data.suite, scenario: sc, step: sc.steps[state.sel.stepIndex] };
}

async function selectStep(file, phase, phaseIndex, stepIndex, scenarioName, stepName) {
  const data = await ensureSuite(file);
  state.sel = { file, phase, phaseIndex, stepIndex };
  state.context = { file, phase, phaseIndex, scenarioName };
  state.focusedKey = stepKey(file, phase, phaseIndex, stepIndex);
  expandAncestors(file, phase, phaseIndex);
  const tabId = `${file}|${phase}|${phaseIndex}|${stepIndex}`;
  if (!state.openTabs.find(t => t.id === tabId)) {
    const method = data.suite[phaseKey(phase)]?.[phaseIndex]?.steps?.[stepIndex]?.request?.method || '';
    state.openTabs.push({ id: tabId, file, phase, phaseIndex, stepIndex, label: stepName, method });
  }
  renderTabs();
  renderTree();
  renderEditor();
}

function renderTabs() {
  const bar = $('#tabsBar');
  bar.innerHTML = '';
  for (const t of state.openTabs) {
    const el = document.createElement('div');
    el.className = 'open-tab' + (state.sel && t.id === `${state.sel.file}|${state.sel.phase}|${state.sel.phaseIndex}|${state.sel.stepIndex}` ? ' active' : '');
    el.innerHTML = `${t.method ? `<span class="method ${esc(t.method)}">${esc(t.method)}</span>` : ''}<span>${esc(t.label)}</span><span class="x" title="Close tab">✕</span>`;
    el.title = t.file;
    el.onclick = e => {
      if (e.target.classList.contains('x')) {
        const wasActive = state.sel && t.id === `${state.sel.file}|${state.sel.phase}|${state.sel.phaseIndex}|${state.sel.stepIndex}`;
        const idx = state.openTabs.findIndex(x => x.id === t.id);
        state.openTabs = state.openTabs.filter(x => x.id !== t.id);
        const next = state.openTabs[Math.min(idx, state.openTabs.length - 1)];
        if (wasActive && next) selectStep(next.file, next.phase, next.phaseIndex, next.stepIndex, '', next.label);
        else renderTabs();
      } else {
        selectStep(t.file, t.phase, t.phaseIndex, t.stepIndex, '', t.label);
      }
    };
    bar.appendChild(el);
  }
  const plus = document.createElement('button');
  plus.id = 'tabPlusBtn';
  plus.textContent = '＋';
  plus.title = state.sel ? 'Add step to this scenario' : 'New suite';
  plus.onclick = () => {
    if (state.sel) addStep(state.sel.file, state.sel.phase, state.sel.phaseIndex);
    else newSuite();
  };
  bar.appendChild(plus);
}

let saveTimer = null;
function edit(path, value) {
  // path relative to step; full path built from selection
  if (!state.sel) return;
  const full = [phaseKey(state.sel.phase), state.sel.phaseIndex, 'steps', state.sel.stepIndex, ...path];
  clearTimeout(saveTimer);
  saveTimer = setTimeout(async () => {
    try {
      const res = await api('/api/edit', {
        method: 'POST',
        body: JSON.stringify({ file: state.sel.file, path: full, value }),
      });
      state.suiteData[state.sel.file].content = res.content;
      state.suiteData[state.sel.file].issues = res.issues;
      log(`Saved ${state.sel.file} ${full.join('.')}`);
      refreshSuiteModel(state.sel.file);
    } catch (e) { log('Save failed: ' + e.message); }
  }, 350);
}

async function refreshSuiteModel(file) {
  const fresh = await api('/api/suites/' + file);
  state.suiteData[file] = fresh;
  const ws = await api('/api/workspace');
  state.ws = ws;
  renderTree(); renderIssues();
}

function kvRows(map, onChange, keyPh = 'key', valPh = 'value') {
  const wrap = document.createElement('div');
  const entries = Object.entries(map || {});
  const render = () => {
    wrap.innerHTML = '';
    const head = document.createElement('div');
    head.className = 'kv-head';
    head.innerHTML = `<span>${esc(keyPh)}</span><span>${esc(valPh)}</span><span></span>`;
    wrap.appendChild(head);
    entries.forEach(([k, v], i) => {
      const row = document.createElement('div');
      row.className = 'kv-row';
      row.innerHTML = `<input placeholder="${keyPh}" value="${esc(k)}"><input placeholder="${valPh}" value="${esc(v)}"><button title="Remove">✕</button>`;
      const [ki, vi, del] = row.children;
      const commit = () => {
        entries[i] = [ki.value, vi.value];
        const obj = {};
        for (const [ek, ev] of entries) if (ek) obj[ek] = ev;
        onChange(obj);
      };
      ki.onchange = commit; vi.onchange = commit;
      del.onclick = () => { entries.splice(i, 1); render(); commit(); };
      wrap.appendChild(row);
    });
    const add = document.createElement('button');
    add.className = 'kv-add';
    add.textContent = '＋ Add';
    add.onclick = () => { entries.push(['', '']); render(); };
    wrap.appendChild(add);
  };
  render();
  return wrap;
}

function renderEditor() {
  const cur = currentStep();
  const body = $('#tabBody');
  if (!cur || !cur.step) {
    body.innerHTML = '<p class="hint">Select a step in the tree.</p>';
    return;
  }
  const { step } = cur;
  $('#breadcrumb').innerHTML =
    `${esc(cur.suite.name)}<span class="crumb-sep">/</span>${esc(cur.scenario.name)}` +
    `<span class="crumb-sep">/</span><span class="crumb-last">${esc(step.name)}</span>`;
  const methodSel = $('#methodSelect');
  methodSel.value = step.request.method || 'GET';
  methodSel.className = methodSel.value;
  $('#urlInput').value = step.request.url || '';
  $$('#editorTabs button').forEach(b => b.classList.toggle('active', b.dataset.tab === state.tab));
  body.innerHTML = '';

  if (state.tab === 'params') {
    body.appendChild(kvRows(step.request.query || {}, obj => edit(['request', 'query'], obj), 'parameter', 'value'));
  } else if (state.tab === 'headers') {
    body.appendChild(kvRows(step.request.headers || {}, obj => edit(['request', 'headers'], obj), 'header', 'value'));
  } else if (state.tab === 'auth') {
    const auth = step.request.auth || { type: 'none' };
    body.innerHTML = `
      <label class="row">Type
        <select id="authType">
          ${['none','bearer','apiKey','basic','oauth2ClientCredentials'].map(t =>
            `<option ${auth.type === t ? 'selected' : ''}>${t}</option>`).join('')}
        </select>
      </label>
      <div id="authFields"></div>
      <p class="hint">Use {{env.NAME}} for secrets and {{token}} for extracted values. Secrets are masked in results.</p>`;
    const fields = $('#authFields');
    const fieldDefs = {
      bearer: [['token', 'Token']],
      apiKey: [['header', 'Header name'], ['value', 'Value']],
      basic: [['username', 'Username'], ['password', 'Password']],
      oauth2ClientCredentials: [['tokenUrl', 'Token URL'], ['clientId', 'Client ID'], ['clientSecret', 'Client secret'], ['scope', 'Scope']],
    };
    const renderFields = () => {
      const type = $('#authType').value;
      fields.innerHTML = '';
      for (const [key, label] of fieldDefs[type] || []) {
        const row = document.createElement('label');
        row.className = 'row';
        row.innerHTML = `${label} <input style="flex:1" value="${esc(auth[key] || '')}">`;
        row.querySelector('input').onchange = e => {
          auth.type = type; auth[key] = e.target.value;
          edit(['request', 'auth'], auth);
        };
        fields.appendChild(row);
      }
    };
    $('#authType').onchange = () => {
      const type = $('#authType').value;
      if (type === 'none') edit(['request', 'auth'], null);
      else { auth.type = type; edit(['request', 'auth'], auth); }
      renderFields();
    };
    renderFields();
  } else if (state.tab === 'body') {
    const kind = step.request.body !== undefined ? 'json'
      : step.request.bodyForm ? 'form'
      : step.request.bodyRaw !== undefined ? 'raw' : 'none';
    body.innerHTML = `
      <div class="seg" id="bodyKind">
        ${[['none','none'],['json','JSON'],['form','form-data'],['raw','raw']]
          .map(([k, label]) => `<button data-kind="${k}" class="${kind === k ? 'active' : ''}">${label}</button>`).join('')}
      </div><div id="bodyEditor"></div>`;
    const ed = $('#bodyEditor');
    let bodyKind = kind;
    const renderBody = () => {
      const k = bodyKind;
      ed.innerHTML = '';
      if (k === 'json') {
        const ta = document.createElement('textarea');
        ta.rows = 14; ta.spellcheck = false;
        ta.value = JSON.stringify(step.request.body ?? {}, null, 2);
        ta.onchange = () => {
          try { edit(['request', 'body'], JSON.parse(ta.value)); }
          catch (e) { log('Body is not valid JSON: ' + e.message); }
        };
        ed.appendChild(ta);
      } else if (k === 'form') {
        ed.appendChild(kvRows(step.request.bodyForm || {}, obj => edit(['request', 'bodyForm'], obj), 'field', 'value'));
      } else if (k === 'raw') {
        const ta = document.createElement('textarea');
        ta.rows = 10; ta.value = step.request.bodyRaw || '';
        ta.onchange = () => edit(['request', 'bodyRaw'], ta.value);
        ed.appendChild(ta);
      }
    };
    $$('#bodyKind button').forEach(b => b.onclick = () => {
      bodyKind = b.dataset.kind;
      $$('#bodyKind button').forEach(x => x.classList.toggle('active', x === b));
      renderBody();
    });
    renderBody();
  } else if (state.tab === 'assertions') {
    const exp = step.expect || {};
    body.innerHTML = `
      <label class="row">Expected status <input id="expStatus" value="${esc(exp.status ?? '')}" placeholder="200, [200, 201] or 2xx"></label>
      <label class="row">JSON Schema file <input id="expSchema" style="flex:1" value="${esc(exp.schema || '')}" placeholder="schemas/user.json"></label>
      <label class="row">Max duration (ms) <input id="expDur" type="number" value="${esc(exp.maxDurationMs || '')}"></label>
      <h2>JSON assertions</h2><div id="assertRows"></div>`;
    const saveExpect = () => {
      const statusRaw = $('#expStatus').value.trim();
      let status = statusRaw;
      if (/^\d+$/.test(statusRaw)) status = parseInt(statusRaw, 10);
      else if (statusRaw.startsWith('[')) { try { status = JSON.parse(statusRaw); } catch {} }
      const next = { ...exp, status, schema: $('#expSchema').value || undefined,
        maxDurationMs: parseInt($('#expDur').value, 10) || undefined };
      if (!next.schema) delete next.schema;
      if (!next.maxDurationMs) delete next.maxDurationMs;
      if (statusRaw === '') delete next.status;
      edit(['expect'], next);
      Object.assign(exp, next);
    };
    ['expStatus', 'expSchema', 'expDur'].forEach(id => $('#' + id).onchange = saveExpect);
    const rows = (exp.json || []).map(a => {
      const op = ['equals','notEquals','contains','matches','type','count','greaterThan','lessThan']
        .find(o => a[o] !== undefined) || (a.absent ? 'absent' : 'exists');
      return { path: a.path || '', op, value: a[op] ?? '' };
    });
    const wrap = $('#assertRows');
    const renderRows = () => {
      wrap.innerHTML = '';
      rows.forEach((r, i) => {
        const row = document.createElement('div');
        row.className = 'assert-row';
        row.innerHTML = `<input placeholder="$.path" value="${esc(r.path)}">
          <select>${['equals','notEquals','contains','matches','type','count','greaterThan','lessThan','exists','absent']
            .map(o => `<option ${r.op === o ? 'selected' : ''}>${o}</option>`).join('')}</select>
          <input placeholder="expected" value="${esc(r.value)}"><button title="Remove">✕</button>`;
        const [pi, oi, vi, del] = row.children;
        const commit = () => {
          rows[i] = { path: pi.value, op: oi.value, value: vi.value };
          exp.json = rows.filter(x => x.path).map(x => {
            if (x.op === 'absent') return { path: x.path, absent: true };
            if (x.op === 'exists') return { path: x.path, exists: true };
            let v = x.value;
            if (x.op === 'count') v = parseInt(v, 10) || 0;
            else if (/^-?\d+(\.\d+)?$/.test(v) && x.op !== 'matches' && x.op !== 'type') v = Number(v);
            else if (v === 'true' || v === 'false') v = v === 'true';
            return { path: x.path, [x.op]: v };
          });
          edit(['expect'], exp);
        };
        pi.onchange = commit; oi.onchange = commit; vi.onchange = commit;
        del.onclick = () => { rows.splice(i, 1); renderRows(); commit(); };
        wrap.appendChild(row);
      });
      const add = document.createElement('button');
      add.textContent = '＋ Add assertion';
      add.onclick = () => { rows.push({ path: '$.', op: 'equals', value: '' }); renderRows(); };
      wrap.appendChild(add);
    };
    renderRows();
  } else if (state.tab === 'extract') {
    body.innerHTML = '<p class="hint">Save response values for later steps: variable name ← JSONPath (or header:Name).</p>';
    body.appendChild(kvRows(step.extract || {}, obj => edit(['extract'], obj), 'variable', '$.path'));
  } else if (state.tab === 'flow') {
    body.innerHTML = `
      <label class="row"><input type="checkbox" id="flowCleanup" ${step.cleanup ? 'checked' : ''}> Cleanup step (runs even after failure)</label>
      <label class="row"><input type="checkbox" id="flowSkip" ${step.skip ? 'checked' : ''}> Skip this step</label>
      <h2>Retry</h2>
      <label class="row">Attempts <input id="retryAttempts" type="number" value="${esc(step.retry?.attempts || '')}"></label>
      <label class="row">On status (comma list) <input id="retryStatus" value="${esc((step.retry?.onStatus || []).join(','))}"></label>
      <label class="row">Delay (ms) <input id="retryDelay" type="number" value="${esc(step.retry?.delayMs || '')}"></label>
      <h2>Poll until expectations pass</h2>
      <label class="row">Timeout (ms) <input id="pollTimeout" type="number" value="${esc(step.poll?.timeoutMs || '')}"></label>
      <label class="row">Interval (ms) <input id="pollInterval" type="number" value="${esc(step.poll?.intervalMs || '')}"></label>
      <h2>Scenario</h2>
      <div class="row">
        <button id="addStepBtn">＋ Add step</button>
        <button id="dupStepBtn">Duplicate step</button>
        <button id="delStepBtn">Delete step</button>
        <button id="addScenarioBtn">＋ Add scenario</button>
      </div>`;
    $('#flowCleanup').onchange = e => edit(['cleanup'], e.target.checked);
    $('#flowSkip').onchange = e => edit(['skip'], e.target.checked);
    const saveRetry = () => {
      const attempts = parseInt($('#retryAttempts').value, 10);
      if (!attempts) return edit(['retry'], null);
      edit(['retry'], {
        attempts,
        onStatus: $('#retryStatus').value.split(',').map(s => parseInt(s.trim(), 10)).filter(Boolean),
        delayMs: parseInt($('#retryDelay').value, 10) || 0,
      });
    };
    ['retryAttempts','retryStatus','retryDelay'].forEach(id => $('#' + id).onchange = saveRetry);
    const savePoll = () => {
      const timeoutMs = parseInt($('#pollTimeout').value, 10);
      if (!timeoutMs) return edit(['poll'], null);
      edit(['poll'], { timeoutMs, intervalMs: parseInt($('#pollInterval').value, 10) || 1000 });
    };
    ['pollTimeout','pollInterval'].forEach(id => $('#' + id).onchange = savePoll);
    $('#addStepBtn').onclick = () => appendToScenario({
      name: 'New step', request: { method: 'GET', url: '{{baseUrl}}/' }, expect: { status: 200 },
    });
    $('#dupStepBtn').onclick = () => appendToScenario(JSON.parse(JSON.stringify(step)));
    $('#delStepBtn').onclick = async () => {
      await api('/api/edit', { method: 'POST', body: JSON.stringify({
        file: state.sel.file,
        path: [phaseKey(state.sel.phase), state.sel.phaseIndex, 'steps', state.sel.stepIndex],
        delete: true }) });
      await refreshSuiteModel(state.sel.file);
      state.sel.stepIndex = 0;
      renderEditor();
    };
    $('#addScenarioBtn').onclick = async () => {
      await api('/api/edit', { method: 'POST', body: JSON.stringify({
        file: state.sel.file, path: ['scenarios'],
        append: { name: 'New scenario', steps: [{ name: 'GET health',
          request: { method: 'GET', url: '{{baseUrl}}/health' }, expect: { status: 200 } }] } }) });
      await refreshSuiteModel(state.sel.file);
      log('Scenario added');
    };
  }
}

async function appendToScenario(stepObj) {
  await api('/api/edit', { method: 'POST', body: JSON.stringify({
    file: state.sel.file,
    path: [phaseKey(state.sel.phase), state.sel.phaseIndex, 'steps'],
    append: stepObj }) });
  await refreshSuiteModel(state.sel.file);
  renderEditor();
}

const STATUS_TEXT = {200:'OK',201:'Created',202:'Accepted',204:'No Content',301:'Moved Permanently',
  302:'Found',304:'Not Modified',400:'Bad Request',401:'Unauthorized',403:'Forbidden',404:'Not Found',
  405:'Method Not Allowed',409:'Conflict',422:'Unprocessable Entity',429:'Too Many Requests',
  500:'Internal Server Error',502:'Bad Gateway',503:'Service Unavailable'};

function fmtSize(bytes) {
  if (bytes < 1024) return bytes + ' B';
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(2) + ' KB';
  return (bytes / 1024 / 1024).toFixed(2) + ' MB';
}

function renderResponse(stepResult) {
  state.lastStep = stepResult;
  if (!stepResult) return;
  const resp = stepResult.response;
  const pill = $('#respStatus');
  if (resp) {
    pill.hidden = false;
    pill.textContent = `${resp.status} ${STATUS_TEXT[resp.status] || ''}`.trim();
    pill.className = resp.status < 300 ? 'ok' : (resp.status < 500 ? 'warn' : 'fail');
    pill.id = 'respStatus';
    const size = new Blob([resp.body || '']).size;
    $('#respMeta').textContent =
      `Time: ${stepResult.durationMs}ms · Size: ${fmtSize(size)}` +
      (stepResult.attempts > 1 ? ` · ${stepResult.attempts} attempts` : '');
  } else {
    pill.hidden = true;
    $('#respMeta').textContent = stepResult.error || '';
  }
  const assertions = stepResult.assertions || [];
  const chip = $('#respTestsChip');
  if (assertions.length) {
    const passed = assertions.filter(a => a.passed).length;
    chip.hidden = false;
    chip.textContent = `${passed === assertions.length ? '✓' : '✗'} Tests ${passed}/${assertions.length}`;
    chip.className = passed === assertions.length ? 'pass' : 'fail';
    chip.id = 'respTestsChip';
  } else {
    chip.hidden = true;
  }
  const box = $('#assertionsBox');
  box.innerHTML = assertions.map(a =>
    `<div class="assertion ${a.passed ? 'pass' : 'fail'}">${a.passed ? '✓' : '✗'} ${esc(a.description)}` +
    (a.passed ? '' : ` — expected ${esc(a.expected)}, actual ${esc(a.actual)}`) + '</div>').join('') +
    (stepResult.error ? `<div class="assertion fail">✗ ${esc(stepResult.error)}</div>` : '') ||
    '<p class="hint">No tests on this step.</p>';
  renderRespBody();
}

function highlightJSON(text) {
  const re = /(&quot;(?:\.|[^&])*?&quot;)(\s*:)?|\b(true|false)\b|\bnull\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g;
  return esc(text).replace(re, (m, str, colon, bool) => {
    if (str) return colon ? `<span class="json-key">${str}</span>${colon}` : `<span class="json-string">${str}</span>`;
    if (bool) return `<span class="json-bool">${m}</span>`;
    if (m === 'null') return `<span class="json-null">${m}</span>`;
    return `<span class="json-number">${m}</span>`;
  });
}

function renderRespBody() {
  const st = state.lastStep;
  const el = $('#respBody');
  $$('#respTabs button').forEach(b => b.classList.toggle('active', b.dataset.rtab === state.rtab));
  $('#respEmpty').hidden = !!st;
  $('#assertionsBox').hidden = !st || state.rtab !== 'tests';
  el.hidden = !st || state.rtab === 'tests';
  if (!st) { el.textContent = ''; return; }
  if (state.rtab === 'tests') {
    return;
  } else if (state.rtab === 'body') {
    const raw = st.response ? st.response.body : '';
    try { el.innerHTML = highlightJSON(JSON.stringify(JSON.parse(raw), null, 2)); }
    catch { el.textContent = raw || '(empty)'; }
  } else if (state.rtab === 'headers') {
    el.textContent = Object.entries(st.response?.headers || {}).map(([k, v]) => `${k}: ${v}`).join('\n') || '(none)';
  } else if (state.rtab === 'request') {
    const r = st.request || {};
    el.textContent = `${r.method || ''} ${r.url || ''}\n` +
      Object.entries(r.headers || {}).map(([k, v]) => `${k}: ${v}`).join('\n') +
      (r.body ? `\n\n${r.body}` : '');
  } else {
    el.textContent = JSON.stringify(st.extracted || {}, null, 2);
  }
}

async function runGate(opts, label) {
  log(`Running ${label} (env ${state.env || 'default'})…`);
  const sendBtn = $('#sendBtn');
  sendBtn.disabled = true;
  sendBtn.textContent = 'Sending…';
  $('#runSummary').textContent = 'Running…';
  $('#runSummary').className = '';
  try {
    const result = await api('/api/run', {
      method: 'POST',
      body: JSON.stringify({ env: state.env, parallel: 4, ...opts }),
    });
    state.lastRun = result;
    state.statusMap = buildStatusMap(result);
    const s = result.summary;
    $('#runSummary').textContent =
      `${result.passed ? '✓ PASSED' : '✗ FAILED'} ${s.passed} passed, ${s.failed} failed, ${s.skipped} skipped`;
    $('#runSummary').className = result.passed ? 'pass' : 'fail';
    log(`Gate ${result.passed ? 'PASSED' : 'FAILED'}: ${s.passed}/${s.steps} steps (seed ${result.seed})`);
    // show first failing step, else selected step result
    let shown = null;
    for (const suite of result.suites || []) {
      for (const sc of suite.scenarios || []) {
        for (const st of sc.steps || []) {
          if (!st.passed && !st.skipped && !shown) shown = st;
          if (state.sel && st.name === (currentStep()?.step?.name)) shown = shown || st;
        }
      }
    }
    if (!shown && result.suites?.[0]?.scenarios?.[0]?.steps?.[0]) {
      shown = result.suites[0].scenarios[0].steps[0];
    }
    renderResponse(shown);
    renderTree();
    return result;
  } catch (e) {
    $('#runSummary').textContent = 'Error: ' + e.message;
    $('#runSummary').className = 'fail';
    log('Run failed: ' + e.message);
  } finally {
    sendBtn.disabled = false;
    sendBtn.textContent = 'Send';
  }
}

function showView(view) {
  $$('.rail-btn[data-view]').forEach(b => b.classList.toggle('active', b.dataset.view === view));
  $('#editorView').hidden = view !== 'editor';
  $('#historyView').hidden = view !== 'history';
  $('#environmentsView').hidden = view !== 'environments';
  $('#settingsView').hidden = view !== 'settings';
  if (view === 'history') loadHistory();
  if (view === 'environments') loadEnvironments();
}

async function loadHistory() {
  const data = await api('/api/runs?limit=50');
  const list = $('#historyList');
  list.innerHTML = (data.runs || []).map(id =>
    `<div class="run-row" data-id="${esc(id)}">${esc(id)}</div>`).join('') || '<p class="hint">No runs yet.</p>';
  list.querySelectorAll('.run-row').forEach(el => el.onclick = async () => {
    const run = await api('/api/runs/' + el.dataset.id);
    $('#historyDetail').textContent =
      `${run.workspace} · env ${run.env} · ${run.passed ? 'PASSED' : 'FAILED'} · ` +
      `${run.summary.passed} passed, ${run.summary.failed} failed · seed ${run.seed}\n` +
      (run.suites || []).flatMap(s => s.scenarios.flatMap(sc => sc.steps
        .filter(st => !st.passed && !st.skipped)
        .map(st => `✗ ${s.name} / ${sc.name} / ${st.name}: ${st.error || (st.assertions || []).filter(a => !a.passed).map(a => a.description + ' expected ' + a.expected + ' actual ' + a.actual).join('; ')}`)))
        .join('\n');
  });
}

async function loadEnvironments() {
  const data = await api('/api/environments');
  const list = $('#envList');
  list.innerHTML = '';
  for (const [name, vars] of Object.entries(data.environments || {})) {
    const card = document.createElement('div');
    card.className = 'env-card';
    card.innerHTML = `<strong>${esc(name)}</strong>
      <textarea spellcheck="false">${esc(JSON.stringify(vars, null, 2))}</textarea>
      <div class="row"><button class="primary">Save ${esc(name)}</button></div>`;
    card.querySelector('button').onclick = async () => {
      try {
        const parsed = JSON.parse(card.querySelector('textarea').value);
        await api('/api/environments', { method: 'PUT', body: JSON.stringify({ name, variables: parsed }) });
        log(`Environment ${name} saved`);
        loadWorkspace();
      } catch (e) { log('Environment save failed: ' + e.message); }
    };
    list.appendChild(card);
  }
}

function openModal(title, html) {
  $('#modalTitle').textContent = title;
  $('#modalBody').innerHTML = html;
  $('#modal').hidden = false;
}
function closeModal() { $('#modal').hidden = true; }

function collapseAll() {
  for (const suite of state.ws?.suites || []) {
    state.collapsed.add(suiteKey(suite.file));
    const phaseCount = {};
    for (const sc of suite.scenarios) {
      const i = phaseCount[sc.phase] = (phaseCount[sc.phase] ?? -1) + 1;
      state.collapsed.add(scenKey(suite.file, sc.phase, i));
    }
  }
  persistCollapsed();
  renderTree();
}

const commands = [
  { name: 'Run gate (all suites)', run: () => runGate({}, 'gate') },
  { name: 'Run selected suite', run: () => state.sel && runGate({ suite: state.sel.file }, 'suite') },
  { name: 'Run selected scenario', run: () => { const c = currentStep(); if (c) runGate({ suite: state.sel.file, scenario: c.scenario.name }, 'scenario'); } },
  { name: 'Run selected step', run: () => { const c = currentStep(); if (c) runGate({ suite: state.sel.file, scenario: c.scenario.name, step: c.step.name }, 'step'); } },
  { name: 'Validate workspace', run: async () => { const v = await api('/api/validate', { method: 'POST', body: '{}' }); log(`Validate: ${v.valid ? 'OK' : 'FAILED'} (${v.suites} suites)`); (v.issues || []).forEach(i => log(`${i.file}: ${i.message}`)); } },
  { name: 'Toggle console', run: () => { $('#consolePane').hidden = !$('#consolePane').hidden; } },
  { name: 'Toggle theme', run: toggleTheme },
  { name: 'View YAML', run: toggleYAML },
  { name: 'Open workspace…', run: openWorkspace },
  { name: 'Expand all', run: () => { state.collapsed.clear(); persistCollapsed(); renderTree(); } },
  { name: 'Collapse all', run: collapseAll },
  { name: 'New suite', run: newSuite },
  { name: 'Import…', run: openImport },
  { name: 'Run history', run: () => showView('history') },
  { name: 'Environments', run: () => showView('environments') },
  { name: 'Settings', run: () => showView('settings') },
  { name: 'Reload workspace', run: loadWorkspace },
];

function toggleTheme() {
  const next = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
  document.documentElement.dataset.theme = next;
  state.settings.theme = next;
  api('/api/settings', { method: 'PUT', body: JSON.stringify(state.settings) }).catch(() => {});
}

async function toggleYAML() {
  const pane = $('#yamlPane');
  const show = pane.hidden;
  pane.hidden = !show;
  $('#tabBody').hidden = show;
  $('#editorTabs').hidden = show;
  $('#yamlBtn').classList.toggle('primary', show);
  if (show && state.sel) {
    const data = await api('/api/suites/' + state.sel.file);
    $('#yamlFile').textContent = state.sel.file;
    $('#yamlText').value = data.content;
  }
}

async function openWorkspace() {
  openModal('Open workspace', `
    <p class="hint">Folder containing firegate.yaml. FireGate remembers it and
    reopens it next time you launch the app.</p>
    <label class="row">Path <input id="owPath" style="flex:1" spellcheck="false"
      value="${esc(state.ws?.dir || '')}" placeholder="C:\\path\\to\\workspace"></label>
    <div class="row"><button id="owGo" class="primary">Open workspace</button></div>
    <pre id="owResult"></pre>`);
  $('#owGo').onclick = async () => {
    try {
      await api('/api/workspace/open', { method: 'POST',
        body: JSON.stringify({ path: $('#owPath').value.trim() }) });
      closeModal();
      state.suiteData = {}; state.sel = null; state.openTabs = [];
      state.lastRun = null; state.statusMap = new Map(); state.focusedKey = null;
      $('#runSummary').textContent = '';
      await loadWorkspace();
      const first = state.ws.suites && state.ws.suites[0];
      if (first) selectSuite(first.file);
      log('Opened workspace ' + state.ws.dir);
    } catch (e) { $('#owResult').textContent = 'Could not open: ' + e.message; }
  };
  $('#owPath').focus(); $('#owPath').select();
}

async function newSuite() {
  openModal('New suite', `
    <label class="row">Name <input id="nsName" style="flex:1" placeholder="Orders"></label>
    <div class="row"><button id="nsCreate" class="primary">Create suite</button></div>`);
  $('#nsCreate').onclick = async () => {
    try {
      const res = await api('/api/suites', { method: 'POST', body: JSON.stringify({ name: $('#nsName').value }) });
      closeModal();
      delete state.suiteData[res.file];
      await loadWorkspace();
      selectSuite(res.file);
    } catch (e) { log('Create suite failed: ' + e.message); }
  };
}

function openImport() {
  openModal('Import', `
    <label class="row">Kind
      <select id="impKind"><option>postman</option><option>openapi</option><option>curl</option></select>
    </label>
    <label class="row">Name (optional) <input id="impName" style="flex:1"></label>
    <textarea id="impContent" placeholder="Paste a Postman collection, OpenAPI document, or curl command…"></textarea>
    <div class="row"><button id="impGo" class="primary">Import into suites/</button></div>
    <pre id="impResult"></pre>`);
  $('#impGo').onclick = async () => {
    try {
      const res = await api('/api/import', { method: 'POST', body: JSON.stringify({
        kind: $('#impKind').value, content: $('#impContent').value, name: $('#impName').value }) });
      $('#impResult').textContent = 'Created: ' + res.files.map(f => f.path).join(', ') +
        (res.skipped?.length ? '\nSkipped:\n' + res.skipped.join('\n') : '');
      state.suiteData = {};
      await loadWorkspace();
    } catch (e) { $('#impResult').textContent = 'Import failed: ' + e.message; }
  };
}

function openPalette() {
  $('#palette').hidden = false;
  const input = $('#paletteInput');
  input.value = '';
  renderPalette('');
  input.focus();
}
function renderPalette(q) {
  const list = $('#paletteList');
  const items = commands.filter(c => c.name.toLowerCase().includes(q.toLowerCase()));
  list.innerHTML = items.map((c, i) =>
    `<div class="palette-item ${i === 0 ? 'sel' : ''}" data-i="${commands.indexOf(c)}">${esc(c.name)}</div>`).join('');
  list.querySelectorAll('.palette-item').forEach(el => el.onclick = () => {
    $('#palette').hidden = true;
    commands[Number(el.dataset.i)].run();
  });
}

async function init() {
  try {
    state.settings = await api('/api/settings');
  } catch { state.settings = {}; }
  if (state.settings.theme) document.documentElement.dataset.theme = state.settings.theme;
  if (state.settings.fontSize) document.documentElement.style.fontSize = state.settings.fontSize + 'px';
  $('#setTheme').value = state.settings.theme || 'light';
  $('#setFont').value = state.settings.fontSize || 13;
  $('#setEnv').value = state.settings.defaultEnv || '';

  $$('.rail-btn[data-view]').forEach(b => b.onclick = () => showView(b.dataset.view));
  $('#themeBtn').onclick = toggleTheme;
  $('#treeSearch').oninput = renderTree;
  $('#treeSearch').onkeydown = e => {
    if (e.key === 'Escape') { e.target.value = ''; renderTree(); }
    if (e.key === 'ArrowDown') { e.preventDefault(); $('#tree').focus(); treeKeydown(e); }
  };
  $('#tree').onkeydown = treeKeydown;
  $('#expandAllBtn').onclick = () => { state.collapsed.clear(); persistCollapsed(); renderTree(); };
  $('#collapseAllBtn').onclick = collapseAll;
  $('#wsSwitcher').onclick = openWorkspace;
  $('#yamlCloseBtn').onclick = toggleYAML;
  document.addEventListener('click', e => { if (!e.target.closest('#ctxMenu')) closeCtxMenu(); });
  document.addEventListener('contextmenu', e => { if (!e.target.closest('#tree')) closeCtxMenu(); });
  $('#refreshBtn').onclick = () => { state.suiteData = {}; loadWorkspace(); };
  $('#newSuiteBtn').onclick = newSuite;
  $('#importBtn').onclick = openImport;
  $('#envSelect').onchange = e => { state.env = e.target.value; log('Environment: ' + state.env); };
  $('#runAllBtn').onclick = () => runGate({}, 'gate');
  $('#runGateBtn2').onclick = () => { $('#runMenu').hidden = true; runGate({}, 'gate'); };
  $('#runMenuBtn').onclick = e => { e.stopPropagation(); $('#runMenu').hidden = !$('#runMenu').hidden; };
  document.addEventListener('click', e => {
    if (!e.target.closest('.run-menu-wrap')) $('#runMenu').hidden = true;
  });
  $('#respTestsChip').onclick = () => { state.rtab = 'tests'; renderRespBody(); };
  const splitter = $('#splitter');
  splitter.onmousedown = e => {
    e.preventDefault();
    const pane = $('#responsePane');
    const startY = e.clientY;
    const startH = pane.getBoundingClientRect().height;
    const move = ev => {
      const h = Math.max(110, Math.min(innerHeight - 320, startH + startY - ev.clientY));
      pane.style.height = h + 'px';
    };
    const up = () => {
      document.removeEventListener('mousemove', move);
      document.removeEventListener('mouseup', up);
    };
    document.addEventListener('mousemove', move);
    document.addEventListener('mouseup', up);
  };
  $('#runSuiteBtn').onclick = () => { $('#runMenu').hidden = true;
    const file = state.sel?.file || state.context?.file;
    if (file) runGate({ suite: file }, 'suite');
  };
  $('#runScenarioBtn').onclick = () => { $('#runMenu').hidden = true; const c = currentStep(); if (c) runGate({ suite: state.sel.file, scenario: c.scenario.name }, 'scenario'); };
  const runStep = () => { const c = currentStep(); if (c) runGate({ suite: state.sel.file, scenario: c.scenario.name, step: c.step.name }, 'step'); };
  $('#runStepBtn').onclick = () => { $('#runMenu').hidden = true; runStep(); };
  $('#sendBtn').onclick = runStep;
  $('#methodSelect').onchange = e => {
    e.target.className = e.target.value;
    edit(['request', 'method'], e.target.value);
  };
  $('#urlInput').onchange = e => edit(['request', 'url'], e.target.value);
  $$('#editorTabs button').forEach(b => b.onclick = () => { state.tab = b.dataset.tab; renderEditor(); });
  $$('#respTabs button').forEach(b => b.onclick = () => { state.rtab = b.dataset.rtab; renderRespBody(); });
  $('#consoleBtn').onclick = () => { $('#consolePane').hidden = !$('#consolePane').hidden; };
  $('#consoleClear').onclick = () => { $('#consoleLog').textContent = ''; };
  $('#yamlBtn').onclick = toggleYAML;
  $('#yamlSaveBtn').onclick = async () => {
    try {
      const res = await api('/api/suites/' + state.sel.file, {
        method: 'PUT', body: JSON.stringify({ content: $('#yamlText').value }) });
      log(`Saved ${state.sel.file} (valid: ${res.valid})`);
      delete state.suiteData[state.sel.file];
      await ensureSuite(state.sel.file);
      await loadWorkspace();
      renderEditor();
    } catch (e) { log('YAML save failed: ' + e.message); }
  };
  $('#snippetBtn').onclick = async () => {
    const cur = currentStep();
    if (!cur) return;
    openModal('Code snippet', `
      <label class="row">Language
        <select id="snLang"><option>curl</option><option>httpie</option><option>fetch</option><option>go</option><option>csharp</option></select>
      </label><pre id="snCode"></pre>`);
    const render = async () => {
      const res = await api('/api/snippet', { method: 'POST', body: JSON.stringify({
        language: $('#snLang').value, method: cur.step.request.method,
        url: cur.step.request.url, headers: cur.step.request.headers || {},
        body: cur.step.request.body ? JSON.stringify(cur.step.request.body) : (cur.step.request.bodyRaw || '') }) });
      $('#snCode').textContent = res.code;
    };
    $('#snLang').onchange = render;
    render();
  };
  $('#addEnvBtn').onclick = async () => {
    const name = $('#newEnvName').value.trim();
    if (!name) return;
    await api('/api/environments', { method: 'PUT', body: JSON.stringify({
      name, variables: { baseUrl: 'https://example.com' } }) });
    loadEnvironments();
    loadWorkspace();
  };
  $('#saveSettingsBtn').onclick = async () => {
    state.settings = {
      theme: $('#setTheme').value,
      fontSize: Number($('#setFont').value) || 13,
      defaultEnv: $('#setEnv').value,
    };
    await api('/api/settings', { method: 'PUT', body: JSON.stringify(state.settings) });
    document.documentElement.dataset.theme = state.settings.theme;
    document.documentElement.style.fontSize = state.settings.fontSize + 'px';
    log('Settings saved');
  };
  $('#modalClose').onclick = closeModal;
  $('#modal').onclick = e => { if (e.target.id === 'modal') closeModal(); };
  $('#paletteBtn').onclick = openPalette;
  $('#paletteInput').oninput = e => renderPalette(e.target.value);
  $('#paletteInput').onkeydown = e => {
    if (e.key === 'Enter') {
      const sel = $('#paletteList .palette-item.sel');
      if (sel) { $('#palette').hidden = true; commands[Number(sel.dataset.i)].run(); }
    } else if (e.key === 'Escape') $('#palette').hidden = true;
  };
  document.addEventListener('keydown', e => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); openPalette(); }
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); runStep(); }
    if (e.key === 'Escape') { closeModal(); $('#palette').hidden = true; }
  });

  await loadWorkspace();
  // open first step
  const first = state.ws.suites && state.ws.suites[0];
  if (first) selectSuite(first.file);
}

init().catch(e => { document.body.innerHTML = '<pre style="padding:24px">FireGate UI failed to load: ' + esc(e.message) + '</pre>'; });
