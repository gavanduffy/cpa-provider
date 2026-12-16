import { RealtimeVoice, MicRecorder, gatherICE, pcmWav } from './realtime.mjs';

const $ = (id) => document.getElementById(id);

const state = {
  mgmtKey: '',
  proxyKey: '',
  mgmtConnected: false,
  proxyConnected: false,
  voiceRouteDetected: false,
  providers: [],
  accounts: [],
  config: null,
  proxyModels: [],
  recordedBlob: null,
  recording: false,
  recorder: null,
  objectURLs: new Set(),
  voiceSession: null,
  voicePeer: null,
  voiceMic: null,
  voiceChannel: null,
  voiceCallPath: '',
  voiceWatchdog: null,
  voiceController: null,
  voiceOp: 0,
  voiceTranscriptLines: [],
  proxyMediaController: null,
};

const GROK_VOICES = ['eve', 'ara', 'rex', 'sal', 'leo', 'luna', 'orion', 'iris', 'aurora', 'celeste', 'lumen'];

function setNotice(text, tone = '') {
  const el = $('globalNotice');
  el.textContent = text;
  el.className = 'notice' + (tone ? ' ' + tone : '');
}

function logDiag(payload) {
  try {
    $('diagnosticsLog').textContent = JSON.stringify(
      payload,
      (k, v) => (typeof v === 'string' && ['b64_json', 'data'].includes(k) && v.length > 400 ? `[${v.length} chars omitted]` : v),
      2
    ).slice(0, 24000);
  } catch {
    $('diagnosticsLog').textContent = String(payload);
  }
}

function trackURL(blob) {
  const url = URL.createObjectURL(blob);
  state.objectURLs.add(url);
  return url;
}

function clearURLs() {
  for (const u of state.objectURLs) URL.revokeObjectURL(u);
  state.objectURLs.clear();
}

function parseEndpointsText(text) {
  const out = {};
  for (const rawLine of String(text || '').split('\n')) {
    const line = rawLine.trim();
    if (!line || line.startsWith('#')) continue;
    const idx = line.indexOf('=');
    if (idx <= 0) continue;
    const k = line.slice(0, idx).trim();
    const v = line.slice(idx + 1).trim();
    if (k && v) out[k] = v;
  }
  return out;
}

function formatEndpointsText(obj) {
  if (!obj || typeof obj !== 'object') return '';
  return Object.entries(obj)
    .filter(([k, v]) => k && v)
    .map(([k, v]) => `${k}=${v}`)
    .join('\n');
}

function providerById(id) {
  return state.providers.find((p) => p.id === id) || null;
}

// ---------------------------------------------------------------------------
// API Helpers
// ---------------------------------------------------------------------------

async function mgmtFetch(path, options = {}) {
  if (!state.mgmtKey) throw new Error('Connect with your Management Key first.');
  const headers = new Headers(options.headers);
  headers.set('Authorization', `Bearer ${state.mgmtKey}`);
  const resp = await fetch(`/v0/management${path}`, { ...options, headers });
  if (!resp.ok) {
    const text = await resp.text();
    let msg = text;
    try {
      const parsed = JSON.parse(text);
      msg = parsed.error?.message || parsed.error || parsed.message || text;
    } catch {}
    throw new Error(`HTTP ${resp.status}: ${String(msg).slice(0, 600)}`);
  }
  return resp;
}

async function mgmtJSON(path, body) {
  const opts = body === undefined ? {} : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
  const resp = await mgmtFetch(path, opts);
  return resp.json();
}

async function proxyFetch(path, options = {}) {
  if (!state.proxyKey) throw new Error('Connect with a Proxy Client Key first.');
  const headers = new Headers(options.headers);
  headers.set('Authorization', `Bearer ${state.proxyKey}`);
  const resp = await fetch(path, { ...options, headers });
  if (!resp.ok) {
    const text = await resp.text();
    let msg = text;
    try {
      const parsed = JSON.parse(text);
      msg = parsed.error?.message || parsed.error || parsed.message || text;
    } catch {}
    throw new Error(`HTTP ${resp.status}: ${String(msg).slice(0, 600)}`);
  }
  return resp;
}

// ---------------------------------------------------------------------------
// Navigation
// ---------------------------------------------------------------------------

function switchTab(name) {
  for (const btn of document.querySelectorAll('.tab')) {
    const active = btn.dataset.tab === name;
    btn.classList.toggle('active', active);
    btn.setAttribute('aria-selected', String(active));
  }
  for (const panel of document.querySelectorAll('.panel')) {
    panel.hidden = panel.id !== `tab-${name}`;
  }
}

for (const btn of document.querySelectorAll('.tab')) {
  btn.addEventListener('click', () => switchTab(btn.dataset.tab));
}

// ---------------------------------------------------------------------------
// Connection
// ---------------------------------------------------------------------------

async function connectAll(ev) {
  ev?.preventDefault();
  const mgmtInput = $('mgmtKey').value.trim();
  const proxyInput = $('proxyKey').value.trim();
  if (mgmtInput) state.mgmtKey = mgmtInput;
  if (proxyInput) state.proxyKey = proxyInput;

  if (!state.mgmtKey && !state.proxyKey) {
    setNotice('Enter a Management Key and/or a Proxy Client Key to connect.', 'error');
    return;
  }
  $('connectBtn').disabled = true;
  const messages = [];
  let hasError = false;

  if (state.mgmtKey) {
    try {
      const [provData, accData, cfgData] = await Promise.all([
        mgmtJSON('/plugins/openextra/providers'),
        mgmtJSON('/plugins/openextra/accounts'),
        mgmtJSON('/plugins/openextra/config'),
      ]);
      state.mgmtConnected = true;
      state.providers = provData.providers || [];
      state.accounts = accData.accounts || [];
      state.config = cfgData.config || null;
      if (provData.version) $('versionPill').textContent = `v${provData.version}`;
      $('mgmtKey').value = '';
      $('mgmtKey').placeholder = 'Connected (held in memory)';
      $('mgmtBadge').textContent = `Management: Connected (${state.accounts.length} accounts)`;
      $('mgmtBadge').className = 'pill ok';
      renderProviders();
      populateAdaptorSelects();
      renderAccounts();
      populateConfigForm(cfgData);
      populateMediaTargets();
      messages.push(`Management connected (${state.providers.length} providers, ${state.accounts.length} accounts)`);
    } catch (err) {
      state.mgmtConnected = false;
      state.mgmtKey = '';
      $('mgmtBadge').textContent = 'Management: Failed';
      $('mgmtBadge').className = 'pill err';
      messages.push(`Management: ${err.message}`);
      hasError = true;
    }
  }

  if (state.proxyKey) {
    try {
      const resp = await proxyFetch('/v1/models');
      const data = await resp.json();
      state.proxyModels = Array.isArray(data.data) ? data.data : [];
      state.proxyConnected = true;
      let voiceRoute = false;
      try {
        const probe = await fetch('/v1/realtime', { headers: { Authorization: `Bearer ${state.proxyKey}` } });
        if (probe.status === 426) {
          const d = await probe.json();
          voiceRoute = d.error?.code === 'websocket_upgrade_required';
        }
      } catch {}
      state.voiceRouteDetected = voiceRoute;
      $('proxyKey').value = '';
      $('proxyKey').placeholder = 'Connected (held in memory)';
      $('proxyBadge').textContent = `Proxy: ${state.proxyModels.length} models${voiceRoute ? ' + Voice' : ''}`;
      $('proxyBadge').className = 'pill ok';
      $('proxyModelsCount').textContent = `${state.proxyModels.length} proxy models`;
      $('voiceRouteBadge').textContent = voiceRoute ? 'Realtime /v1/realtime detected' : 'Proxy connected';
      $('voiceRouteBadge').className = voiceRoute ? 'pill ok' : 'pill accent';
      populateMediaTargets();
      messages.push(`Proxy connected (${state.proxyModels.length} models${voiceRoute ? ', Codex voice route active' : ''})`);
    } catch (err) {
      state.proxyConnected = false;
      state.proxyKey = '';
      $('proxyBadge').textContent = 'Proxy: Failed';
      $('proxyBadge').className = 'pill err';
      messages.push(`Proxy: ${err.message}`);
      hasError = true;
    }
  }

  $('connectBtn').disabled = false;
  setNotice(messages.join(' · '), hasError ? 'error' : 'success');
}

async function disconnectAll() {
  await stopVoiceSession();
  state.mgmtKey = '';
  state.proxyKey = '';
  state.mgmtConnected = false;
  state.proxyConnected = false;
  state.accounts = [];
  state.proxyModels = [];
  $('mgmtKey').value = '';
  $('mgmtKey').placeholder = 'CLIProxyAPI management secret key';
  $('proxyKey').value = '';
  $('proxyKey').placeholder = 'Client API key from API Keys tab';
  $('mgmtBadge').textContent = 'Management: Disconnected';
  $('mgmtBadge').className = 'pill';
  $('proxyBadge').textContent = 'Proxy: Disconnected';
  $('proxyBadge').className = 'pill';
  $('accountCountBadge').textContent = '0';
  renderAccounts();
  populateMediaTargets();
  setNotice('Disconnected. All keys cleared from page memory.');
}

// ---------------------------------------------------------------------------
// Tab 1: Providers Catalog
// ---------------------------------------------------------------------------

function renderProviders() {
  const grid = $('providerGrid');
  const stats = $('providerStats');
  grid.replaceChildren();
  stats.replaceChildren();

  if (!state.providers.length) {
    const p = document.createElement('p');
    p.className = 'muted';
    p.textContent = 'Connect with your Management Key to load all 16 OpenExtra TTS/STT provider presets.';
    grid.append(p);
    return;
  }

  const totalTTS = state.providers.reduce((n, p) => n + (p.tts_models?.length || 0), 0);
  const totalSTT = state.providers.reduce((n, p) => n + (p.stt_models?.length || 0), 0);
  for (const [label, val] of [
    ['Providers', state.providers.length],
    ['Pre-seeded TTS Models', totalTTS],
    ['Pre-seeded STT Models', totalSTT],
    ['Configured Accounts', state.accounts.length],
  ]) {
    const chip = document.createElement('div');
    chip.className = 'stat-chip';
    const strong = document.createElement('strong');
    strong.textContent = String(val);
    chip.append(strong, document.createTextNode(label));
    stats.append(chip);
  }

  const q = $('providerSearch').value.trim().toLowerCase();
  const cat = $('providerFilter').value;

  const filtered = state.providers.filter((p) => {
    if (cat !== 'all' && p.category !== cat) return false;
    if (!q) return true;
    const hay = [
      p.id,
      p.display_name,
      p.notes || '',
      ...(p.tts_models || []).map((m) => `${m.id} ${m.name}`),
      ...(p.stt_models || []).map((m) => `${m.id} ${m.name}`),
    ]
      .join(' ')
      .toLowerCase();
    return hay.includes(q);
  });

  for (const p of filtered) {
    const card = document.createElement('article');
    card.className = 'provider-card';

    const top = document.createElement('div');
    top.className = 'provider-top';
    const title = document.createElement('h3');
    title.textContent = p.display_name;
    const idPill = document.createElement('span');
    idPill.className = 'pill accent';
    idPill.textContent = p.id;
    top.append(title, idPill);

    const badges = document.createElement('div');
    badges.className = 'badge-row';
    if (p.capabilities?.tts) badges.append(makePill(`TTS (${p.tts_models?.length || 0})`, 'ok'));
    if (p.capabilities?.stt) badges.append(makePill(`STT (${p.stt_models?.length || 0})`, 'accent'));
    if (p.capabilities?.chat) badges.append(makePill('Chat'));
    if (p.capabilities?.images) badges.append(makePill('Images'));
    if (p.allow_empty_api_key) badges.append(makePill('No Key Needed', 'warn'));

    const note = document.createElement('p');
    note.className = 'sub';
    note.textContent = p.notes || '';

    const chips = document.createElement('div');
    chips.className = 'model-chips';
    const previewModels = [...(p.tts_models || []).slice(0, 3), ...(p.stt_models || []).slice(0, 2)];
    for (const m of previewModels) {
      const c = document.createElement('span');
      c.className = 'model-chip';
      c.textContent = m.id;
      chips.append(c);
    }

    const foot = document.createElement('div');
    foot.className = 'provider-foot';
    const configuredCount = state.accounts.filter((a) => a.api_type === p.id).length;
    const status = document.createElement('span');
    status.className = 'muted';
    status.textContent = configuredCount ? `${configuredCount} account(s) active` : p.default_base_url;
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'btn small primary';
    btn.textContent = configuredCount ? 'Add / Configure →' : 'Quick Setup →';
    btn.addEventListener('click', () => openQuickSetup(p.id));
    foot.append(status, btn);

    card.append(top, badges, note, chips, foot);
    grid.append(card);
  }
}

function makePill(text, cls = '') {
  const s = document.createElement('span');
  s.className = 'pill' + (cls ? ' ' + cls : '');
  s.textContent = text;
  return s;
}

function openQuickSetup(apiType) {
  resetAccountForm();
  $('accType').value = apiType;
  applyProviderPresetToAccountForm(apiType);
  switchTab('accounts');
  $('accKey').focus();
}

// ---------------------------------------------------------------------------
// Tab 2: Accounts & Adaptation
// ---------------------------------------------------------------------------

function populateAdaptorSelects() {
  for (const selectId of ['accType', 'cfgApiType']) {
    const sel = $(selectId);
    const prev = sel.value;
    sel.replaceChildren();
    for (const p of state.providers) {
      const opt = document.createElement('option');
      opt.value = p.id;
      opt.textContent = `${p.display_name} (${p.id})`;
      sel.append(opt);
    }
    if (prev && state.providers.some((p) => p.id === prev)) sel.value = prev;
  }
  if ($('accType').value) applyProviderPresetToAccountForm($('accType').value);
}

function applyProviderPresetToAccountForm(apiType, preserveExisting = false) {
  const p = providerById(apiType);
  if (!p) return;
  $('accKeyHint').textContent = `(${p.auth_hint || p.auth_header})`;
  if (!preserveExisting || !$('accBaseURL').value.trim()) $('accBaseURL').value = p.default_base_url || '';
  if (!preserveExisting || !$('accSpeechModel').value.trim()) $('accSpeechModel').value = p.default_tts_model || '';
  if (!preserveExisting || !$('accSTTModel').value.trim()) $('accSTTModel').value = p.default_stt_model || '';
  if (!preserveExisting || !$('accDefaultVoice').value.trim()) $('accDefaultVoice').value = p.default_voice || '';
  if (!preserveExisting && !$('accLabel').value.trim()) $('accLabel').value = `${p.id}-default`;

  fillDatalist('accTtsModelsList', (p.tts_models || []).map((m) => [m.id, m.name]));
  fillDatalist('accSttModelsList', (p.stt_models || []).map((m) => [m.id, m.name]));
  fillDatalist('accVoicesList', (p.voices || []).map((v) => [v.id, v.name]));
}

function fillDatalist(id, pairs) {
  const dl = $(id);
  dl.replaceChildren();
  for (const [val, label] of pairs) {
    if (!val) continue;
    const opt = document.createElement('option');
    opt.value = val;
    if (label && label !== val) opt.label = label;
    dl.append(opt);
  }
}

function resetAccountForm() {
  $('accountFormTitle').textContent = 'Add Provider Account';
  $('accFileName').value = '';
  $('accLabel').value = '';
  $('accKey').value = '';
  $('accBaseURL').value = '';
  $('accSpeechModel').value = '';
  $('accSTTModel').value = '';
  $('accDefaultVoice').value = '';
  $('accOrg').value = '';
  $('accProject').value = '';
  $('accEndpoints').value = '';
  $('accountFormStatus').textContent = '';
  if ($('accType').value) applyProviderPresetToAccountForm($('accType').value);
}

function editAccount(acc) {
  $('accountFormTitle').textContent = `Edit Account: ${acc.label}`;
  $('accFileName').value = acc.file_name || '';
  $('accType').value = acc.api_type || 'openai';
  applyProviderPresetToAccountForm($('accType').value, true);
  $('accLabel').value = acc.label || '';
  $('accKey').value = '';
  $('accBaseURL').value = acc.base_url || '';
  $('accSpeechModel').value = acc.speech_model || '';
  $('accSTTModel').value = acc.stt_model || '';
  $('accDefaultVoice').value = acc.default_voice || '';
  $('accOrg').value = acc.organization || '';
  $('accProject').value = acc.project || '';
  $('accEndpoints').value = formatEndpointsText(acc.endpoints);
  $('accountFormStatus').textContent = `Editing ${acc.file_name} (leave API Key blank to keep existing key)`;
}

function renderAccounts() {
  const list = $('accountsList');
  list.replaceChildren();
  $('accountCountBadge').textContent = String(state.accounts.length);
  if (!state.mgmtConnected) {
    const p = document.createElement('p');
    p.className = 'muted';
    p.textContent = 'Connect with your Management Key to list and edit OpenExtra accounts.';
    list.append(p);
    return;
  }
  if (!state.accounts.length) {
    const p = document.createElement('p');
    p.className = 'muted';
    p.textContent = 'No OpenExtra accounts configured yet. Use Quick Setup or the form on the right to add one.';
    list.append(p);
    return;
  }
  for (const acc of state.accounts) {
    const card = document.createElement('div');
    card.className = 'account-card';

    const head = document.createElement('div');
    head.className = 'account-head';
    const title = document.createElement('strong');
    title.textContent = acc.label || acc.file_name;
    const pills = document.createElement('div');
    pills.className = 'badge-row';
    pills.append(makePill(acc.api_type || 'openai', 'accent'));
    if (acc.disabled) pills.append(makePill('Disabled', 'err'));
    else if (acc.unavailable) pills.append(makePill('Unavailable', 'warn'));
    else pills.append(makePill('Active', 'ok'));
    head.append(title, pills);

    const meta = document.createElement('div');
    meta.className = 'account-meta';
    const parts = [acc.base_url, `key: ${acc.api_key_masked || 'set'}`];
    if (acc.speech_model) parts.push(`tts: ${acc.speech_model}`);
    if (acc.stt_model) parts.push(`stt: ${acc.stt_model}`);
    if (acc.default_voice) parts.push(`voice: ${acc.default_voice}`);
    meta.textContent = parts.join('  ·  ');

    const actions = document.createElement('div');
    actions.className = 'actions-row';

    const editBtn = document.createElement('button');
    editBtn.type = 'button';
    editBtn.className = 'btn small';
    editBtn.textContent = 'Edit';
    editBtn.addEventListener('click', () => editAccount(acc));

    const testBtn = document.createElement('button');
    testBtn.type = 'button';
    testBtn.className = 'btn small';
    testBtn.textContent = 'Test';
    testBtn.addEventListener('click', () => runConnectionTest({ credential: acc.file_name || acc.label }, testBtn));

    const ttsBtn = document.createElement('button');
    ttsBtn.type = 'button';
    ttsBtn.className = 'btn small';
    ttsBtn.textContent = 'Use in TTS →';
    ttsBtn.addEventListener('click', () => {
      $('ttsTarget').value = `openextra:${acc.file_name || acc.label}`;
      onTTSTargetChange();
      switchTab('tts');
    });

    const sttBtn = document.createElement('button');
    sttBtn.type = 'button';
    sttBtn.className = 'btn small';
    sttBtn.textContent = 'Use in STT →';
    sttBtn.addEventListener('click', () => {
      $('sttTarget').value = acc.file_name || acc.label;
      onSTTTargetChange();
      switchTab('stt');
    });

    actions.append(editBtn, testBtn, ttsBtn, sttBtn);
    card.append(head, meta, actions);
    list.append(card);
  }
}

async function saveAccount(ev) {
  ev.preventDefault();
  $('accountFormStatus').textContent = 'Saving...';
  $('saveAccountBtn').disabled = true;
  try {
    const payload = {
      file_name: $('accFileName').value.trim(),
      api_type: $('accType').value,
      api_key: $('accKey').value.trim(),
      base_url: $('accBaseURL').value.trim(),
      label: $('accLabel').value.trim(),
      speech_model: $('accSpeechModel').value.trim(),
      stt_model: $('accSTTModel').value.trim(),
      default_voice: $('accDefaultVoice').value.trim(),
      organization: $('accOrg').value.trim(),
      project: $('accProject').value.trim(),
      endpoints: parseEndpointsText($('accEndpoints').value),
    };
    const res = await mgmtJSON('/plugins/openextra/accounts', payload);
    logDiag({ action: 'save_account', response: res });
    $('accountFormStatus').textContent = `Saved ${res.file_name}`;
    setNotice(`Saved account "${res.label}" (${res.api_type}).`, 'success');
    await refreshAccounts();
    resetAccountForm();
  } catch (err) {
    $('accountFormStatus').textContent = err.message;
    setNotice(err.message, 'error');
  } finally {
    $('saveAccountBtn').disabled = false;
  }
}

async function refreshAccounts() {
  if (!state.mgmtConnected) return;
  const accData = await mgmtJSON('/plugins/openextra/accounts');
  state.accounts = accData.accounts || [];
  $('mgmtBadge').textContent = `Management: Connected (${state.accounts.length} accounts)`;
  renderAccounts();
  renderProviders();
  populateMediaTargets();
}

async function runConnectionTest(payload, buttonEl = null) {
  if (buttonEl) buttonEl.disabled = true;
  $('accountFormStatus').textContent = 'Testing upstream connectivity...';
  try {
    const res = await mgmtJSON('/plugins/openextra/test', payload);
    logDiag({ action: 'test_connection', request: { ...payload, api_key: payload.api_key ? '***' : undefined }, response: res });
    $('accountFormStatus').textContent = res.message || (res.ok ? 'Connected!' : 'Test failed');
    setNotice(res.message || 'Connection test completed.', res.ok ? 'success' : 'error');
  } catch (err) {
    $('accountFormStatus').textContent = err.message;
    setNotice(err.message, 'error');
  } finally {
    if (buttonEl) buttonEl.disabled = false;
  }
}

// ---------------------------------------------------------------------------
// Tab 3: Speech Studio (TTS)
// ---------------------------------------------------------------------------

function populateMediaTargets() {
  // TTS targets: OpenExtra accounts + CPA Proxy Grok TTS
  const ttsSel = $('ttsTarget');
  const prevTts = ttsSel.value;
  ttsSel.replaceChildren();
  for (const acc of state.accounts) {
    const p = providerById(acc.api_type);
    if (p && !p.capabilities?.tts) continue;
    const opt = document.createElement('option');
    opt.value = `openextra:${acc.file_name || acc.label}`;
    opt.textContent = `[OpenExtra · ${acc.api_type}] ${acc.label || acc.file_name}`;
    ttsSel.append(opt);
  }
  const grokOpt1 = document.createElement('option');
  grokOpt1.value = 'proxy:grok-tts';
  grokOpt1.textContent = '[CPA Proxy · xAI] grok-tts';
  const grokOpt2 = document.createElement('option');
  grokOpt2.value = 'proxy:grok-voice-tts-1.0';
  grokOpt2.textContent = '[CPA Proxy · xAI] grok-voice-tts-1.0';
  ttsSel.append(grokOpt1, grokOpt2);
  if (prevTts && [...ttsSel.options].some((o) => o.value === prevTts)) ttsSel.value = prevTts;
  onTTSTargetChange();

  // STT targets: OpenExtra accounts supporting STT
  const sttSel = $('sttTarget');
  const prevStt = sttSel.value;
  sttSel.replaceChildren();
  for (const acc of state.accounts) {
    const p = providerById(acc.api_type);
    if (p && !p.capabilities?.stt) continue;
    const opt = document.createElement('option');
    opt.value = acc.file_name || acc.label;
    opt.textContent = `[${acc.api_type}] ${acc.label || acc.file_name}`;
    sttSel.append(opt);
  }
  if (!sttSel.options.length) {
    const opt = document.createElement('option');
    opt.value = '';
    opt.textContent = 'Add an STT account (Fish, Deepgram, ElevenLabs, Groq, OpenAI, Mistral, Kokoro...)';
    sttSel.append(opt);
  }
  if (prevStt && [...sttSel.options].some((o) => o.value === prevStt)) sttSel.value = prevStt;
  onSTTTargetChange();
}

function onTTSTargetChange() {
  const val = $('ttsTarget').value;
  if (val.startsWith('proxy:')) {
    const model = val.slice(6);
    $('ttsModeBadge').textContent = 'CPA Proxy (/v1/audio/speech)';
    $('ttsModel').value = model;
    fillDatalist('ttsModelOptions', [
      ['grok-tts', 'Grok TTS'],
      ['grok-voice-tts-1.0', 'Grok Voice TTS 1.0'],
    ]);
    fillDatalist('ttsVoiceOptions', GROK_VOICES.map((v) => [v, v]));
    if (!GROK_VOICES.includes($('ttsVoice').value)) $('ttsVoice').value = 'eve';
  } else if (val.startsWith('openextra:')) {
    const sel = val.slice(10);
    const acc = state.accounts.find((a) => (a.file_name || a.label) === sel);
    const p = acc ? providerById(acc.api_type) : null;
    $('ttsModeBadge').textContent = p ? `OpenExtra · ${p.display_name}` : 'OpenExtra';
    if (p) {
      fillDatalist('ttsModelOptions', (p.tts_models || []).map((m) => [m.id, m.name]));
      fillDatalist('ttsVoiceOptions', (p.voices || []).map((v) => [v.id, v.name]));
      $('ttsModel').value = acc.speech_model || p.default_tts_model || '';
      $('ttsVoice').value = acc.default_voice || p.default_voice || '';
    }
  }
  updateTTSCurlPreview();
}

function updateTTSCurlPreview() {
  const val = $('ttsTarget').value;
  const input = $('ttsInput').value.trim().slice(0, 140);
  const model = $('ttsModel').value.trim();
  const voice = $('ttsVoice').value.trim();
  const format = $('ttsFormat').value;
  const speed = Number($('ttsSpeed').value);
  if (val.startsWith('proxy:')) {
    const body = { model: model || val.slice(6), input, voice: voice || 'eve', response_format: format };
    $('ttsCurlPreview').textContent =
      `curl -X POST ${location.origin}/v1/audio/speech \\\n  -H "Authorization: Bearer $PROXY_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '${JSON.stringify(body)}' \\\n  --output speech.${format}`;
  } else {
    const cred = val.startsWith('openextra:') ? val.slice(10) : '';
    const body = { credential: cred || undefined, model: model || undefined, input, voice: voice || undefined, response_format: format, speed };
    $('ttsCurlPreview').textContent =
      `curl -X POST ${location.origin}/v0/management/plugins/openextra/audio/speech \\\n  -H "Authorization: Bearer $MGMT_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '${JSON.stringify(body)}' \\\n  --output speech.${format}`;
  }
}

async function runTTS(ev) {
  ev.preventDefault();
  const val = $('ttsTarget').value;
  const input = $('ttsInput').value.trim();
  if (!input) return;
  const model = $('ttsModel').value.trim();
  const voice = $('ttsVoice').value.trim();
  const format = $('ttsFormat').value;
  const speed = Number($('ttsSpeed').value);

  $('ttsRunBtn').disabled = true;
  $('ttsStatus').textContent = 'Synthesizing audio...';
  const start = performance.now();
  try {
    let resp;
    if (val.startsWith('proxy:')) {
      const body = { model: model || val.slice(6), input, voice: voice || 'eve', response_format: format };
      logDiag({ action: 'proxy_tts', endpoint: '/v1/audio/speech', body });
      resp = await proxyFetch('/v1/audio/speech', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
    } else {
      const cred = val.startsWith('openextra:') ? val.slice(10) : '';
      const body = {
        credential: cred,
        model: model || undefined,
        input,
        voice: voice || undefined,
        response_format: format,
        speed,
      };
      logDiag({ action: 'openextra_tts', endpoint: '/v0/management/plugins/openextra/audio/speech', body });
      resp = await mgmtFetch('/plugins/openextra/audio/speech', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
    }
    let blob = await resp.blob();
    if (!blob.size) throw new Error('Provider returned an empty audio payload.');
    if (format === 'pcm') {
      const wav = pcmWav([new Uint8Array(await blob.arrayBuffer())], 24000);
      blob = new Blob([wav], { type: 'audio/wav' });
    }
    const elapsed = ((performance.now() - start) / 1000).toFixed(2);
    const url = trackURL(blob);
    const out = $('ttsOutput');
    out.replaceChildren();
    const audio = document.createElement('audio');
    audio.controls = true;
    audio.src = url;
    const dl = document.createElement('a');
    dl.className = 'btn small';
    dl.href = url;
    dl.download = `speech-${model || 'audio'}.${format === 'pcm' ? 'wav' : format}`;
    dl.textContent = `Download (${(blob.size / 1024).toFixed(1)} KB)`;
    out.append(audio, dl);
    $('ttsMeta').textContent = `${blob.type || format} · ${(blob.size / 1024).toFixed(1)} KB · ${elapsed}s`;
    $('ttsStatus').textContent = `Done in ${elapsed}s`;
    audio.play().catch(() => {});
  } catch (err) {
    $('ttsStatus').textContent = err.message;
    setNotice(err.message, 'error');
  } finally {
    $('ttsRunBtn').disabled = false;
  }
}

// ---------------------------------------------------------------------------
// Tab 4: Transcription Studio (STT)
// ---------------------------------------------------------------------------

function onSTTTargetChange() {
  const sel = $('sttTarget').value;
  const acc = state.accounts.find((a) => (a.file_name || a.label) === sel);
  const p = acc ? providerById(acc.api_type) : null;
  $('sttModeBadge').textContent = p ? `${p.display_name}` : 'Select STT Account';
  if (p) {
    fillDatalist('sttModelOptions', (p.stt_models || []).map((m) => [m.id, m.name]));
    $('sttModel').value = acc.stt_model || p.default_stt_model || '';
  }
}

async function toggleMicRecording() {
  if (state.recording) {
    $('sttRecordBtn').disabled = true;
    try {
      const blob = await state.recorder.stop();
      state.recording = false;
      state.recordedBlob = blob;
      $('sttRecordBtn').textContent = '● Record Mic';
      $('sttRecordBtn').classList.remove('recording');
      const url = trackURL(blob);
      $('sttPreviewAudio').src = url;
      $('sttPreviewAudio').hidden = false;
      $('sttStatus').textContent = `Recorded ${(blob.size / 1024).toFixed(1)} KB WAV — click Transcribe Audio`;
    } finally {
      $('sttRecordBtn').disabled = false;
    }
    return;
  }
  try {
    state.recorder = new MicRecorder();
    await state.recorder.start();
    state.recording = true;
    $('sttRecordBtn').textContent = '■ Stop Recording';
    $('sttRecordBtn').classList.add('recording');
    $('sttStatus').textContent = 'Recording microphone (16 kHz WAV)...';
  } catch (err) {
    setNotice(err.message, 'error');
  }
}

async function runSTT(ev) {
  ev.preventDefault();
  const file = $('sttFile').files[0] || (state.recordedBlob ? new File([state.recordedBlob], 'recording.wav', { type: 'audio/wav' }) : null);
  if (!file) {
    setNotice('Choose an audio file or record from your microphone first.', 'error');
    return;
  }
  if (file.size > 25 * 1024 * 1024) {
    setNotice('Audio file must be 25 MB or smaller.', 'error');
    return;
  }
  const form = new FormData();
  form.set('file', file);
  if ($('sttTarget').value) form.set('credential', $('sttTarget').value);
  if ($('sttModel').value.trim()) form.set('model', $('sttModel').value.trim());
  if ($('sttLanguage').value.trim()) form.set('language', $('sttLanguage').value.trim());
  if ($('sttPrompt').value.trim()) form.set('prompt', $('sttPrompt').value.trim());

  $('sttRunBtn').disabled = true;
  $('sttStatus').textContent = 'Transcribing...';
  const start = performance.now();
  try {
    const resp = await mgmtFetch('/plugins/openextra/audio/transcriptions', { method: 'POST', body: form });
    const result = await resp.json();
    const elapsed = ((performance.now() - start) / 1000).toFixed(2);
    $('sttTranscript').value = result.text || JSON.stringify(result, null, 2);
    $('sttRawJson').textContent = JSON.stringify(result, null, 2);
    $('sttStatus').textContent = `Transcribed in ${elapsed}s`;
    logDiag({ action: 'openextra_stt', model: $('sttModel').value.trim(), elapsed_s: elapsed, result });
  } catch (err) {
    $('sttStatus').textContent = err.message;
    setNotice(err.message, 'error');
  } finally {
    $('sttRunBtn').disabled = false;
  }
}

// ---------------------------------------------------------------------------
// Tab 5: Codex & Grok Live Studio
// ---------------------------------------------------------------------------

function appendVoiceTranscript(ev) {
  if (ev.type === 'error') {
    setNotice(ev.error?.message || ev.message || 'Voice error', 'error');
    return;
  }
  if (/transcript|transcription|input_text|output_text/.test(ev.type || '')) {
    if (/\.done$/.test(ev.type)) {
      state.voiceTranscriptLines.push('\n');
    } else {
      const t = ev.delta || ev.transcript || ev.text;
      if (typeof t === 'string') state.voiceTranscriptLines.push(t);
    }
    if (state.voiceTranscriptLines.length > 500) state.voiceTranscriptLines.shift();
    $('voiceTranscript').textContent = state.voiceTranscriptLines.join('');
    $('voiceTranscript').hidden = false;
  }
}

async function startVoiceSession(ev) {
  ev.preventDefault();
  if (!state.proxyKey) {
    setNotice('Connect with your Proxy Client Key to use Codex Realtime / GPT-Live voice.', 'error');
    return;
  }
  await stopVoiceSession();
  const [transport, model] = $('voiceModel').value.split(':');
  const voice = $('voiceSpeaker').value;
  const instructions = $('voiceInstructions').value.trim();
  const op = ++state.voiceOp;
  state.voiceController = new AbortController();
  state.voiceTranscriptLines = [];
  $('voiceTranscript').hidden = true;
  $('voiceTranscript').textContent = '';
  $('voiceReplyAudio').hidden = true;
  $('voiceStartBtn').disabled = true;
  $('voiceStopBtn').disabled = false;
  $('voiceStatus').textContent = 'Connecting...';

  try {
    if (transport === 'ws') {
      const session = new RealtimeVoice({
        onReady: (actual) => {
          if (op !== state.voiceOp) return;
          $('voiceStatus').textContent = `Live · ${actual} · Mic On`;
          $('voiceMuteBtn').hidden = false;
          logDiag({ transport: 'WebSocket', requested_model: model, actual_model: actual, status: 'connected' });
        },
        onAudio: () => {
          if (op === state.voiceOp) $('voiceStatus').textContent = 'Playing speech...';
        },
        onRecording: (wav) => {
          if (op !== state.voiceOp) return;
          const url = trackURL(new Blob([wav], { type: 'audio/wav' }));
          const box = $('voiceReplyAudio');
          box.replaceChildren();
          const a = document.createElement('audio');
          a.controls = true;
          a.src = url;
          const dl = document.createElement('a');
          dl.className = 'btn small';
          dl.href = url;
          dl.download = 'codex-voice-reply.wav';
          dl.textContent = 'Download WAV reply';
          box.append(a, dl);
          box.hidden = false;
        },
        onEvent: (data) => {
          if (op !== state.voiceOp) return;
          appendVoiceTranscript(data);
        },
        onError: async (err) => {
          if (op !== state.voiceOp) return;
          setNotice(err.message, 'error');
          $('voiceStatus').textContent = err.message;
          await stopVoiceSession();
        },
      });
      state.voiceSession = session;
      await session.start({ key: state.proxyKey, model, instructions, voice, signal: state.voiceController.signal });
    } else {
      // Codex GPT-Live WebRTC
      if (!isSecureContext || !navigator.mediaDevices?.getUserMedia) {
        throw new Error('WebRTC voice requires localhost or HTTPS and microphone permission.');
      }
      const stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true }, video: false });
      if (op !== state.voiceOp) {
        stream.getTracks().forEach((t) => t.stop());
        return;
      }
      state.voiceMic = stream;
      const peer = new RTCPeerConnection();
      state.voicePeer = peer;
      peer.ontrack = (e) => {
        $('voiceRemoteAudio').srcObject = e.streams[0] || new MediaStream([e.track]);
        $('voiceRemoteAudio').hidden = false;
        $('voiceRemoteAudio').play().catch(() => {});
      };
      for (const track of stream.getTracks()) peer.addTrack(track, stream);
      const ch = peer.createDataChannel('oai-events');
      state.voiceChannel = ch;
      ch.onmessage = (e) => {
        try {
          const data = JSON.parse(e.data);
          clearTimeout(state.voiceWatchdog);
          $('voiceStatus').textContent = 'WebRTC Connected · Mic On';
          appendVoiceTranscript(data);
        } catch {}
      };
      const offer = await peer.createOffer();
      await peer.setLocalDescription(offer);
      $('voiceStatus').textContent = 'Gathering ICE candidates...';
      const sdp = await gatherICE(peer, state.voiceController.signal);
      const form = new FormData();
      form.append('sdp', sdp);
      form.append('session', JSON.stringify({ model, instructions, audio: { output: { voice } } }));
      const resp = await proxyFetch('/v1/realtime/calls', {
        method: 'POST',
        headers: { 'OpenAI-Alpha': 'quicksilver=v2' },
        body: form,
        signal: state.voiceController.signal,
      });
      const answer = await resp.text();
      const loc = resp.headers.get('Location');
      if (loc) {
        const u = new URL(loc, location.origin);
        if (u.origin === location.origin && /^\/v1\/realtime\/calls\/[A-Za-z0-9_-]+$/.test(u.pathname)) {
          state.voiceCallPath = u.pathname;
        }
      }
      $('voiceMuteBtn').hidden = false;
      $('voiceStatus').textContent = 'Connecting WebRTC media...';
      await peer.setRemoteDescription({ type: 'answer', sdp: answer });
      state.voiceWatchdog = setTimeout(async () => {
        if (op !== state.voiceOp) return;
        setNotice('No WebRTC voice events arrived in 20s. Try gpt-realtime (WebSocket) instead.', 'error');
        await stopVoiceSession();
      }, 20000);
    }
  } catch (err) {
    if (err.name !== 'AbortError') setNotice(err.message, 'error');
    $('voiceStatus').textContent = err.message || 'Stopped';
    await stopVoiceSession();
  }
}

async function stopVoiceSession() {
  clearTimeout(state.voiceWatchdog);
  state.voiceWatchdog = null;
  state.voiceOp++;
  state.voiceController?.abort();
  state.voiceController = null;
  const ws = state.voiceSession;
  state.voiceSession = null;
  await ws?.stop();
  if (state.voiceChannel?.readyState === 'open') {
    try {
      state.voiceChannel.send(JSON.stringify({ type: 'session.close' }));
    } catch {}
  }
  state.voiceChannel?.close();
  state.voiceChannel = null;
  state.voicePeer?.close();
  state.voicePeer = null;
  state.voiceMic?.getTracks().forEach((t) => t.stop());
  state.voiceMic = null;
  const hangup = state.voiceCallPath;
  state.voiceCallPath = '';
  $('voiceRemoteAudio').srcObject = null;
  $('voiceRemoteAudio').hidden = true;
  $('voiceMuteBtn').hidden = true;
  $('voiceMuteBtn').textContent = 'Mute Mic';
  $('voiceStartBtn').disabled = false;
  $('voiceStopBtn').disabled = true;
  if (hangup && state.proxyKey) {
    proxyFetch(`${hangup}/hangup`, { method: 'POST' }).catch(() => {});
  }
}

function updateProxyMediaControls() {
  const [kind] = $('proxyMediaModel').value.split(':');
  const sel = $('proxyMediaExtra');
  sel.replaceChildren();
  if (kind === 'speech') {
    for (const v of GROK_VOICES) {
      const o = document.createElement('option');
      o.value = v;
      o.textContent = `Voice: ${v}`;
      sel.append(o);
    }
  } else if (kind === 'image') {
    for (const s of ['1024x1024', '1536x1024', '1024x1536']) {
      const o = document.createElement('option');
      o.value = s;
      o.textContent = `Size: ${s}`;
      sel.append(o);
    }
  } else {
    for (const d of ['4', '6', '8', '10']) {
      const o = document.createElement('option');
      o.value = d;
      o.textContent = `Duration: ${d}s (16:9)`;
      sel.append(o);
    }
  }
}

async function runProxyMedia(ev) {
  ev.preventDefault();
  if (!state.proxyKey) {
    setNotice('Connect with your Proxy Client Key to use Grok & Codex media routes.', 'error');
    return;
  }
  const [kind, model] = $('proxyMediaModel').value.split(':');
  const prompt = $('proxyMediaPrompt').value.trim();
  const extra = $('proxyMediaExtra').value;
  if (!prompt) return;

  state.proxyMediaController?.abort();
  state.proxyMediaController = new AbortController();
  const signal = state.proxyMediaController.signal;
  $('proxyMediaRunBtn').disabled = true;
  $('proxyMediaStopBtn').disabled = false;
  $('proxyMediaStatus').textContent = 'Running...';
  const out = $('proxyMediaOutput');
  out.replaceChildren();

  try {
    if (kind === 'speech') {
      const resp = await proxyFetch('/v1/audio/speech', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ model, input: prompt, voice: extra || 'eve', response_format: 'mp3' }),
        signal,
      });
      const blob = await resp.blob();
      const url = trackURL(blob);
      const audio = document.createElement('audio');
      audio.controls = true;
      audio.src = url;
      const dl = document.createElement('a');
      dl.className = 'btn small';
      dl.href = url;
      dl.download = `${model}.mp3`;
      dl.textContent = 'Download MP3';
      out.append(audio, dl);
      $('proxyMediaStatus').textContent = 'Speech ready';
      audio.play().catch(() => {});
    } else if (kind === 'image') {
      const resp = await proxyFetch('/v1/images/generations', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ model, prompt, n: 1, size: extra || '1024x1024', response_format: 'b64_json' }),
        signal,
      });
      const data = await resp.json();
      logDiag({ action: 'proxy_image', model, data });
      for (const item of data.data || []) {
        let src = '';
        if (item.b64_json) {
          const bytes = Uint8Array.from(atob(item.b64_json), (c) => c.charCodeAt(0));
          src = trackURL(new Blob([bytes], { type: 'image/png' }));
        } else if (item.url && /^https?:\/\//.test(item.url)) {
          src = item.url;
        }
        if (src) {
          const img = document.createElement('img');
          img.src = src;
          img.alt = prompt;
          const dl = document.createElement('a');
          dl.className = 'btn small';
          dl.href = src;
          dl.download = `${model}.png`;
          dl.textContent = 'Download Image';
          out.append(img, dl);
        }
      }
      $('proxyMediaStatus').textContent = 'Image generated';
    } else if (kind === 'video') {
      const resp = await proxyFetch('/v1/videos/generations', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ model, prompt, duration: Number(extra) || 6, aspect_ratio: '16:9', resolution: '720p' }),
        signal,
      });
      let job = await resp.json();
      const jobId = job.request_id || job.id;
      while (true) {
        logDiag({ action: 'proxy_video', model, job });
        const st = String(job.status || '').toLowerCase();
        if (job.error || ['failed', 'error', 'cancelled', 'expired'].includes(st)) {
          throw new Error(job.error?.message || `Video job ${st || 'failed'}`);
        }
        if (['completed', 'done', 'succeeded', 'success'].includes(st)) break;
        $('proxyMediaStatus').textContent = `Polling video job ${jobId} (${st || 'queued'})...`;
        await new Promise((resolve, reject) => {
          const t = setTimeout(resolve, 5000);
          signal.addEventListener('abort', () => { clearTimeout(t); reject(new DOMException('Stopped', 'AbortError')); }, { once: true });
        });
        const pollResp = await proxyFetch(`/v1/videos/${encodeURIComponent(jobId)}`, { signal });
        job = await pollResp.json();
      }
      const videoUrl = job.video_url || job.video?.url || job.url || job.data?.[0]?.url;
      if (!videoUrl) throw new Error('Video completed but no URL was returned.');
      const vid = document.createElement('video');
      vid.controls = true;
      vid.src = videoUrl;
      const dl = document.createElement('a');
      dl.className = 'btn small';
      dl.href = videoUrl;
      dl.target = '_blank';
      dl.rel = 'noopener noreferrer';
      dl.textContent = 'Open / Download Video';
      out.append(vid, dl);
      $('proxyMediaStatus').textContent = 'Video completed';
    }
  } catch (err) {
    if (err.name !== 'AbortError') {
      $('proxyMediaStatus').textContent = err.message;
      setNotice(err.message, 'error');
    } else {
      $('proxyMediaStatus').textContent = 'Stopped';
    }
  } finally {
    $('proxyMediaRunBtn').disabled = false;
    $('proxyMediaStopBtn').disabled = true;
  }
}

// ---------------------------------------------------------------------------
// Tab 6: Plugin Config & YAML
// ---------------------------------------------------------------------------

function populateConfigForm(data) {
  const c = data?.config;
  if (!c) return;
  $('cfgApiType').value = c.api_type || 'openai';
  $('cfgApiBase').value = c.api_base || 'https://api.openai.com';
  $('cfgSpeechModel').value = c.speech_model || 'tts-1';
  $('cfgSTTModel').value = c.stt_model || 'whisper-1';
  $('cfgImageModel').value = c.image_model || 'gpt-image-1';
  $('cfgOrg').value = c.organization || '';
  $('cfgProject').value = c.project || '';
  $('cfgMaxConc').value = String(c.max_concurrency || 3);
  $('cfgClaimSpeech').checked = Boolean(c.claim_speech_models);
  $('cfgEndpoints').value = formatEndpointsText(c.endpoints);
  $('yamlPreview').textContent = data.yaml || '';
}

async function saveConfig(ev) {
  ev.preventDefault();
  $('saveConfigBtn').disabled = true;
  $('configStatus').textContent = 'Applying...';
  try {
    const payload = {
      api_type: $('cfgApiType').value,
      api_base: $('cfgApiBase').value.trim(),
      speech_model: $('cfgSpeechModel').value.trim(),
      stt_model: $('cfgSTTModel').value.trim(),
      image_model: $('cfgImageModel').value.trim(),
      organization: $('cfgOrg').value.trim(),
      project: $('cfgProject').value.trim(),
      max_concurrency: Number($('cfgMaxConc').value) || 3,
      claim_speech_models: $('cfgClaimSpeech').checked,
      endpoints: parseEndpointsText($('cfgEndpoints').value),
    };
    const res = await mgmtJSON('/plugins/openextra/config', payload);
    populateConfigForm(res);
    logDiag({ action: 'save_config', response: res });
    $('configStatus').textContent = 'Applied live!';
    setNotice(res.message || 'Configuration applied live.', 'success');
  } catch (err) {
    $('configStatus').textContent = err.message;
    setNotice(err.message, 'error');
  } finally {
    $('saveConfigBtn').disabled = false;
  }
}

// ---------------------------------------------------------------------------
// Event Wiring
// ---------------------------------------------------------------------------

$('connectForm').addEventListener('submit', connectAll);
$('disconnectBtn').addEventListener('click', disconnectAll);
$('providerSearch').addEventListener('input', renderProviders);
$('providerFilter').addEventListener('change', renderProviders);
$('accType').addEventListener('change', () => applyProviderPresetToAccountForm($('accType').value));
$('accountForm').addEventListener('submit', saveAccount);
$('resetAccountFormBtn').addEventListener('click', resetAccountForm);
$('refreshAccountsBtn').addEventListener('click', refreshAccounts);
$('testAccountBtn').addEventListener('click', () => {
  const payload = {
    credential: $('accFileName').value.trim(),
    api_type: $('accType').value,
    api_key: $('accKey').value.trim(),
    base_url: $('accBaseURL').value.trim(),
    organization: $('accOrg').value.trim(),
    project: $('accProject').value.trim(),
    endpoints: parseEndpointsText($('accEndpoints').value),
  };
  runConnectionTest(payload, $('testAccountBtn'));
});

$('ttsTarget').addEventListener('change', onTTSTargetChange);
$('ttsModel').addEventListener('input', updateTTSCurlPreview);
$('ttsVoice').addEventListener('input', updateTTSCurlPreview);
$('ttsFormat').addEventListener('change', updateTTSCurlPreview);
$('ttsInput').addEventListener('input', updateTTSCurlPreview);
$('ttsSpeed').addEventListener('input', () => {
  $('ttsSpeedVal').textContent = `${Number($('ttsSpeed').value).toFixed(2)}x`;
  updateTTSCurlPreview();
});
$('ttsForm').addEventListener('submit', runTTS);
$('ttsCopyCurlBtn').addEventListener('click', () => {
  navigator.clipboard?.writeText($('ttsCurlPreview').textContent).then(() => setNotice('cURL copied to clipboard.', 'success'));
});

$('sttTarget').addEventListener('change', onSTTTargetChange);
$('sttRecordBtn').addEventListener('click', toggleMicRecording);
$('sttForm').addEventListener('submit', runSTT);
$('sttCopyBtn').addEventListener('click', () => {
  navigator.clipboard?.writeText($('sttTranscript').value).then(() => setNotice('Transcript copied to clipboard.', 'success'));
});
$('sttDownloadBtn').addEventListener('click', () => {
  const text = $('sttTranscript').value;
  if (!text) return;
  const a = document.createElement('a');
  a.href = trackURL(new Blob([text], { type: 'text/plain;charset=utf-8' }));
  a.download = 'transcript.txt';
  a.click();
});

$('voiceForm').addEventListener('submit', startVoiceSession);
$('voiceStopBtn').addEventListener('click', stopVoiceSession);
$('voiceMuteBtn').addEventListener('click', () => {
  if (state.voiceSession) {
    const muted = state.voiceSession.mute(!state.voiceSession.muted);
    $('voiceMuteBtn').textContent = muted ? 'Unmute Mic' : 'Mute Mic';
    return;
  }
  if (state.voiceMic) {
    const enabled = !state.voiceMic.getAudioTracks()[0].enabled;
    state.voiceMic.getAudioTracks().forEach((t) => (t.enabled = enabled));
    $('voiceMuteBtn').textContent = enabled ? 'Mute Mic' : 'Unmute Mic';
  }
});

$('proxyMediaModel').addEventListener('change', updateProxyMediaControls);
$('proxyMediaForm').addEventListener('submit', runProxyMedia);
$('proxyMediaStopBtn').addEventListener('click', () => state.proxyMediaController?.abort());

$('configForm').addEventListener('submit', saveConfig);
$('reloadConfigBtn').addEventListener('click', async () => {
  if (!state.mgmtConnected) return;
  const cfgData = await mgmtJSON('/plugins/openextra/config');
  populateConfigForm(cfgData);
  setNotice('Reloaded live configuration.', 'success');
});
$('copyYamlBtn').addEventListener('click', () => {
  navigator.clipboard?.writeText($('yamlPreview').textContent).then(() => setNotice('config.yaml snippet copied.', 'success'));
});

window.addEventListener('pagehide', () => {
  stopVoiceSession();
  clearURLs();
  state.mgmtKey = '';
  state.proxyKey = '';
});

// Initialize default states
updateProxyMediaControls();
populateMediaTargets();
renderProviders();
