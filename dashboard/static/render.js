/* SVG ring components, dashboard renderer, and detail/settings drawers */

function getThresholdColor(pct, isDeepSeek) {
  if (pct === null || pct === undefined) {
    return { level: 'loading', stroke: '#475569', textClass: 'text-muted', cardClass: null, glow: 'rgba(71, 85, 105, 0.2)' };
  }
  if (pct < 10) {
    return { level: 'critical', stroke: '#EF4444', textClass: 'text-red', cardClass: 'card-critical', glow: 'rgba(239, 68, 68, 0.55)' };
  }
  if (pct <= 30) {
    return { level: 'warning', stroke: '#F59E0B', textClass: 'text-amber', cardClass: 'card-warning', glow: 'rgba(245, 158, 11, 0.5)' };
  }
  if (isDeepSeek) {
    return { level: 'healthy', stroke: '#38BDF8', textClass: 'text-sky', cardClass: 'card-idle', glow: 'rgba(56, 189, 248, 0.5)' };
  }
  return { level: 'healthy', stroke: '#22C55E', textClass: 'text-emerald', cardClass: null, glow: 'rgba(34, 197, 94, 0.5)' };
}

function stateBadgeHtml(state, label) {
  if (state === 'working') return `<span class="status-tag tag-working">${label || '工作中'}</span>`;
  if (state === 'cloud') return `<span class="status-tag tag-cloud">${label || '云端'}</span>`;
  if (state === 'stopped') return `<span class="status-tag tag-stopped">${label || '未运行'}</span>`;
  return `<span class="status-tag tag-idle">${label || '待命'}</span>`;
}

function stateDotHtml(state) {
  if (state === 'working') return `<span class="dot bg-emerald dot-pulse-green"></span>`;
  if (state === 'cloud') return `<span class="dot bg-sky"></span>`;
  if (state === 'stopped') return `<span class="dot bg-slate"></span>`;
  return `<span class="dot bg-amber"></span>`;
}

function renderSingleRing({ pct, stroke, glow, mainText, subText, size = 84, fontPx = 20 }) {
  const clamped = pct === null ? 0 : Math.max(0, Math.min(100, pct));
  const r = 36;
  const c = 2 * Math.PI * r;
  const offset = c * (1 - clamped / 100);
  return `
    <div class="ring-wrap" style="width:${size}px;height:${size}px;">
      <svg class="ring-svg" viewBox="0 0 88 88">
        <circle cx="44" cy="44" r="${r}" fill="none" stroke="rgba(255,255,255,0.08)" stroke-width="6.5" />
        <circle class="ring-arc" cx="44" cy="44" r="${r}" fill="none"
          stroke="${stroke}" stroke-width="6.5" stroke-linecap="round"
          stroke-dasharray="${c.toFixed(1)}" stroke-dashoffset="${offset.toFixed(1)}"
          data-target-offset="${offset.toFixed(1)}" data-circumference="${c.toFixed(1)}"
          style="filter: drop-shadow(0 0 5px ${glow});" />
      </svg>
      <div class="ring-center">
        <span class="font-mono tabular-nums" style="font-size:${fontPx}px;line-height:1;font-weight:700;color:#F3F4F6;letter-spacing:-0.03em;">${mainText}</span>
        <span style="font-size:9.5px;font-weight:500;color:#9CA3AF;margin-top:4px;line-height:1;">${subText}</span>
      </div>
    </div>
  `;
}

function renderDualRing({ outerPct, outerStroke, outerGlow, innerPct, size = 86 }) {
  const clampedOuter = outerPct === null ? 0 : Math.max(0, Math.min(100, outerPct));
  const rOuter = 38;
  const cOuter = 2 * Math.PI * rOuter;
  const offOuter = cOuter * (1 - clampedOuter / 100);

  const rInner = 28.5;
  const cInner = 2 * Math.PI * rInner;
  const isExhausted = innerPct !== null && innerPct <= 0.5;
  const innerStyle = getThresholdColor(innerPct);
  const offInner = cInner * (1 - Math.max(0, Math.min(100, innerPct || 0)) / 100);

  const innerCircleSvg = isExhausted
    ? `<circle class="ring-pulse-red" cx="46" cy="46" r="${rInner}" fill="none"
         stroke="#EF4444" stroke-width="3.5" stroke-dasharray="4 3.5"
         style="filter: drop-shadow(0 0 4px rgba(239,68,68,0.65));" />`
    : `<circle cx="46" cy="46" r="${rInner}" fill="none" stroke="rgba(255,255,255,0.07)" stroke-width="4" />
       <circle class="ring-arc" cx="46" cy="46" r="${rInner}" fill="none"
         stroke="${innerStyle.stroke}" stroke-width="4" stroke-linecap="round"
         stroke-dasharray="${cInner.toFixed(1)}" stroke-dashoffset="${offInner.toFixed(1)}"
         data-target-offset="${offInner.toFixed(1)}" data-circumference="${cInner.toFixed(1)}"
         style="filter: drop-shadow(0 0 4px ${innerStyle.glow});" />`;

  const topRedDot = isExhausted
    ? `<span style="position:absolute;top:14px;left:50%;transform:translateX(-50%);width:6px;height:6px;border-radius:50%;background:#EF4444;box-shadow:0 0 6px #EF4444;"></span>`
    : '';
  const centerVal = outerPct === null ? '--' : `${outerPct}%`;

  return `
    <div class="ring-wrap dual-ring" style="width:${size}px;height:${size}px;">
      <svg class="ring-svg" viewBox="0 0 92 92">
        <circle cx="46" cy="46" r="${rOuter}" fill="none" stroke="rgba(255,255,255,0.08)" stroke-width="6" />
        <circle class="ring-arc" cx="46" cy="46" r="${rOuter}" fill="none"
          stroke="${outerStroke}" stroke-width="6" stroke-linecap="round"
          stroke-dasharray="${cOuter.toFixed(1)}" stroke-dashoffset="${offOuter.toFixed(1)}"
          data-target-offset="${offOuter.toFixed(1)}" data-circumference="${cOuter.toFixed(1)}"
          style="filter: drop-shadow(0 0 5px ${outerGlow});" />
        ${innerCircleSvg}
      </svg>
      ${topRedDot}
      <div class="ring-center" style="padding-top:3px;">
        <span class="font-mono tabular-nums" style="font-size:14.5px;line-height:1;font-weight:700;color:#F3F4F6;letter-spacing:-0.03em;">${centerVal}</span>
        <span style="font-size:8.5px;font-weight:500;color:#9CA3AF;margin-top:3px;line-height:1;">Gemini 5h</span>
      </div>
    </div>
  `;
}

function renderSparkline(bars, isWarning) {
  return `
    <div class="sparkline" title="近7日消耗趋势">
      ${bars.map((h, i) => {
        const isLast = i === bars.length - 1;
        const bg = isWarning ? (isLast ? '#FBBF24' : 'rgba(245,158,11,0.35)') : (isLast ? '#38BDF8' : 'rgba(56,189,248,0.35)');
        return `<div class="spark-bar" style="height:${h}%;background:${bg};"></div>`;
      }).join('')}
    </div>
  `;
}

function renderDashboard(animateFromZero) {
  const d = live;
  const grid = document.getElementById('cards-grid');
  const dsPct = d.deepseek.balance === null ? null : Math.min(100, Math.round((d.deepseek.balance / deepseekBenchmark) * 100));

  const codexStyle = getThresholdColor(d.codex.pct);
  const agStyle = getThresholdColor(d.antigravity.geminiPct);
  const dsStyle = getThresholdColor(dsPct, true);
  const grokStyle = getThresholdColor(d.grok.pct);

  const workingCount = [d.codex, d.antigravity, d.grok].filter(x => x.state === 'working').length;
  const workingPill = document.getElementById('working-pill');
  const workingDot = document.getElementById('working-dot');
  document.getElementById('working-text').textContent = `${workingCount} 工作中`;
  workingPill.className = workingCount > 0 ? 'pill pill-working' : 'pill pill-idle';
  workingDot.className = workingCount > 0 ? 'dot dot-sm bg-emerald dot-pulse-green' : 'dot dot-sm bg-slate';

  const checks = [
    { key: 'antigravity', pct: d.antigravity.claudePct },
    { key: 'antigravity', pct: d.antigravity.geminiPct },
    { key: 'codex', pct: d.codex.pct },
    { key: 'grok', pct: d.grok.pct },
    { key: 'deepseek', pct: dsPct }
  ].filter(c => c.pct !== null && c.pct !== undefined);

  const exhausted = checks.filter(c => c.pct <= 0.5);
  const low = checks.filter(c => c.pct > 0.5 && c.pct <= 30);
  const alertPill = document.getElementById('header-alert-pill');
  const alertText = document.getElementById('header-alert-text');
  const alertDot = document.getElementById('header-alert-dot');

  if (displayPrefs.showAlerts && (exhausted.length > 0 || low.length > 0)) {
    alertPill.style.display = 'inline-flex';
    criticalTargetKey = (exhausted[0] || low[0]).key;
    if (exhausted.length > 0 && low.length > 0) {
      alertPill.className = 'pill pill-alert-red';
      alertDot.className = 'dot dot-sm bg-red dot-pulse-red';
      alertText.textContent = `${exhausted.length} 耗尽 · ${low.length} 低余量`;
    } else if (exhausted.length > 0) {
      alertPill.className = 'pill pill-alert-red';
      alertDot.className = 'dot dot-sm bg-red dot-pulse-red';
      alertText.textContent = `${exhausted.length} 项已耗尽`;
    } else {
      alertPill.className = 'pill pill-alert-amber';
      alertDot.className = 'dot dot-sm bg-amber';
      alertText.textContent = `${low.length} 项低余量`;
    }
  } else {
    alertPill.style.display = 'none';
  }

  const baseFor = (state, thStyle) => thStyle.cardClass || (state === 'working' ? 'card-active' : 'card-idle');
  const shortCd = (s) => (s && s !== '--' ? s.replace(' 后重置', '') : '');

  const claudeExhausted = d.antigravity.claudePct !== null && d.antigravity.claudePct <= 0.5;
  const claude5hStr = d.antigravity.claudePct === null ? '--' : `${d.antigravity.claudePct}%`;
  const claudeWkStr = d.antigravity.claudeWeeklyPct === null ? '--' : `${d.antigravity.claudeWeeklyPct}%`;
  const claude5hCd = shortCd(d.antigravity.claudeReset);
  const claudeWkCd = shortCd(d.antigravity.claudeWeeklyReset);
  const claudeMinPct = Math.min(d.antigravity.claudePct != null ? d.antigravity.claudePct : 100, d.antigravity.claudeWeeklyPct != null ? d.antigravity.claudeWeeklyPct : 100);
  const claudeDotCls = claudeExhausted ? 'bg-red dot-pulse-red' : (claudeMinPct <= 30 ? 'bg-amber' : 'bg-emerald');

  const claudeLegendHtml = claudeExhausted
    ? `<div class="inner-alert-box" style="flex-direction:column;align-items:stretch;gap:2px;">
         <div style="display:flex;justify-content:space-between;align-items:center;">
           <span style="display:inline-flex;align-items:center;gap:5px;font-size:10.5px;font-weight:600;color:#FECACA;">
             <span class="dot dot-sm bg-red dot-pulse-red"></span>第三方 (Claude/GPT)
           </span>
         </div>
         <div style="display:flex;justify-content:space-between;align-items:center;font-size:10px;color:#FCA5A5;">
           <span class="font-mono tabular-nums" style="font-weight:700;">5h 0%</span>
           <span class="font-mono tabular-nums">${claude5hCd ? claude5hCd + '重置' : '已耗尽'}</span>
         </div>
         <div style="display:flex;justify-content:space-between;align-items:center;font-size:10px;color:#FCA5A5;">
           <span class="font-mono tabular-nums">周 ${claudeWkStr}</span>
           <span class="font-mono tabular-nums">${claudeWkCd ? claudeWkCd + '重置' : ''}</span>
         </div>
       </div>`
    : `<div class="inner-ok-box" style="flex-direction:column;align-items:stretch;gap:2px;padding:4px 7px;">
         <div style="display:flex;justify-content:space-between;align-items:center;">
           <span style="display:inline-flex;align-items:center;gap:5px;font-size:10.5px;font-weight:600;color:#E2E8F0;">
             <span class="dot dot-sm ${claudeDotCls}"></span>第三方 (Claude/GPT)
           </span>
         </div>
         <div style="display:flex;justify-content:space-between;align-items:center;font-size:10px;">
           <span class="font-mono tabular-nums" style="font-weight:700;color:${(d.antigravity.claudePct != null ? d.antigravity.claudePct : 100) <= 30 ? '#FBBF24' : '#34D399'};">5h ${claude5hStr}</span>
           <span class="font-mono tabular-nums" style="color:#9CA3AF;">${claude5hCd ? claude5hCd + '重置' : '未消耗'}</span>
         </div>
         <div style="display:flex;justify-content:space-between;align-items:center;font-size:10px;color:#9CA3AF;">
           <span class="font-mono tabular-nums">周 ${claudeWkStr}</span>
           <span class="font-mono tabular-nums">${claudeWkCd ? claudeWkCd + '重置' : ''}</span>
         </div>
       </div>`;

  const dsMainText = d.deepseek.balance === null ? '--' : ('¥' + d.deepseek.balance.toFixed(2));
  const daysLeftHtml = d.deepseek.daysLeft !== null
    ? `约可用 <strong class="font-mono text-bright">${d.deepseek.daysLeft}</strong> 天`
    : `余量 <strong class="text-bright">充足</strong>`;
  const grokFootLeft = d.grok.workspaces && d.grok.workspaces.length
    ? `${d.grok.sessions} 活跃 · ${d.grok.workspaces[0]}`
    : `${d.grok.sessions} 活跃会话`;

  const clockEl = document.getElementById('live-clock');
  if (clockEl) clockEl.style.display = displayPrefs.showClock ? '' : 'none';

  const cardMap = {
    codex: `
      <article onclick="openDetail('codex')" class="agent-card ${baseFor(d.codex.state, codexStyle)}">
        ${d.codex.state === 'working' ? '<div class="ambient-glow glow-emerald"></div>' : ''}
        <div class="card-head">
          <div class="card-title-wrap">${stateDotHtml(d.codex.state)}<h2 class="card-title">Codex</h2></div>
          ${stateBadgeHtml(d.codex.state, d.codex.stateLabel)}
        </div>
        <div class="card-body">
          ${renderSingleRing({ pct: d.codex.pct, stroke: codexStyle.stroke, glow: codexStyle.glow, mainText: d.codex.pct === null ? '--' : (d.codex.pct + '%'), subText: '剩余', size: 84, fontPx: 20 })}
          <div class="card-info">
            <div style="font-size:12px;font-weight:600;color:#F3F4F6;">${d.codex.quotaLabel}</div>
            <div class="font-mono tabular-nums text-muted" style="font-size:11.5px;">${d.codex.resetText}</div>
            <div class="${codexStyle.textClass}" style="display:inline-flex;align-items:center;gap:5px;font-size:11px;font-weight:500;margin-top:2px;">
              <span class="dot dot-sm ${codexStyle.level === 'healthy' ? 'bg-emerald' : (codexStyle.level === 'warning' ? 'bg-amber' : (codexStyle.level === 'critical' ? 'bg-red' : 'bg-slate'))}"></span>
              ${!d.codex.serviceOk ? '官方服务波动' : (codexStyle.level === 'loading' ? '读取中' : (codexStyle.level === 'healthy' ? '服务正常' : '余量偏低'))}
            </div>
          </div>
        </div>
        <div class="card-foot">
          <span class="font-mono tabular-nums">${d.codex.activeConversations > 0 ? (d.codex.activeConversations + ' 个活跃对话') : '无活跃对话'}</span>
          <span>${d.codex.activeAgo}</span>
        </div>
      </article>`,
    antigravity: `
      <article onclick="openDetail('antigravity')" class="agent-card ${baseFor(d.antigravity.state, agStyle)}">
        ${d.antigravity.state === 'working' ? '<div class="ambient-glow glow-emerald"></div>' : ''}
        <div class="card-head">
          <div class="card-title-wrap">${stateDotHtml(d.antigravity.state)}<h2 class="card-title">Antigravity</h2></div>
          ${stateBadgeHtml(d.antigravity.state, d.antigravity.stateLabel)}
        </div>
        <div class="card-body" style="gap:9px;">
          ${renderDualRing({ outerPct: d.antigravity.geminiPct, outerStroke: agStyle.stroke, outerGlow: agStyle.glow, innerPct: d.antigravity.geminiWeeklyPct, size: 86 })}
          <div class="card-info" style="gap:5px;">
            <div class="inner-ok-box" style="flex-direction:column;align-items:stretch;gap:2px;padding:4px 7px;">
              <div style="display:flex;justify-content:space-between;align-items:center;">
                <span style="display:inline-flex;align-items:center;gap:5px;font-size:10.5px;font-weight:600;color:#F3F4F6;">
                  <span class="dot dot-sm ${agStyle.level === 'healthy' ? 'bg-emerald' : (agStyle.level === 'warning' ? 'bg-amber' : (agStyle.level === 'critical' ? 'bg-red' : 'bg-slate'))}"></span>Gemini
                </span>
              </div>
              <div style="display:flex;justify-content:space-between;align-items:center;font-size:10px;">
                <span class="font-mono tabular-nums ${agStyle.textClass}" style="font-weight:700;">5h ${d.antigravity.geminiPct != null ? d.antigravity.geminiPct : '--'}%</span>
                <span class="font-mono tabular-nums" style="color:#9CA3AF;">${shortCd(d.antigravity.geminiReset) ? shortCd(d.antigravity.geminiReset) + '重置' : ''}</span>
              </div>
              <div style="display:flex;justify-content:space-between;align-items:center;font-size:10px;color:#9CA3AF;">
                <span class="font-mono tabular-nums">周 ${d.antigravity.geminiWeeklyPct != null ? d.antigravity.geminiWeeklyPct : '--'}%</span>
                <span class="font-mono tabular-nums">${shortCd(d.antigravity.geminiWeeklyReset) ? shortCd(d.antigravity.geminiWeeklyReset) + '重置' : ''}</span>
              </div>
            </div>
            ${claudeLegendHtml}
          </div>
        </div>
        <div class="card-foot">
          <span>${d.antigravity.activeConversations > 0 ? (d.antigravity.activeConversations + ' 个活跃对话') : (d.antigravity.online ? '桌面端在线' : '离线')}</span>
          <span style="color:#E2E8F0;">${d.antigravity.activeAgo}</span>
        </div>
      </article>`,
    deepseek: `
      <article onclick="openDetail('deepseek')" class="agent-card ${baseFor('cloud', dsStyle)}">
        <div class="card-head">
          <div class="card-title-wrap">${stateDotHtml('cloud')}<h2 class="card-title">DeepSeek</h2></div>
          ${stateBadgeHtml('cloud', '云端')}
        </div>
        <div class="card-body">
          ${renderSingleRing({ pct: dsPct, stroke: dsStyle.stroke, glow: dsStyle.glow, mainText: dsMainText, subText: 'API 余额', size: 84, fontPx: 13.5 })}
          <div class="card-info" style="gap:2px;">
            <div style="display:flex;align-items:baseline;justify-content:space-between;gap:4px;">
              <span class="text-muted" style="font-size:11px;">今日消耗</span>
              <span class="font-mono tabular-nums ${dsStyle.textClass}" style="font-size:12px;font-weight:600;">-¥${d.deepseek.todaySpend.toFixed(2)}</span>
            </div>
            <div style="display:flex;align-items:baseline;justify-content:space-between;gap:4px;font-size:11px;">
              <span class="text-muted">${daysLeftHtml}</span>
              <span class="font-mono tabular-nums" style="font-size:10px;color:#94A3B8;">基准¥${deepseekBenchmark} · ${dsPct != null ? dsPct : '--'}%</span>
            </div>
            ${displayPrefs.showSparkline ? renderSparkline(d.deepseek.sparkline, dsStyle.level === 'warning' || dsStyle.level === 'critical') : ''}
          </div>
        </div>
        <div class="card-foot">
          <span>云端额度监控</span>
          <span style="color:#64748B;">无本地常驻进程</span>
        </div>
      </article>`,
    grok: `
      <article onclick="openDetail('grok')" class="agent-card ${baseFor(d.grok.state, grokStyle)}">
        ${d.grok.state === 'working' ? `<div class="ambient-glow ${grokStyle.level === 'healthy' ? 'glow-emerald' : 'glow-red'}"></div>` : ''}
        <div class="card-head">
          <div class="card-title-wrap">${stateDotHtml(d.grok.state)}<h2 class="card-title">Grok Build</h2></div>
          ${stateBadgeHtml(d.grok.state, d.grok.stateLabel)}
        </div>
        <div class="card-body">
          ${renderSingleRing({ pct: d.grok.pct, stroke: grokStyle.stroke, glow: grokStyle.glow, mainText: d.grok.pct === null ? '--' : (d.grok.pct + '%'), subText: '剩余', size: 84, fontPx: 20 })}
          <div class="card-info">
            <div style="font-size:12px;font-weight:600;color:#F3F4F6;">${d.grok.quotaLabel}</div>
            <div class="font-mono tabular-nums text-muted" style="font-size:11.5px;">${d.grok.resetText}</div>
            <div class="${grokStyle.level === 'healthy' ? (d.grok.state === 'working' ? 'text-emerald' : 'text-amber') : grokStyle.textClass}"
                 style="display:inline-flex;align-items:center;gap:5px;font-size:11px;font-weight:500;margin-top:2px;">
              <span class="dot dot-sm ${grokStyle.level === 'critical' || grokStyle.level === 'warning' ? 'bg-red dot-pulse-red' : (d.grok.state === 'working' ? 'bg-emerald dot-pulse-green' : 'bg-amber')}"></span>
              ${grokStyle.level === 'loading' ? '读取中' : ((grokStyle.level === 'critical' || grokStyle.level === 'warning') ? '额度偏低' : (d.grok.state === 'working' ? '活跃运行中' : '后台待命就绪'))}
            </div>
          </div>
        </div>
        <div class="card-foot">
          <span style="color:#E2E8F0;font-weight:500;overflow:hidden;text-overflow:ellipsis;">${grokFootLeft}</span>
          <span class="font-mono tabular-nums ${d.grok.state === 'working' ? 'text-emerald' : ''}">${d.grok.activeAgo}</span>
        </div>
      </article>`
  };

  const visibleIds = ['codex', 'antigravity', 'deepseek', 'grok'].filter(id => displayPrefs.agents[id]);
  grid.className = `cards-grid count-${Math.max(1, visibleIds.length)}${displayPrefs.showFoot ? '' : ' hide-foot'}`;
  grid.innerHTML = visibleIds.map(id => cardMap[id]).join('');

  if (animateFromZero) {
    grid.querySelectorAll('.ring-arc').forEach(arc => {
      const c = arc.getAttribute('data-circumference');
      const target = arc.getAttribute('data-target-offset');
      arc.style.transition = 'none';
      arc.setAttribute('stroke-dashoffset', c);
      requestAnimationFrame(() => requestAnimationFrame(() => {
        arc.style.transition = '';
        arc.setAttribute('stroke-dashoffset', target);
      }));
    });
  }
}

function openCriticalAlert() {
  openDetail(criticalTargetKey || 'antigravity');
}

function openDetail(key) {
  const d = live;
  const overlay = document.getElementById('detail-overlay');
  const dot = document.getElementById('detail-dot');
  const title = document.getElementById('detail-title');
  const status = document.getElementById('detail-status');
  const content = document.getElementById('detail-content');

  if (key === 'codex') {
    const st = getThresholdColor(d.codex.pct);
    dot.className = d.codex.state === 'working' ? 'dot bg-emerald dot-pulse-green' : 'dot bg-amber';
    title.textContent = 'Codex';
    status.textContent = d.codex.stateLabel;
    status.className = `status-tag ${d.codex.state === 'working' ? 'tag-working' : 'tag-idle'}`;
    const convListHtml = d.codex.conversations && d.codex.conversations.length
      ? d.codex.conversations.map(c => `${c.project}${c.title ? ' · ' + c.title : ''}`).join('<br>')
      : '当前无运行中对话';
    content.innerHTML = `
      <div style="display:flex;align-items:center;gap:14px;">
        ${renderSingleRing({ pct: d.codex.pct, stroke: st.stroke, glow: st.glow, mainText: d.codex.pct === null ? '--' : (d.codex.pct + '%'), subText: '剩余', size: 90, fontPx: 21 })}
        <div class="drawer-grid">
          <div class="drawer-cell"><div class="cell-label">周期重置</div><div class="font-mono">${d.codex.resetText}</div></div>
          <div class="drawer-cell"><div class="cell-label">活跃对话</div><div class="font-mono text-emerald">${d.codex.activeConversations} 个运行中</div></div>
          <div class="drawer-cell span-2"><div class="cell-label">运行中任务</div><div style="color:#E2E8F0;line-height:1.45;">${convListHtml}</div></div>
        </div>
      </div>`;
  } else if (key === 'antigravity') {
    const st = getThresholdColor(d.antigravity.geminiPct);
    dot.className = d.antigravity.state === 'working' ? 'dot bg-emerald dot-pulse-green' : 'dot bg-amber';
    title.textContent = 'Antigravity';
    status.textContent = d.antigravity.stateLabel;
    status.className = `status-tag ${d.antigravity.state === 'working' ? 'tag-working' : 'tag-idle'}`;
    const claudeZero = d.antigravity.claudePct !== null && d.antigravity.claudePct <= 0.5;
    content.innerHTML = `
      <div style="display:flex;align-items:center;gap:14px;">
        ${renderDualRing({ outerPct: d.antigravity.geminiPct, outerStroke: st.stroke, outerGlow: st.glow, innerPct: d.antigravity.geminiWeeklyPct, size: 94 })}
        <div style="display:flex;flex-direction:column;gap:6px;flex:1;font-size:11.5px;">
          <div class="drawer-cell" style="display:flex;justify-content:space-between;">
            <span style="color:#CBD5E1;">Gemini 5小时 / 周限</span>
            <span class="font-mono ${st.textClass}" style="font-weight:600;">${d.antigravity.geminiPct != null ? d.antigravity.geminiPct : '--'}% (${d.antigravity.geminiReset}) · 周 ${d.antigravity.geminiWeeklyPct != null ? d.antigravity.geminiWeeklyPct : '--'}% (${d.antigravity.geminiWeeklyReset})</span>
          </div>
          <div class="drawer-cell" style="display:flex;justify-content:space-between;${claudeZero ? 'background:rgba(239,68,68,0.15);border:1px solid rgba(239,68,68,0.35);' : ''}">
            <span style="color:${claudeZero ? '#FECACA' : '#CBD5E1'};">Claude &amp; GPT 5h / 周</span>
            <span class="font-mono ${claudeZero ? 'text-red' : 'text-emerald'}" style="font-weight:700;">${d.antigravity.claudePct != null ? d.antigravity.claudePct : '--'}% · 周 ${d.antigravity.claudeWeeklyPct != null ? d.antigravity.claudeWeeklyPct : '--'}%</span>
          </div>
          <div class="drawer-cell" style="display:flex;justify-content:space-between;">
            <span style="color:#CBD5E1;">本机状态</span>
            <span class="font-mono" style="font-weight:600;">${d.antigravity.activeConversations > 0 ? (d.antigravity.activeConversations + ' 个活跃对话') : (d.antigravity.online ? '桌面端在线' : '离线')} · ${d.antigravity.activeAgo}</span>
          </div>
        </div>
      </div>`;
  } else if (key === 'deepseek') {
    const bal = d.deepseek.balance != null ? d.deepseek.balance : 0;
    const dsPct = d.deepseek.balance === null ? null : Math.min(100, Math.round((bal / deepseekBenchmark) * 100));
    const st = getThresholdColor(dsPct, true);
    dot.className = 'dot bg-sky';
    title.textContent = 'DeepSeek';
    status.textContent = '云端 API';
    status.className = 'status-tag tag-cloud';
    content.innerHTML = `
      <div style="display:flex;align-items:center;gap:14px;">
        <div id="detail-ds-ring">${renderSingleRing({ pct: dsPct, stroke: st.stroke, glow: st.glow, mainText: d.deepseek.balance === null ? '--' : ('¥' + bal.toFixed(2)), subText: 'API 余额', size: 90, fontPx: 14 })}</div>
        <div class="drawer-grid">
          <div class="drawer-cell"><div class="cell-label">今日消耗</div><div class="font-mono text-sky" style="font-weight:600;">-¥${d.deepseek.todaySpend.toFixed(2)}</div></div>
          <div class="drawer-cell"><div class="cell-label">充值余额</div><div class="font-mono">¥${d.deepseek.paid.toFixed(2)}</div></div>
          <div class="drawer-cell span-2">
            <div style="display:flex;justify-content:space-between;font-size:11px;margin-bottom:4px;">
              <span style="color:#CBD5E1;">预算基准水位线</span>
              <span id="slider-val" class="font-mono text-sky" style="font-weight:600;">¥${deepseekBenchmark} (占 ${dsPct != null ? dsPct : '--'}%)</span>
            </div>
            <input type="range" min="100" max="1000" step="50" value="${deepseekBenchmark}" oninput="updateDeepSeekBenchmark(this.value)" />
          </div>
        </div>
      </div>`;
  } else {
    const st = getThresholdColor(d.grok.pct);
    dot.className = d.grok.state === 'working' ? 'dot bg-emerald dot-pulse-green' : 'dot bg-amber';
    title.textContent = 'Grok Build';
    status.textContent = d.grok.stateLabel;
    status.className = `status-tag ${d.grok.state === 'working' ? 'tag-working' : 'tag-idle'}`;
    const wsText = d.grok.workspaces && d.grok.workspaces.length ? d.grok.workspaces.join(', ') : '本机会话';
    content.innerHTML = `
      <div style="display:flex;align-items:center;gap:14px;">
        ${renderSingleRing({ pct: d.grok.pct, stroke: st.stroke, glow: st.glow, mainText: d.grok.pct === null ? '--' : (d.grok.pct + '%'), subText: '剩余', size: 90, fontPx: 21 })}
        <div class="drawer-grid">
          <div class="drawer-cell"><div class="cell-label">周期重置</div><div class="font-mono">${d.grok.resetText}</div></div>
          <div class="drawer-cell"><div class="cell-label">活跃会话</div><div class="font-mono text-emerald">${d.grok.sessions} 个运行中</div></div>
          <div class="drawer-cell span-2"><div class="cell-label">活跃仓库 / 心跳</div><div class="font-mono">${wsText} · ${d.grok.activeAgo}</div></div>
        </div>
      </div>`;
  }
  overlay.classList.remove('hidden');
}

function renderSettingsBody() {
  const agentNames = { codex: 'Codex', antigravity: 'Antigravity', deepseek: 'DeepSeek', grok: 'Grok Build' };
  const opts = [
    ['voiceAlert', '任务完成语音播报'],
    ['showAlerts', '顶部告警汇总胶囊'],
    ['showFoot', '卡片底部状态与活跃时间'],
    ['showSparkline', 'DeepSeek 7日消耗柱图'],
    ['showClock', '顶部实时时钟']
  ];
  document.getElementById('settings-body').innerHTML = `
    <div class="pref-section">显示的 Agent</div>
    ${Object.keys(agentNames).map(id => `
      <div class="pref-row" onclick="togglePrefAgent('${id}')">
        <span>${agentNames[id]}</span>
        <span class="switch-pill ${displayPrefs.agents[id] ? 'on' : ''}"></span>
      </div>`).join('')}
    <div class="pref-section" style="margin-top:10px;">界面与提示</div>
    ${opts.map(([k, label]) => `
      <div class="pref-row" onclick="togglePrefOpt('${k}')">
        <span>${label}</span>
        <span class="switch-pill ${displayPrefs[k] ? 'on' : ''}"></span>
      </div>`).join('')}
    <div style="margin-top:8px;display:flex;justify-content:space-between;align-items:center;gap:8px;">
      <a href="/app.apk" onclick="this.href='/app.apk?_t='+Date.now()" download="AgentMonitor.apk" class="action-btn" style="text-decoration:none;border-color:rgba(56,189,248,0.35);color:#7DD3FC;">⬇ 更新/下载安卓 App</a>
      <button class="action-btn" onclick="testVoiceAlert()">🔊 试听语音播报</button>
    </div>`;
}
