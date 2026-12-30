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
};

function log(msg) {
  const el = $('#consoleLog');
  el.textContent += `[${new Date().toLocaleTimeString()}] ${msg}\n`;
  el.scrollTop = el.scrollHeight;
}

async function loadWorkspace() {
  state.ws = await api('/api/workspace');
  $('#wsName').textContent = state.ws.name || 'Workspace';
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

function stepStatus(suiteName, scenarioName, stepName) {
  if (!state.lastRun) return '';
  for (const s of state.lastRun.suites || []) {
    if (s.name !== suiteName) continue;
    for (const sc of s.scenarios || []) {
      if (sc.name !== scenarioName) continue;
      for (const st of sc.steps || []) {
        if (st.name === stepName) return st.skipped ? 'skip' : (st.passed ? 'pass' : 'fail');
      }
    }
  }
  return '';
}

function renderTree() {
  const q = $('#treeSearch').value.toLowerCase();
  const tree = $('#tree');
  tree.innerHTML = '';
  for (const suite of state.ws.suites || []) {
    const suiteEl = document.createElement('div');
    suiteEl.className = 'suite';
    const nameEl = document.createElement('div');
    nameEl.className = 'suite-name';
    nameEl.innerHTML = `<span>▸</span><span>${esc(suite.name)}</span>`;
    nameEl.title = suite.file;
    nameEl.onclick = () => selectSuite(suite.file);
    suiteEl.appendChild(nameEl);
    let visible = !q || suite.name.toLowerCase().includes(q);
    const phaseCount = {};
    suite.scenarios.forEach((sc, flatIdx) => {
      const phaseIndex = phaseCount[sc.phase] = (phaseCount[sc.phase] ?? -1) + 1;
      const scVisible = !q || sc.name.toLowerCase().includes(q) || suite.name.toLowerCase().includes(q);
      const scEl = document.createElement('div');
      scEl.className = 'scenario';
      scEl.innerHTML = `<div class="scenario-name"><span>${esc(sc.name)}</span>${sc.phase !== 'scenario' ? `<span class="phase">${esc(sc.phase)}</span>` : ''}</div>`;
      let anyStep = false;
      sc.steps.forEach((st, stepIndex) => {
        if (q && !scVisible && !st.name.toLowerCase().includes(q)) return;
        anyStep = true;
        const stEl = document.createElement('div');
        stEl.className = 'step';
        const status = stepStatus(suite.name, sc.name, st.name);
        stEl.innerHTML = `<span class="method ${esc(st.method)}">${esc(st.method)}</span><span>${esc(st.name)}</span>` +
          (status ? `<span class="lozenge ${status}">${status.toUpperCase()}</span>` : '');
        if (state.sel && state.sel.file === suite.file && state.sel.phase === sc.phase &&
            state.sel.phaseIndex === phaseIndex && state.sel.stepIndex === stepIndex) {
          stEl.classList.add('selected');
        }
        stEl.onclick = () => selectStep(suite.file, sc.phase, phaseIndex, stepIndex, sc.name, st.name);
        scEl.appendChild(stEl);
      });
      if (scVisible || anyStep) { suiteEl.appendChild(scEl); visible = true; }
    });
    if (visible) tree.appendChild(suiteEl);
  }
}

async function ensureSuite(file) {
  if (!state.suiteData[file]) {
    state.suiteData[file] = await api('/api/suites/' + file);
  }
  return state.suiteData[file];
}

async function selectSuite(file) {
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
  await ensureSuite(file);
  state.sel = { file, phase, phaseIndex, stepIndex };
  const tabId = `${file}|${phase}|${phaseIndex}|${stepIndex}`;
  if (!state.openTabs.find(t => t.id === tabId)) {
    state.openTabs.push({ id: tabId, file, phase, phaseIndex, stepIndex, label: stepName });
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
    el.innerHTML = `${esc(t.label)}<span class="x">✕</span>`;
    el.onclick = e => {
      if (e.target.classList.contains('x')) {
        state.openTabs = state.openTabs.filter(x => x.id !== t.id);
        renderTabs();
      } else {
        selectStep(t.file, t.phase, t.phaseIndex, t.stepIndex, '', t.label);
      }
    };
    bar.appendChild(el);
  }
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
  $('#methodSelect').value = step.request.method || 'GET';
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
      <label class="row">Body kind
        <select id="bodyKind">
          ${['none','json','form','raw'].map(k => `<option ${kind === k ? 'selected' : ''}>${k}</option>`).join('')}
        </select>
      </label><div id="bodyEditor"></div>`;
    const ed = $('#bodyEditor');
    const renderBody = () => {
      const k = $('#bodyKind').value;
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
    $('#bodyKind').onchange = renderBody;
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

function renderResponse(stepResult) {
  state.lastStep = stepResult;
  if (!stepResult) return;
  const resp = stepResult.response;
  $('#respMeta').textContent = resp
    ? `${resp.status} · ${stepResult.durationMs}ms${stepResult.attempts > 1 ? ` · ${stepResult.attempts} attempts` : ''}`
    : (stepResult.error || '');
  const box = $('#assertionsBox');
  box.innerHTML = (stepResult.assertions || []).map(a =>
    `<div class="assertion ${a.passed ? 'pass' : 'fail'}">${a.passed ? '✓' : '✗'} ${esc(a.description)}` +
    (a.passed ? '' : ` — expected ${esc(a.expected)}, actual ${esc(a.actual)}`) + '</div>').join('') +
    (stepResult.error ? `<div class="assertion fail">✗ ${esc(stepResult.error)}</div>` : '');
  renderRespBody();
}

function renderRespBody() {
  const st = state.lastStep;
  const el = $('#respBody');
  $$('#respTabs button').forEach(b => b.classList.toggle('active', b.dataset.rtab === state.rtab));
  if (!st) { el.textContent = 'Run a step to see the response.'; return; }
  if (state.rtab === 'body') {
    const raw = st.response ? st.response.body : '';
    try { el.textContent = JSON.stringify(JSON.parse(raw), null, 2); }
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
  $('#runSummary').textContent = 'Running…';
  $('#runSummary').className = '';
  try {
    const result = await api('/api/run', {
      method: 'POST',
      body: JSON.stringify({ env: state.env, parallel: 4, ...opts }),
    });
    state.lastRun = result;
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

const commands = [
  { name: 'Run gate (all suites)', run: () => runGate({}, 'gate') },
  { name: 'Run selected suite', run: () => state.sel && runGate({ suite: state.sel.file }, 'suite') },
  { name: 'Run selected scenario', run: () => { const c = currentStep(); if (c) runGate({ suite: state.sel.file, scenario: c.scenario.name }, 'scenario'); } },
  { name: 'Run selected step', run: () => { const c = currentStep(); if (c) runGate({ suite: state.sel.file, scenario: c.scenario.name, step: c.step.name }, 'step'); } },
  { name: 'Validate workspace', run: async () => { const v = await api('/api/validate', { method: 'POST', body: '{}' }); log(`Validate: ${v.valid ? 'OK' : 'FAILED'} (${v.suites} suites)`); (v.issues || []).forEach(i => log(`${i.file}: ${i.message}`)); } },
  { name: 'Toggle console', run: () => { $('#consolePane').hidden = !$('#consolePane').hidden; } },
  { name: 'Toggle theme', run: toggleTheme },
  { name: 'View YAML', run: toggleYAML },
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
  if (show && state.sel) {
    const data = await api('/api/suites/' + state.sel.file);
    $('#yamlFile').textContent = state.sel.file;
    $('#yamlText').value = data.content;
  }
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
  $('#refreshBtn').onclick = () => { state.suiteData = {}; loadWorkspace(); };
  $('#newSuiteBtn').onclick = newSuite;
  $('#importBtn').onclick = openImport;
  $('#envSelect').onchange = e => { state.env = e.target.value; log('Environment: ' + state.env); };
  $('#runAllBtn').onclick = () => runGate({}, 'gate');
  $('#runSuiteBtn').onclick = () => state.sel && runGate({ suite: state.sel.file }, 'suite');
  $('#runScenarioBtn').onclick = () => { const c = currentStep(); if (c) runGate({ suite: state.sel.file, scenario: c.scenario.name }, 'scenario'); };
  const runStep = () => { const c = currentStep(); if (c) runGate({ suite: state.sel.file, scenario: c.scenario.name, step: c.step.name }, 'step'); };
  $('#runStepBtn').onclick = runStep;
  $('#sendBtn').onclick = runStep;
  $('#methodSelect').onchange = e => edit(['request', 'method'], e.target.value);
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
