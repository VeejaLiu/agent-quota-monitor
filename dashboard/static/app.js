/* State management, /api/usage polling, hot-reload, wake lock, and voice alerts */

const CACHE_KEY = 'agent_oled_ring_live_v3';
const BENCH_KEY = 'deepseek_benchmark_v1';
const PREFS_KEY = 'agent_display_prefs_v1';

let displayPrefs = {
  agents: { codex: true, antigravity: true, deepseek: true, grok: true },
  showAlerts: true,
  showFoot: true,
  showSparkline: true,
  showClock: true,
  voiceAlert: true
};
try {
  const savedPrefs = JSON.parse(localStorage.getItem(PREFS_KEY) || 'null');
  if (savedPrefs && typeof savedPrefs === 'object') {
    displayPrefs.agents = Object.assign({}, displayPrefs.agents, savedPrefs.agents || {});
    ['showAlerts', 'showFoot', 'showSparkline', 'showClock', 'voiceAlert'].forEach(k => {
      if (typeof savedPrefs[k] === 'boolean') displayPrefs[k] = savedPrefs[k];
    });
  }
} catch (_) {}

function savePrefs() {
  try { localStorage.setItem(PREFS_KEY, JSON.stringify(displayPrefs)); } catch (_) {}
}

let criticalTargetKey = 'antigravity';
let deepseekBenchmark = Number(localStorage.getItem(BENCH_KEY)) || 300;
let isFetching = false;
let initialUiVersion = null;

const live = {
  codex: {
    ready: false, pct: null, quotaLabel: 'Weekly 额度', resetText: '同步中...', serviceOk: true,
    state: 'stopped', stateLabel: '检测中', activeConversations: 0, conversations: [],
    activeAgo: '--', account: '', pace: '', error: null
  },
  antigravity: {
    ready: false, geminiPct: null, geminiReset: '同步中...', geminiWeeklyPct: null, geminiWeeklyReset: '--',
    claudePct: null, claudeReset: '--', claudeWeeklyPct: null, claudeWeeklyReset: '--',
    state: 'stopped', stateLabel: '检测中', activeConversations: 0, conversations: [], online: false,
    activeAgo: '--', error: null
  },
  deepseek: {
    ready: false, balance: null, paid: 0, granted: 0, todaySpend: 0, daysLeft: null,
    sparkline: [18, 18, 18, 18, 18, 18, 18], state: 'cloud', stateLabel: '云端', error: null
  },
  grok: {
    ready: false, pct: null, quotaLabel: 'Weekly 额度', resetText: '同步中...',
    state: 'stopped', stateLabel: '检测中', sessions: 0, conversations: [], workspaces: [],
    activeAgo: '--', pace: '', error: null
  }
};

function shortCountdown(resetsAt, fallbackDesc) {
  if (resetsAt) {
    const diffMs = new Date(resetsAt).getTime() - Date.now();
    if (!isNaN(diffMs) && diffMs > 0) {
      const mins = Math.floor(diffMs / 60000);
      const days = Math.floor(mins / 1440);
      const hours = Math.floor((mins % 1440) / 60);
      const remMins = mins % 60;
      if (days > 0) return `${days}d ${String(hours).padStart(2, '0')}h 后重置`;
      if (hours > 0) return `${hours}h ${String(remMins).padStart(2, '0')}m 后重置`;
      return `${Math.max(1, remMins)}m 后重置`;
    }
  }
  if (fallbackDesc) {
    const hm = fallbackDesc.match(/(\d+)\s*hours?(?:,\s*(\d+)\s*minutes?)?/i);
    if (hm) return hm[2] ? `${hm[1]}h ${hm[2]}m 后重置` : `${hm[1]}h 后重置`;
    const mm = fallbackDesc.match(/(\d+)\s*minutes?/i);
    if (mm) return `${mm[1]}m 后重置`;
    if (fallbackDesc.length <= 18) return fallbackDesc;
  }
  return '--';
}

function round1(val) {
  return Math.round(Math.max(0, Math.min(100, val)) * 10) / 10;
}

function ingestApiPayload(payload) {
  if (!payload || !Array.isArray(payload.providers)) return;
  const byId = {};
  payload.providers.forEach(p => { if (p && p.provider) byId[p.provider] = p; });

  if (byId.codex) {
    const p = byId.codex, u = p.usage || {}, act = p.activity || {};
    live.codex.error = p.error || null;
    const win = u.primary || u.secondary || u.tertiary;
    const rwl = p.rateWindowLabels || {};
    const label = (u.primary ? rwl.primary : rwl.secondary) || 'Weekly';
    if (win && typeof win.usedPercent === 'number') {
      live.codex.ready = true;
      live.codex.pct = round1(100 - win.usedPercent);
      live.codex.quotaLabel = `${label} 额度`;
      live.codex.resetText = shortCountdown(win.resetsAt, win.resetDescription);
    }
    live.codex.serviceOk = !(p.status && (p.status.indicator === 'major' || p.status.indicator === 'critical'));
    live.codex.state = act.state || 'stopped';
    live.codex.stateLabel = act.label || '未运行';
    live.codex.activeConversations = act.activeConversations != null ? act.activeConversations : 0;
    live.codex.conversations = act.conversations || [];
    live.codex.activeAgo = act.activeAgo || '--';
    live.codex.account = u.accountEmail || '';
    const paceObj = p.pace || {};
    live.codex.pace = (paceObj.secondary && paceObj.secondary.summary) || (paceObj.primary && paceObj.primary.summary) || '';
  }

  if (byId.antigravity) {
    const p = byId.antigravity, u = p.usage || {}, act = p.activity || {};
    live.antigravity.error = p.error || null;
    const extras = Array.isArray(u.extraRateWindows) ? u.extraRateWindows : [];
    const findExtra = (sub) => {
      const item = extras.find(w => w.id && w.id.indexOf(sub) !== -1);
      return item ? item.window : null;
    };
    const gemWin = findExtra('gemini-5h') || u.primary;
    const gemWk = findExtra('gemini-weekly');
    const claudeWin = findExtra('3p-5h') || u.secondary;
    const claudeWk = findExtra('3p-weekly');

    if (gemWin && typeof gemWin.usedPercent === 'number' && p.source !== 'offline') {
      live.antigravity.ready = true;
      live.antigravity.geminiPct = round1(100 - gemWin.usedPercent);
      live.antigravity.geminiReset = shortCountdown(gemWin.resetsAt, gemWin.resetDescription);
    }
    if (gemWk && typeof gemWk.usedPercent === 'number' && p.source !== 'offline') {
      live.antigravity.geminiWeeklyPct = round1(100 - gemWk.usedPercent);
      live.antigravity.geminiWeeklyReset = shortCountdown(gemWk.resetsAt, gemWk.resetDescription);
    }
    if (claudeWin && typeof claudeWin.usedPercent === 'number' && p.source !== 'offline') {
      live.antigravity.claudePct = round1(100 - claudeWin.usedPercent);
      live.antigravity.claudeReset = shortCountdown(claudeWin.resetsAt, claudeWin.resetDescription);
    }
    if (claudeWk && typeof claudeWk.usedPercent === 'number' && p.source !== 'offline') {
      live.antigravity.claudeWeeklyPct = round1(100 - claudeWk.usedPercent);
      live.antigravity.claudeWeeklyReset = shortCountdown(claudeWk.resetsAt, claudeWk.resetDescription);
    }
    live.antigravity.state = act.state || 'stopped';
    live.antigravity.stateLabel = act.label || '未运行';
    live.antigravity.activeConversations = act.activeConversations != null ? act.activeConversations : 0;
    live.antigravity.conversations = act.conversations || [];
    live.antigravity.online = Boolean(act.online);
    live.antigravity.activeAgo = act.activeAgo || '--';
  }

  if (byId.deepseek) {
    const p = byId.deepseek, ds = p.deepseekStats;
    live.deepseek.error = p.error || null;
    if (ds && typeof ds.balance === 'number') {
      live.deepseek.ready = true;
      live.deepseek.balance = ds.balance;
      live.deepseek.paid = ds.paid != null ? ds.paid : ds.balance;
      live.deepseek.granted = ds.granted != null ? ds.granted : 0;
      live.deepseek.todaySpend = ds.todaySpend != null ? ds.todaySpend : 0;
      live.deepseek.daysLeft = ds.daysLeft;
      if (Array.isArray(ds.sparkline) && ds.sparkline.length) live.deepseek.sparkline = ds.sparkline;
    } else {
      const desc = (p.usage && p.usage.primary && p.usage.primary.resetDescription) || '';
      const m = desc.match(/[¥￥]\s*(\d+(?:\.\d+)?)/);
      if (m) { live.deepseek.ready = true; live.deepseek.balance = parseFloat(m[1]); }
    }
  }

  if (byId.grok) {
    const p = byId.grok, u = p.usage || {}, act = p.activity || {};
    live.grok.error = p.error || null;
    const win = u.primary || u.secondary;
    const label = (p.rateWindowLabels && p.rateWindowLabels.primary) || 'Weekly';
    if (win && typeof win.usedPercent === 'number') {
      live.grok.ready = true;
      live.grok.pct = round1(100 - win.usedPercent);
      live.grok.quotaLabel = `${label} 额度`;
      live.grok.resetText = shortCountdown(win.resetsAt, win.resetDescription);
    }
    live.grok.state = act.state || 'stopped';
    live.grok.stateLabel = act.label || '未运行';
    live.grok.sessions = act.activeSessions != null ? act.activeSessions : 0;
    live.grok.conversations = act.conversations || [];
    live.grok.workspaces = act.workspaces || [];
    live.grok.activeAgo = act.activeAgo || '--';
    live.grok.pace = (p.pace && p.pace.primary && p.pace.primary.summary) || '';
  }
}

function updateDeepSeekBenchmark(val) {
  deepseekBenchmark = Number(val);
  try { localStorage.setItem(BENCH_KEY, String(deepseekBenchmark)); } catch (_) {}
  const bal = live.deepseek.balance != null ? live.deepseek.balance : 0;
  const dsPct = live.deepseek.balance === null ? null : Math.min(100, Math.round((bal / deepseekBenchmark) * 100));
  const st = getThresholdColor(dsPct, true);
  const valEl = document.getElementById('slider-val');
  if (valEl) valEl.textContent = `¥${deepseekBenchmark} (占 ${dsPct != null ? dsPct : '--'}%)`;
  const ringContainer = document.getElementById('detail-ds-ring');
  if (ringContainer) {
    ringContainer.innerHTML = renderSingleRing({
      pct: dsPct, stroke: st.stroke, glow: st.glow,
      mainText: live.deepseek.balance === null ? '--' : ('¥' + bal.toFixed(2)), subText: 'API 余额', size: 90, fontPx: 14
    });
  }
  renderDashboard(false);
}

function closeDetail(e) {
  if (e && e.target !== e.currentTarget) return;
  document.getElementById('detail-overlay').classList.add('hidden');
}

function openSettings() {
  renderSettingsBody();
  document.getElementById('settings-overlay').classList.remove('hidden');
}

function closeSettings(e) {
  if (e && e.target !== e.currentTarget) return;
  document.getElementById('settings-overlay').classList.add('hidden');
}

function togglePrefAgent(id) {
  const enabledCount = Object.values(displayPrefs.agents).filter(Boolean).length;
  if (displayPrefs.agents[id] && enabledCount <= 1) { showToast('至少保留 1 个 Agent'); return; }
  displayPrefs.agents[id] = !displayPrefs.agents[id];
  savePrefs(); renderSettingsBody(); renderDashboard(false);
}

function togglePrefOpt(key) {
  displayPrefs[key] = !displayPrefs[key];
  savePrefs(); renderSettingsBody(); renderDashboard(false);
}

function refreshSingleNode() { closeDetail(); triggerRefresh(); }

function tickClock() {
  const el = document.getElementById('live-clock');
  if (el) el.textContent = new Date().toLocaleTimeString('zh-CN', { hour12: false });
}
tickClock();
setInterval(tickClock, 1000);

let wakeLockOn = false, wakeLockSentinel = null;
async function acquireWakeLock() {
  if (!wakeLockOn || !('wakeLock' in navigator)) return;
  try { wakeLockSentinel = await navigator.wakeLock.request('screen'); } catch (_) {}
}
document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible') {
    if (wakeLockOn) acquireWakeLock();
    fetchLiveUsage(false);
  }
});

async function toggleWakeLock() {
  wakeLockOn = !wakeLockOn;
  const btn = document.getElementById('btn-wakelock');
  const dot = document.getElementById('wakelock-dot');
  const text = document.getElementById('wakelock-text');
  if (wakeLockOn) {
    await acquireWakeLock();
    btn.className = 'action-btn wake-on';
    dot.className = 'dot dot-sm bg-emerald dot-pulse-green';
    text.textContent = '常亮: 开';
    showToast('屏幕常亮已开启');
  } else {
    try { if (wakeLockSentinel) { await wakeLockSentinel.release(); wakeLockSentinel = null; } } catch (_) {}
    btn.className = 'action-btn';
    dot.className = 'dot dot-sm bg-slate';
    text.textContent = '常亮: 关';
    showToast('屏幕常亮已关闭');
  }
}

let sharedAudioCtx = null;
function unlockAudio() {
  try {
    const AudioCtx = window.AudioContext || window.webkitAudioContext;
    if (!AudioCtx) return;
    if (!sharedAudioCtx) sharedAudioCtx = new AudioCtx();
    if (sharedAudioCtx.state === 'suspended') sharedAudioCtx.resume();
  } catch (_) {}
}
document.addEventListener('touchstart', unlockAudio, { passive: true });
document.addEventListener('click', unlockAudio, { passive: true });

function playWebChime() {
  try {
    unlockAudio();
    const ctx = sharedAudioCtx;
    if (!ctx) return;
    const now = ctx.currentTime;
    [[880, 0, 0.14], [1174.66, 0.13, 0.22]].forEach(([freq, delay, dur]) => {
      const o = ctx.createOscillator(), g = ctx.createGain();
      o.type = 'sine';
      o.frequency.setValueAtTime(freq, now + delay);
      g.gain.setValueAtTime(0.22, now + delay);
      g.gain.exponentialRampToValueAtTime(0.001, now + delay + dur);
      o.connect(g); g.connect(ctx.destination);
      o.start(now + delay); o.stop(now + delay + dur + 0.02);
    });
  } catch (_) {}
}

const VOICE_PREFIX = { codex: 'GPT', antigravity: '反重力', grok: '格罗克' };
const prevActiveMaps = { codex: null, antigravity: null, grok: null };
const lastSpokenAt = { codex: 0, antigravity: 0, grok: 0 };

function buildDoneSpeech(id, title) {
  const prefix = VOICE_PREFIX[id] || id;
  const clean = (title || '').replace(/\s+/g, ' ').trim();
  if (!clean) return `${prefix} 完成任务了`;
  const shortTitle = clean.length > 20 ? clean.slice(0, 20) : clean;
  return `${prefix} 完成了 ${shortTitle}`;
}

function speakNotice(text) {
  if (!displayPrefs.voiceAlert || !text) return;
  try {
    if (window.AndroidTTS && typeof window.AndroidTTS.speak === 'function') {
      if (window.AndroidTTS.speak(text) === true) return;
    }
  } catch (_) {}
  playWebChime();
  try {
    if ('speechSynthesis' in window) {
      const u = new SpeechSynthesisUtterance(text);
      u.lang = 'zh-CN';
      u.rate = 1.05;
      window.speechSynthesis.speak(u);
    }
  } catch (_) {}
}

function testVoiceAlert() {
  const wasOff = !displayPrefs.voiceAlert;
  if (wasOff) displayPrefs.voiceAlert = true;
  speakNotice('反重力 完成了 Mac AI Agent 额度监控工具');
  if (wasOff) displayPrefs.voiceAlert = false;
  try {
    if (window.AndroidTTS && typeof window.AndroidTTS.diag === 'function') {
      showToast(window.AndroidTTS.diag());
      return;
    }
  } catch (_) {}
  showToast('已触发语音试听');
}

function toConvMap(list, fallbackCount) {
  const map = {};
  if (Array.isArray(list) && list.length) {
    list.forEach((c, idx) => {
      const cid = c.id || String(idx);
      map[cid] = c.title || c.project || '';
    });
  } else if (fallbackCount > 0) {
    for (let i = 0; i < fallbackCount; i++) map['slot_' + i] = '';
  }
  return map;
}

function checkTaskCompletions() {
  const curMaps = {
    codex: toConvMap(live.codex.conversations, live.codex.activeConversations),
    antigravity: toConvMap(live.antigravity.conversations, live.antigravity.activeConversations),
    grok: toConvMap(live.grok.conversations, live.grok.sessions)
  };
  const nowMs = Date.now();
  for (const id of ['codex', 'antigravity', 'grok']) {
    const prev = prevActiveMaps[id];
    const cur = curMaps[id];
    if (prev !== null) {
      const finishedIds = Object.keys(prev).filter(cid => !(cid in cur));
      if (finishedIds.length > 0 && (nowMs - lastSpokenAt[id] > 6000)) {
        lastSpokenAt[id] = nowMs;
        const msg = buildDoneSpeech(id, prev[finishedIds[0]]);
        speakNotice(msg);
        showToast('🔔 ' + msg);
        fetch('/api/debug/tts', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            provider: id,
            finishedIds,
            prevKeys: Object.keys(prev),
            curKeys: Object.keys(cur),
            msg
          })
        }).catch(() => {});
      }
    }
    prevActiveMaps[id] = cur;
  }
}

async function fetchLiveUsage(animate) {
  if (isFetching) return;
  isFetching = true;
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), 4000);
  try {
    const res = await fetch('/api/usage?_t=' + Date.now(), { signal: ctrl.signal, cache: 'no-store' });
    const data = await res.json();
    if (typeof data.uiVersion === 'number' && data.uiVersion > 0) {
      if (initialUiVersion === null) initialUiVersion = data.uiVersion;
      else if (data.uiVersion !== initialUiVersion) { location.replace('/?_v=' + data.uiVersion); return; }
    }
    ingestApiPayload(data);
    checkTaskCompletions();
    try { localStorage.setItem(CACHE_KEY, JSON.stringify(data)); } catch (_) {}
    renderDashboard(animate);
  } catch (_) {
  } finally {
    clearTimeout(timer);
    isFetching = false;
  }
}

async function triggerRefresh() {
  const icon = document.getElementById('refresh-icon');
  icon.classList.remove('animate-spin-fast');
  void icon.offsetWidth;
  icon.classList.add('animate-spin-fast');
  try { await fetch('/api/refresh', { method: 'POST' }); } catch (_) {}
  await fetchLiveUsage(true);
  showToast('已同步最新配额与负载');
}

let toastTimer = null;
function showToast(msg) {
  const el = document.getElementById('toast');
  el.textContent = msg;
  el.classList.add('show');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.remove('show'), 1800);
}

try {
  const saved = localStorage.getItem(CACHE_KEY);
  if (saved) ingestApiPayload(JSON.parse(saved));
} catch (_) {}
renderDashboard(true);
fetchLiveUsage(false);
setInterval(() => fetchLiveUsage(false), 2500);
