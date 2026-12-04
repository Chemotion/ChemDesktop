// ChemDesktop Core Shell: session auth exchange, /api/core/status polling,
// module tabs, theme, update pill/modal, portable settings export/import, and SVG helpers.
(function (root) {
  'use strict';

  const {
    extractTokenFromSearch,
    normalizeAccessToken,
    computeVersionPillState,
    parseModuleHash
  } = root.ChemDesktopHelpers;

  const registeredModules = new Map();
  const enabledModules = new Map();
  const dynamicMounted = new Set();
  let activeModuleId = 'locallink';
  let hashAppliedOnBoot = false;

  let lastRevision = null;
  let lastServerStatusSeq = null;
  let clientStatusText = '';
  let clientStatusExpiresAt = 0;
  let clientStatusBaseSeq = null;
  let isServerProcessing = false;
  let latestAppVersion = '0.2.0';
  let latestUpdateInfo = null;
  let currentReleaseUrl = '';
  let currentUpdateDisabled = false;
  let activeModalAction = null;
  let customModalHandler = null;

  // Set once the server rejects this page's session (401/429), e.g. after ChemDesktop
  // restarted and this tab still holds the previous run's cookie. Until the user logs
  // in again through the login gate, the page stops calling the API instead of polling
  // with dead credentials (which would only feed the server's auth lockout).
  let sessionLost = false;
  let onSessionLost = () => {};
  const SESSION_LOST_STATUSES = new Set([401, 429]);
  const AUTH_EXCHANGE_URL = '/api/core/auth/exchange';

  async function apiFetch(url, options = {}) {
    if (sessionLost && url !== AUTH_EXCHANGE_URL) {
      return new Response('Not logged in', { status: 401 });
    }
    const opts = Object.assign({}, options);
    const headers = Object.assign({ 'X-Requested-With': 'ChemDesktop' }, opts.headers || {});
    opts.headers = headers;
    const resp = await fetch(url, opts);
    if (url !== AUTH_EXCHANGE_URL && SESSION_LOST_STATUSES.has(resp.status) && !sessionLost) {
      sessionLost = true;
      onSessionLost(resp.status === 429 ? retryAfterSeconds(resp) : 0);
    }
    return resp;
  }

  function retryAfterSeconds(resp) {
    return Number(resp.headers.get('Retry-After')) || 30;
  }

  // Exchanges an access token for the session cookie. Returns 'ok', 'invalid',
  // 'locked' (with retryAfter seconds) or 'offline'.
  async function exchangeToken(rawToken) {
    try {
      const resp = await apiFetch(AUTH_EXCHANGE_URL, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token: rawToken })
      });
      if (resp.ok) {
        sessionLost = false;
        return { result: 'ok' };
      }
      if (resp.status === 429) {
        return { result: 'locked', retryAfter: retryAfterSeconds(resp) };
      }
      return { result: 'invalid' };
    } catch {
      return { result: 'offline' };
    }
  }

  function svgEl(tag, attrs = {}) {
    const el = document.createElementNS('http://www.w3.org/2000/svg', tag);
    for (const [k, v] of Object.entries(attrs)) {
      el.setAttribute(k, v);
    }
    return el;
  }

  function createSvg(iconType) {
    const svg = svgEl('svg', {
      viewBox: '0 0 24 24',
      fill: 'none',
      stroke: 'currentColor',
      'stroke-width': '2',
      'stroke-linecap': 'round',
      'stroke-linejoin': 'round'
    });

    if (iconType === 'chevron') {
      svg.appendChild(svgEl('polyline', { points: '9 6 15 12 9 18' }));
    } else if (iconType === 'server') {
      svg.appendChild(svgEl('rect', { x: '2', y: '3', width: '20', height: '8', rx: '2', ry: '2' }));
      svg.appendChild(svgEl('rect', { x: '2', y: '13', width: '20', height: '8', rx: '2', ry: '2' }));
      svg.appendChild(svgEl('line', { x1: '6', y1: '7', x2: '6.01', y2: '7' }));
      svg.appendChild(svgEl('line', { x1: '6', y1: '17', x2: '6.01', y2: '17' }));
    } else if (iconType === 'folder') {
      svg.appendChild(svgEl('path', { d: 'M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z' }));
    } else if (iconType === 'folder-open') {
      svg.appendChild(svgEl('path', { d: 'M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z' }));
      svg.appendChild(svgEl('path', { d: 'M2 10h20' }));
    } else if (iconType === 'open-external') {
      svg.appendChild(svgEl('path', { d: 'M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6' }));
      svg.appendChild(svgEl('polyline', { points: '15 3 21 3 21 9' }));
      svg.appendChild(svgEl('line', { x1: '10', y1: '14', x2: '21', y2: '3' }));
    } else if (iconType === 'folder-dir') {
      svg.appendChild(svgEl('path', { d: 'M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z' }));
    } else if (iconType === 'upload') {
      svg.appendChild(svgEl('path', { d: 'M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4' }));
      svg.appendChild(svgEl('polyline', { points: '17 8 12 3 7 8' }));
      svg.appendChild(svgEl('line', { x1: '12', y1: '3', x2: '12', y2: '15' }));
    } else if (iconType === 'trash') {
      svg.appendChild(svgEl('polyline', { points: '3 6 5 6 21 6' }));
      svg.appendChild(svgEl('path', { d: 'M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2' }));
    } else if (iconType === 'more-vertical') {
      svg.appendChild(svgEl('circle', { cx: '12', cy: '5', r: '1' }));
      svg.appendChild(svgEl('circle', { cx: '12', cy: '12', r: '1' }));
      svg.appendChild(svgEl('circle', { cx: '12', cy: '19', r: '1' }));
    } else if (iconType === 'image') {
      svg.appendChild(svgEl('rect', { x: '3', y: '3', width: '18', height: '18', rx: '2', ry: '2' }));
      svg.appendChild(svgEl('circle', { cx: '8.5', cy: '8.5', r: '1.5' }));
      svg.appendChild(svgEl('polyline', { points: '21 15 16 10 5 21' }));
    } else if (iconType === 'archive') {
      svg.appendChild(svgEl('path', { d: 'M21 8v13H3V8' }));
      svg.appendChild(svgEl('path', { d: 'M1 3h22v5H1z' }));
      svg.appendChild(svgEl('path', { d: 'M10 12h4' }));
    } else if (iconType === 'code') {
      svg.appendChild(svgEl('polyline', { points: '16 18 22 12 16 6' }));
      svg.appendChild(svgEl('polyline', { points: '8 6 2 12 8 18' }));
    } else if (iconType === 'sheet') {
      svg.appendChild(svgEl('path', { d: 'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z' }));
      svg.appendChild(svgEl('polyline', { points: '14 2 14 8 20 8' }));
      svg.appendChild(svgEl('line', { x1: '8', y1: '13', x2: '16', y2: '13' }));
      svg.appendChild(svgEl('line', { x1: '8', y1: '17', x2: '16', y2: '17' }));
      svg.appendChild(svgEl('line', { x1: '12', y1: '11', x2: '12', y2: '19' }));
    } else if (iconType === 'slide') {
      svg.appendChild(svgEl('rect', { x: '2', y: '3', width: '20', height: '14', rx: '2', ry: '2' }));
      svg.appendChild(svgEl('line', { x1: '8', y1: '21', x2: '16', y2: '21' }));
      svg.appendChild(svgEl('line', { x1: '12', y1: '17', x2: '12', y2: '21' }));
    } else if (iconType === 'chem') {
      svg.appendChild(svgEl('path', { d: 'M9 3h6' }));
      svg.appendChild(svgEl('path', { d: 'M10 3v6l-4.5 7.5A2 2 0 0 0 7.2 20h9.6a2 2 0 0 0 1.7-3.5L14 9V3' }));
      svg.appendChild(svgEl('path', { d: 'M7 15h10' }));
    } else if (iconType === 'media') {
      svg.appendChild(svgEl('circle', { cx: '12', cy: '12', r: '10' }));
      svg.appendChild(svgEl('polygon', { points: '10 8 16 12 10 16 10 8' }));
    } else if (iconType === 'pdf') {
      svg.appendChild(svgEl('path', { d: 'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z' }));
      svg.appendChild(svgEl('polyline', { points: '14 2 14 8 20 8' }));
      svg.appendChild(svgEl('rect', { x: '7', y: '12', width: '10', height: '5', rx: '1' }));
    } else if (iconType === 'doc' || iconType === 'text') {
      svg.appendChild(svgEl('path', { d: 'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z' }));
      svg.appendChild(svgEl('polyline', { points: '14 2 14 8 20 8' }));
      svg.appendChild(svgEl('line', { x1: '8', y1: '13', x2: '16', y2: '13' }));
      svg.appendChild(svgEl('line', { x1: '8', y1: '17', x2: '13', y2: '17' }));
    } else {
      svg.appendChild(svgEl('path', { d: 'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z' }));
      svg.appendChild(svgEl('polyline', { points: '14 2 14 8 20 8' }));
    }
    return svg;
  }

  function isSafeModuleAssetUrl(rawUrl) {
    if (typeof rawUrl !== 'string') return false;
    const trimmed = rawUrl.trim();
    return trimmed.startsWith('/modules/') && !trimmed.startsWith('//') && !/[\s"'<>]/.test(trimmed);
  }

  function registerModule(mod) {
    if (!mod || !mod.id) return;
    registeredModules.set(mod.id, mod);
    if (mod.id === activeModuleId && typeof mod.onInit === 'function') {
      mod.onInit();
      if (typeof mod.onActivate === 'function') mod.onActivate();
    }
  }

  function switchTab(modId, options = { updateHash: true }) {
    activeModuleId = modId;
    document.querySelectorAll('.module-tab').forEach(btn => {
      btn.classList.toggle('active', btn.dataset.module === modId);
    });
    document.querySelectorAll('.module-view').forEach(view => {
      view.classList.toggle('hidden', view.id !== `view-${modId}`);
    });
    if (options && options.updateHash !== false && typeof window !== 'undefined' && window.history && typeof window.history.replaceState === 'function') {
      const targetHash = `#${modId}`;
      if (window.location.hash !== targetHash) {
        window.history.replaceState({}, document.title, window.location.pathname + window.location.search + targetHash);
      }
    }
    const mod = registeredModules.get(modId);
    if (mod && typeof mod.onActivate === 'function') {
      mod.onActivate();
    }
  }

  function isModuleEnabled(modId) {
    if (!enabledModules.has(modId)) return true;
    return enabledModules.get(modId) === true;
  }

  function ensureModuleMount(m) {
    const id = parseModuleHash(m && m.id);
    if (!id || dynamicMounted.has(id)) return;
    if (document.querySelector(`.module-tab[data-module="${id}"]`)) {
      dynamicMounted.add(id);
      return;
    }
    if (!isSafeModuleAssetUrl(m.scriptUrl)) return;

    const nav = document.querySelector('.module-nav');
    const container = document.querySelector('.app-container');
    const footer = document.querySelector('.app-footer');
    if (!nav || !container || !footer) return;

    dynamicMounted.add(id);

    const btn = document.createElement('button');
    btn.id = `tab-${id}`;
    btn.className = 'module-tab';
    btn.type = 'button';
    btn.dataset.module = id;
    const span = document.createElement('span');
    span.textContent = m.name || id;
    btn.appendChild(span);
    btn.addEventListener('click', () => {
      switchTab(id);
    });
    nav.appendChild(btn);

    const view = document.createElement('main');
    view.id = `view-${id}`;
    view.className = 'app-main module-view hidden';
    container.insertBefore(view, footer);

    if (isSafeModuleAssetUrl(m.styleUrl)) {
      const link = document.createElement('link');
      link.rel = 'stylesheet';
      link.href = m.styleUrl.trim();
      document.head.appendChild(link);
    }

    const script = document.createElement('script');
    script.src = m.scriptUrl.trim();
    script.onload = () => {
      const mod = registeredModules.get(id);
      if (mod && isModuleEnabled(id)) {
        if (typeof mod.onInit === 'function') mod.onInit();
        if (activeModuleId === id && typeof mod.onActivate === 'function') mod.onActivate();
      }
    };
    document.body.appendChild(script);
  }

  function applyModuleAvailability(modulesMeta) {
    if (!Array.isArray(modulesMeta)) return;
    modulesMeta.forEach(m => {
      if (!m || !m.id) return;
      enabledModules.set(m.id, m.enabled !== false);
      if (m.enabled !== false) {
        ensureModuleMount(m);
      }
      const tab = document.querySelector(`.module-tab[data-module="${m.id}"]`);
      if (tab) tab.classList.toggle('hidden', !isModuleEnabled(m.id));
    });

    // A tab bar with a single tab is noise: show it only when there is a choice.
    const nav = document.querySelector('.module-nav');
    if (nav) {
      const visibleTabs = nav.querySelectorAll('.module-tab:not(.hidden)').length;
      nav.classList.toggle('hidden', visibleTabs <= 1);
    }

    if (!hashAppliedOnBoot) {
      hashAppliedOnBoot = true;
      const hashMod = parseModuleHash(window.location.hash);
      if (hashMod && isModuleEnabled(hashMod) && document.querySelector(`.module-tab[data-module="${hashMod}"]`)) {
        switchTab(hashMod, { updateHash: false });
      }
    }

    if (!isModuleEnabled(activeModuleId)) {
      const firstEnabled = modulesMeta.find(m => m && m.id && m.enabled !== false);
      if (firstEnabled) {
        switchTab(firstEnabled.id);
      }
    }
  }

  // showMenu opens the shared pop-up menu at (x, y) with items
  // [{ label, onSelect, danger, disabled, title }] and the string 'divider'.
  // A click outside, Escape, or choosing an item closes it.
  function showMenu(x, y, items) {
    const menu = document.getElementById('context-menu');
    if (!menu) return;
    const fragment = document.createDocumentFragment();
    (items || []).forEach(item => {
      if (item === 'divider') {
        const d = document.createElement('div');
        d.className = 'menu-divider';
        fragment.appendChild(d);
        return;
      }
      const el = document.createElement('button');
      el.type = 'button';
      el.className = 'menu-item' + (item.danger ? ' danger' : '');
      el.setAttribute('role', 'menuitem');
      el.textContent = item.label;
      if (item.title) el.title = item.title;
      el.disabled = Boolean(item.disabled);
      el.addEventListener('click', (e) => {
        e.stopPropagation();
        hideMenu();
        if (!item.disabled && typeof item.onSelect === 'function') item.onSelect();
      });
      fragment.appendChild(el);
    });
    menu.replaceChildren(fragment);
    menu.style.left = x + 'px';
    menu.style.top = y + 'px';
    menu.classList.remove('hidden');
    const rect = menu.getBoundingClientRect();
    const margin = 8;
    const maxX = Math.max(margin, window.innerWidth - rect.width - margin);
    const maxY = Math.max(margin, window.innerHeight - rect.height - margin);
    menu.style.left = Math.max(margin, Math.min(x, maxX)) + 'px';
    menu.style.top = Math.max(margin, Math.min(y, maxY)) + 'px';
    const first = menu.querySelector('.menu-item:not(:disabled)');
    if (first) first.focus({ preventScroll: true });
  }

  // showMenuBelow opens the menu under anchor, right-aligned with it.
  function showMenuBelow(anchor, items) {
    const rect = anchor.getBoundingClientRect();
    showMenu(rect.right, rect.bottom + 6, items);
    const menu = document.getElementById('context-menu');
    if (menu) {
      const w = menu.getBoundingClientRect().width;
      menu.style.left = Math.max(8, rect.right - w) + 'px';
    }
  }

  function hideMenu() {
    const menu = document.getElementById('context-menu');
    if (menu) menu.classList.add('hidden');
  }

  // addSettingsRow lets a module add a row to the Settings dialog: a label, a
  // short description and a button. Returns the button.
  function addSettingsRow({ label, description, buttonText, onClick }) {
    const host = document.getElementById('settings-sections');
    if (!host) return null;
    const row = document.createElement('div');
    row.className = 'settings-row';
    const text = document.createElement('div');
    text.className = 'settings-text';
    const l = document.createElement('span');
    l.className = 'settings-label';
    l.textContent = label;
    text.appendChild(l);
    if (description) {
      const d = document.createElement('span');
      d.className = 'settings-description';
      d.textContent = description;
      text.appendChild(d);
    }
    row.appendChild(text);
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'btn btn-secondary';
    btn.textContent = buttonText;
    btn.addEventListener('click', () => {
      const modal = document.getElementById('settings-modal');
      if (modal) modal.classList.add('hidden');
      onClick();
    });
    row.appendChild(btn);
    host.appendChild(row);
    return btn;
  }

  const shellAPI = {
    apiFetch,
    createSvg,
    showMenu,
    showMenuBelow,
    hideMenu,
    addSettingsRow,
    registerModule,
    isModuleEnabled,
    switchTab,
    isProcessing: () => isServerProcessing,
    setClientStatus: () => {},
    runAction: async () => false,
    openModal: () => {},
    closeModal: () => {},
    showModalError: () => {},
    pollStatus: () => {}
  };

  root.ChemDesktopShell = shellAPI;

  document.addEventListener('DOMContentLoaded', () => {
    const themeChoice = document.getElementById('theme-choice');
    const appFooter = document.getElementById('app-footer');
    const exportBtn = document.getElementById('export-btn');
    const importBtn = document.getElementById('import-btn');
    const settingsBtn = document.getElementById('settings-btn');
    const settingsModal = document.getElementById('settings-modal');
    const settingsFeedback = document.getElementById('settings-feedback');
    const settingsCloseBtn = document.getElementById('settings-close-btn');
    const loginGate = document.getElementById('login-gate');
    const loginGateForm = document.getElementById('login-gate-form');
    const loginGateInput = document.getElementById('login-gate-input');
    const loginGateError = document.getElementById('login-gate-error');
    const loginGateSubmit = document.getElementById('login-gate-submit');
    const headerBrand = document.querySelector('.header-left');

    const progressBarContainer = document.getElementById('progress-bar-container');
    const progressText = document.getElementById('progress-text');
    const progressPercent = document.getElementById('progress-percent');
    const progressBar = document.getElementById('progress-bar');
    const statusMessage = document.getElementById('status-message');

    const modalContainer = document.getElementById('modal-container');
    const modalTitle = document.getElementById('modal-title');
    const modalDesc = document.getElementById('modal-desc');
    const modalTextarea = document.getElementById('modal-textarea');
    const modalError = document.getElementById('modal-error');
    const modalCancelBtn = document.getElementById('modal-cancel-btn');
    const modalConfirmBtn = document.getElementById('modal-confirm-btn');

    const versionPill = document.getElementById('version-pill');
    const updateModal = document.getElementById('update-modal');
    const updateModalSummary = document.getElementById('update-modal-summary');
    const updateModalDetail = document.getElementById('update-modal-detail');
    const updateError = document.getElementById('update-error');
    const updateToggleBtn = document.getElementById('update-toggle-btn');
    const updateReleaseBtn = document.getElementById('update-release-btn');
    const updateCheckBtn = document.getElementById('update-check-btn');
    const updateCloseBtn = document.getElementById('update-close-btn');

    // Theme: "light", "dark" or "system" (follow the OS, live).
    const prefersLight = window.matchMedia ? window.matchMedia('(prefers-color-scheme: light)') : null;
    let themeMode = 'system';
    function applyTheme(mode) {
      themeMode = ['light', 'dark', 'system'].includes(mode) ? mode : 'system';
      const light = themeMode === 'light' || (themeMode === 'system' && Boolean(prefersLight && prefersLight.matches));
      document.body.classList.toggle('light', light);
      if (themeChoice) {
        themeChoice.querySelectorAll('[data-theme-mode]').forEach(b => {
          b.setAttribute('aria-checked', String(b.dataset.themeMode === themeMode));
        });
      }
    }
    if (prefersLight && typeof prefersLight.addEventListener === 'function') {
      prefersLight.addEventListener('change', () => { if (themeMode === 'system') applyTheme('system'); });
    }
    applyTheme('system'); // until the first status arrives: no light/dark flash

    // The footer shows only while there is something to say: a running task, or
    // a message other than the idle "Ready".
    function syncFooter() {
      if (!appFooter) return;
      const text = (statusMessage.textContent || '').trim();
      const busy = !progressBarContainer.classList.contains('hidden');
      appFooter.classList.toggle('hidden', !busy && (text === '' || text === 'Ready'));
    }

    function setClientStatus(msg) {
      clientStatusText = msg;
      clientStatusExpiresAt = Date.now() + 10000;
      clientStatusBaseSeq = lastServerStatusSeq;
      statusMessage.textContent = msg;
      syncFooter();
    }

    async function runAction(url, options = { method: 'POST' }, fallbackMsg = 'Request failed') {
      try {
        const r = await apiFetch(url, options);
        if (!r.ok) {
          const errText = (await r.text()).trim();
          setClientStatus(errText || fallbackMsg);
          return false;
        }
        return true;
      } catch {
        setClientStatus(fallbackMsg);
        return false;
      }
    }

    function showModalError(msg) {
      modalError.textContent = msg;
      modalError.classList.remove('hidden');
    }

    function clearModalError() {
      modalError.textContent = '';
      modalError.classList.add('hidden');
    }

    function openModal({ action, title, desc, showTextarea, confirmText, initialValue, readOnly, hideConfirm, onConfirm }) {
      activeModalAction = action;
      customModalHandler = typeof onConfirm === 'function' ? onConfirm : null;
      modalTitle.textContent = title;
      modalDesc.textContent = desc;
      modalConfirmBtn.textContent = confirmText || 'Confirm';
      modalConfirmBtn.classList.toggle('hidden', Boolean(hideConfirm));
      modalCancelBtn.textContent = hideConfirm ? 'Close' : 'Cancel';
      modalTextarea.classList.toggle('hidden', !showTextarea);
      modalTextarea.value = initialValue || '';
      modalTextarea.readOnly = Boolean(readOnly);
      clearModalError();
      modalConfirmBtn.disabled = false;
      modalContainer.classList.remove('hidden');
      if (showTextarea) {
        modalTextarea.focus();
        if (readOnly) modalTextarea.select();
      } else if (hideConfirm) {
        modalCancelBtn.focus();
      } else {
        modalConfirmBtn.focus();
      }
    }

    function closeModal() {
      activeModalAction = null;
      customModalHandler = null;
      clearModalError();
      modalConfirmBtn.disabled = false;
      modalConfirmBtn.classList.remove('hidden');
      modalConfirmBtn.textContent = 'Confirm';
      modalCancelBtn.textContent = 'Cancel';
      modalTextarea.value = '';
      modalTextarea.readOnly = false;
      modalContainer.classList.add('hidden');
    }

    function renderVersionPill(appVer, updInfo) {
      const view = computeVersionPillState(appVer, updInfo);
      currentReleaseUrl = view.releaseUrl;
      currentUpdateDisabled = view.disabled;

      if (headerBrand) {
        headerBrand.title = `ChemDesktop ${view.label}`;
      }
      if (versionPill) {
        versionPill.textContent = view.label;
        versionPill.title = view.title;
        versionPill.classList.remove('version-outdated', 'version-unpatched', 'version-disabled');
        if (view.pillClass) {
          versionPill.classList.add(view.pillClass);
        }
      }
      if (updateModalSummary) updateModalSummary.textContent = view.summary;
      if (updateModalDetail) updateModalDetail.textContent = view.detail;
      if (updateReleaseBtn) updateReleaseBtn.classList.toggle('hidden', !view.showReleaseLink);
      if (updateToggleBtn) {
        updateToggleBtn.textContent = view.disabled ? 'Re-enable Auto-Check' : 'Disable Auto-Check';
      }
    }

    function handleStatusPayload(data) {
      latestAppVersion = data.appVersion || data.version || latestAppVersion;
      if (data.update !== undefined) {
        latestUpdateInfo = data.update;
      }
      renderVersionPill(latestAppVersion, latestUpdateInfo);
      applyModuleAvailability(data.modules);

      applyTheme(data.themeMode || (data.theme ? 'dark' : 'light'));

      isServerProcessing = Boolean(data.isProcessing);

      if (typeof data.statusSeq === 'number' && data.statusSeq !== lastServerStatusSeq) {
        lastServerStatusSeq = data.statusSeq;
        clientStatusText = '';
        clientStatusExpiresAt = 0;
      }
      if (clientStatusText && Date.now() < clientStatusExpiresAt && clientStatusBaseSeq === lastServerStatusSeq) {
        statusMessage.textContent = clientStatusText;
      } else {
        clientStatusText = '';
        clientStatusExpiresAt = 0;
        statusMessage.textContent = data.statusText || 'Ready';
      }

      if (data.isProcessing) {
        progressBarContainer.classList.remove('hidden');
        progressText.textContent = data.statusText || 'Processing...';
        const pct = Math.max(0, Math.min(100, data.progressPct || 0));
        progressPercent.textContent = Math.round(pct) + '%';
        progressBar.style.width = pct + '%';
      } else {
        progressBarContainer.classList.add('hidden');
      }
      syncFooter();

      const revisionChanged = typeof data.revision === 'number' && data.revision !== lastRevision;
      if (revisionChanged) {
        lastRevision = data.revision;
      }

      for (const mod of registeredModules.values()) {
        if (!isModuleEnabled(mod.id)) continue;
        if (typeof mod.onStatus === 'function') {
          mod.onStatus(data);
        }
        if (revisionChanged && typeof mod.onRevision === 'function') {
          mod.onRevision();
        }
      }
    }

    function pollStatus() {
      return apiFetch('/api/core/status')
        .then(r => {
          if (!r.ok) {
            const err = new Error('Status request failed');
            err.status = r.status;
            throw err;
          }
          return r.json();
        })
        .then(handleStatusPayload)
        .catch(err => {
          clientStatusText = '';
          clientStatusExpiresAt = 0;
          if (err && (err.status === 401 || err.status === 429)) {
            statusMessage.textContent = 'Not logged in';
          } else {
            statusMessage.textContent = 'ChemDesktop is not reachable. Is it still running?';
          }
          syncFooter();
        });
    }

    shellAPI.setClientStatus = setClientStatus;
    shellAPI.runAction = runAction;
    shellAPI.openModal = openModal;
    shellAPI.closeModal = closeModal;
    shellAPI.showModalError = showModalError;
    shellAPI.pollStatus = pollStatus;

    document.querySelectorAll('.module-tab').forEach(btn => {
      btn.addEventListener('click', () => {
        switchTab(btn.dataset.module);
      });
    });

    window.addEventListener('hashchange', () => {
      const hashMod = parseModuleHash(window.location.hash);
      if (hashMod && isModuleEnabled(hashMod) && document.querySelector(`.module-tab[data-module="${hashMod}"]`)) {
        switchTab(hashMod, { updateHash: false });
      }
    });

    if (themeChoice) {
      themeChoice.addEventListener('click', async (e) => {
        const btn = e.target.closest('[data-theme-mode]');
        if (!btn) return;
        const mode = btn.dataset.themeMode;
        applyTheme(mode); // at once; the server confirms on the next status poll
        const ok = await runAction('/api/core/theme', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ mode })
        }, 'Failed to update theme');
        if (ok) pollStatus();
      });
    }

    function setSettingsFeedback(msg) {
      if (!settingsFeedback) return;
      settingsFeedback.textContent = msg || '';
      settingsFeedback.classList.toggle('hidden', !msg);
    }

    function openSettingsModal() {
      if (!settingsModal) return;
      setSettingsFeedback('');
      settingsModal.classList.remove('hidden');
      const current = themeChoice && themeChoice.querySelector('[aria-checked="true"]');
      if (current) current.focus(); else if (exportBtn) exportBtn.focus();
    }

    function closeSettingsModal() {
      if (!settingsModal) return;
      setSettingsFeedback('');
      settingsModal.classList.add('hidden');
    }

    document.addEventListener('click', (e) => {
      const menu = document.getElementById('context-menu');
      if (menu && !menu.contains(e.target)) hideMenu();
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') hideMenu();
    });
    window.addEventListener('blur', hideMenu);

    if (settingsBtn) settingsBtn.addEventListener('click', openSettingsModal);
    if (settingsCloseBtn) settingsCloseBtn.addEventListener('click', closeSettingsModal);
    if (settingsModal) {
      settingsModal.addEventListener('click', (e) => {
        if (e.target === settingsModal) closeSettingsModal();
      });
      settingsModal.addEventListener('keydown', (e) => {
        if (e.key === 'Escape') closeSettingsModal();
      });
    }

    if (exportBtn) {
      exportBtn.addEventListener('click', async () => {
        let jsonText = '';
        try {
          const r = await apiFetch('/api/core/settings/export');
          if (!r.ok) {
            const errText = (await r.text()).trim();
            setClientStatus(errText || 'Failed to export settings');
            setSettingsFeedback(errText || 'Failed to export settings');
            return;
          }
          jsonText = JSON.stringify(await r.json(), null, 2);
        } catch {
          setClientStatus('Failed to export settings');
          setSettingsFeedback('Failed to export settings');
          return;
        }

        try {
          if (navigator.clipboard && navigator.clipboard.writeText) {
            await navigator.clipboard.writeText(jsonText);
            setClientStatus('Portable settings copied to clipboard');
            setSettingsFeedback('Settings copied to clipboard. Use Paste Settings on the other machine.');
            return;
          }
        } catch {
          // Fallback to modal below.
        }

        closeSettingsModal();
        openModal({
          action: 'export-fallback',
          title: 'Copy Settings (JSON)',
          desc: 'Clipboard access was unavailable. Press Ctrl+C (Cmd+C on macOS) to copy your portable settings:',
          showTextarea: true,
          initialValue: jsonText,
          readOnly: true,
          hideConfirm: true
        });
      });
    }

    if (importBtn) {
      importBtn.addEventListener('click', async () => {
        let clipText = '';
        try {
          if (navigator.clipboard && navigator.clipboard.readText) {
            clipText = await navigator.clipboard.readText();
          }
        } catch {
          // Allow manual paste.
        }

        closeSettingsModal();
        openModal({
          action: 'import-settings',
          title: 'Import Settings (JSON)',
          desc: 'Paste settings JSON copied from another ChemDesktop instance:',
          showTextarea: true,
          confirmText: 'Import Settings',
          initialValue: clipText
        });
      });
    }

    modalCancelBtn.addEventListener('click', () => {
      if (!modalConfirmBtn.disabled) closeModal();
    });

    modalContainer.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && !modalConfirmBtn.disabled) {
        closeModal();
      } else if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && e.target === modalTextarea && activeModalAction === 'import-settings') {
        e.preventDefault();
        modalConfirmBtn.click();
      }
    });

    modalConfirmBtn.addEventListener('click', async () => {
      if (modalConfirmBtn.disabled) return;
      clearModalError();

      if (customModalHandler) {
        modalConfirmBtn.disabled = true;
        try {
          await customModalHandler();
        } finally {
          modalConfirmBtn.disabled = false;
        }
        return;
      }

      if (activeModalAction === 'import-settings') {
        const raw = modalTextarea.value.trim();
        if (!raw) {
          showModalError('Settings JSON cannot be empty');
          modalTextarea.focus();
          return;
        }
        try {
          JSON.parse(raw);
        } catch {
          showModalError('Invalid JSON format');
          modalTextarea.focus();
          return;
        }

        modalConfirmBtn.disabled = true;
        try {
          const r = await apiFetch('/api/core/settings/import', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: raw
          });
          if (!r.ok) {
            const msg = (await r.text()).trim() || 'Settings import failed';
            showModalError(msg);
            setClientStatus(msg);
            return;
          }
          const res = await r.json();
          closeModal();
          pollStatus();
          const appliedCount = Array.isArray(res.appliedHandlers) ? res.appliedHandlers.length : 0;
          const skippedKeys = res.skippedHandlers ? Object.keys(res.skippedHandlers) : [];
          if (skippedKeys.length > 0) {
            setClientStatus(`Settings imported (${appliedCount} applied, ${skippedKeys.length} skipped: ${skippedKeys.join(', ')})`);
          } else {
            setClientStatus(`Settings imported (${appliedCount} handler${appliedCount === 1 ? '' : 's'} applied)`);
          }
        } catch {
          showModalError('Settings import failed');
          setClientStatus('Settings import failed');
        } finally {
          modalConfirmBtn.disabled = false;
        }
      }
    });

    // Update modal wiring
    function clearUpdateError() {
      if (!updateError) return;
      updateError.textContent = '';
      updateError.classList.add('hidden');
    }

    function showUpdateError(msg) {
      if (!updateError) return;
      updateError.textContent = msg;
      updateError.classList.remove('hidden');
    }

    function openUpdateModal() {
      clearUpdateError();
      renderVersionPill(latestAppVersion, latestUpdateInfo);
      if (updateModal) updateModal.classList.remove('hidden');
    }

    function closeUpdateModal() {
      clearUpdateError();
      if (updateModal) updateModal.classList.add('hidden');
    }

    if (versionPill) versionPill.addEventListener('click', openUpdateModal);
    if (updateCloseBtn) updateCloseBtn.addEventListener('click', closeUpdateModal);
    if (updateModal) {
      updateModal.addEventListener('click', (e) => {
        if (e.target === updateModal) closeUpdateModal();
      });
    }
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && updateModal && !updateModal.classList.contains('hidden')) {
        closeUpdateModal();
      }
    });

    if (updateReleaseBtn) {
      updateReleaseBtn.addEventListener('click', () => {
        if (currentReleaseUrl) {
          window.open(currentReleaseUrl, '_blank', 'noopener,noreferrer');
        }
      });
    }

    if (updateCheckBtn) {
      updateCheckBtn.addEventListener('click', async () => {
        if (updateCheckBtn.disabled) return;
        clearUpdateError();
        updateCheckBtn.disabled = true;
        try {
          const resp = await apiFetch('/api/core/update/check', { method: 'POST' });
          if (!resp.ok) {
            showUpdateError('Update check failed');
            return;
          }
          latestUpdateInfo = await resp.json();
          renderVersionPill(latestAppVersion, latestUpdateInfo);
        } catch {
          showUpdateError('Update check failed');
        } finally {
          updateCheckBtn.disabled = false;
        }
      });
    }

    if (updateToggleBtn) {
      updateToggleBtn.addEventListener('click', async () => {
        if (updateToggleBtn.disabled) return;
        clearUpdateError();
        updateToggleBtn.disabled = true;
        try {
          const resp = await apiFetch('/api/core/update/settings', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ disabled: !currentUpdateDisabled })
          });
          if (!resp.ok) {
            showUpdateError('Failed to save update preference');
            return;
          }
          latestUpdateInfo = await resp.json();
          renderVersionPill(latestAppVersion, latestUpdateInfo);
        } catch {
          showUpdateError('Failed to save update preference');
        } finally {
          updateToggleBtn.disabled = false;
        }
      });
    }

    // Login gate: shown whenever the server rejects this tab's session.
    function showLoginGateError(msg) {
      loginGateError.textContent = msg;
      loginGateError.classList.toggle('hidden', !msg);
    }

    function syncLoginGateSubmit() {
      loginGateSubmit.disabled = !normalizeAccessToken(loginGateInput.value);
    }

    // Where session.token lives (os.UserConfigDir()/ChemDesktop), for this OS.
    const tokenDirEl = document.getElementById('login-gate-token-dir');
    if (tokenDirEl) {
      const platform = ((navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || '').toLowerCase();
      if (platform.startsWith('win')) tokenDirEl.textContent = '%APPDATA%\\ChemDesktop';
      else if (platform.startsWith('mac')) tokenDirEl.textContent = '~/Library/Application Support/ChemDesktop';
      else tokenDirEl.textContent = '~/.config/ChemDesktop';
    }

    function openLoginGate() {
      // Already open: keep what the user has typed so far.
      if (!loginGate.classList.contains('hidden')) return;
      // Close every other dialog: the gate replaces them until the user logs in.
      document.querySelectorAll('.modal-container').forEach(el => {
        if (el !== loginGate) el.classList.add('hidden');
      });
      showLoginGateError('');
      loginGateInput.value = '';
      syncLoginGateSubmit();
      loginGate.classList.remove('hidden');
      loginGateInput.focus();
    }

    function closeLoginGate() {
      loginGate.classList.add('hidden');
      loginGateInput.value = '';
      showLoginGateError('');
    }

    let lockTimer = null;
    function lockLoginGate(seconds) {
      clearInterval(lockTimer);
      let remaining = Math.max(1, Math.ceil(seconds));
      loginGateInput.disabled = true;
      loginGateSubmit.disabled = true;
      const tick = () => {
        if (remaining <= 0) {
          clearInterval(lockTimer);
          loginGateInput.disabled = false;
          showLoginGateError('');
          syncLoginGateSubmit();
          loginGateInput.focus();
          return;
        }
        showLoginGateError(`Too many failed logins from this computer, so logging in is paused for ${remaining} s. ` +
          'If another ChemDesktop tab is open from before a restart, close it.');
        remaining -= 1;
      };
      tick();
      lockTimer = setInterval(tick, 1000);
    }

    async function afterLogin() {
      closeLoginGate();
      await pollStatus();
      for (const mod of registeredModules.values()) {
        if (isModuleEnabled(mod.id) && typeof mod.onRevision === 'function') {
          mod.onRevision();
        }
      }
    }

    // Spaces instead of dashes are the natural typing mistake: fix them as the user types.
    loginGateInput.addEventListener('input', () => {
      const pos = loginGateInput.selectionStart;
      loginGateInput.value = loginGateInput.value.replace(/[ _]/g, '-');
      loginGateInput.setSelectionRange(pos, pos);
      showLoginGateError('');
      syncLoginGateSubmit();
    });

    loginGateForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      const token = normalizeAccessToken(loginGateInput.value);
      if (!token || loginGateSubmit.disabled) return;
      loginGateSubmit.disabled = true;
      loginGateSubmit.textContent = 'Logging in…';
      const { result, retryAfter } = await exchangeToken(token);
      loginGateSubmit.textContent = 'Log In';
      if (result === 'ok') {
        announceLogin();
        await afterLogin();
        return;
      }
      syncLoginGateSubmit();
      if (result === 'locked') {
        lockLoginGate(retryAfter);
      } else if (result === 'offline') {
        showLoginGateError('ChemDesktop is not reachable. Is it still running?');
      } else {
        showLoginGateError('That token is not valid. It changes every time ChemDesktop starts.');
        loginGateInput.select();
      }
    });

    // All ChemDesktop tabs share one session cookie. A tab left open from before a
    // restart (often reopened by the browser itself) shows the login gate, and
    // would keep showing it after another tab, e.g. the one a double-click opens,
    // has logged in. So a login is announced to the other tabs, and a tab showing
    // the gate re-checks its session then, and when it gets focus again.
    const sessionChannel = typeof BroadcastChannel === 'function' ? new BroadcastChannel('chemdesktop-session') : null;

    function announceLogin() {
      if (sessionChannel) sessionChannel.postMessage('logged-in');
    }

    // A re-check from a tab whose cookie really is stale counts as a failed login,
    // and the server's budget (10 a minute) is shared by every tab on 127.0.0.1.
    // So all ChemDesktop tabs together re-check at most once per
    // RECHECK_MIN_INTERVAL_MS, using a timestamp shared through localStorage: at
    // most 6 failures a minute however many stale tabs gain focus. A request
    // inside the window is postponed to its end, not dropped. After a login
    // announced by another tab the shared cookie is valid, so that re-check
    // cannot fail and goes ahead at once.
    const RECHECK_MIN_INTERVAL_MS = 10000;
    const RECHECK_STORAGE_KEY = 'chemdesktop.lastRecheckAt';
    let lastRecheckAt = 0; // fallback when localStorage is unavailable
    let recheckTimer = null;

    function sharedLastRecheckAt() {
      try {
        const v = Number(localStorage.getItem(RECHECK_STORAGE_KEY));
        return Number.isFinite(v) ? Math.max(v, lastRecheckAt) : lastRecheckAt;
      } catch {
        return lastRecheckAt;
      }
    }

    function markRecheck(now) {
      lastRecheckAt = now;
      try {
        localStorage.setItem(RECHECK_STORAGE_KEY, String(now));
      } catch {
        // Private mode or storage disabled: this tab's own throttle still applies.
      }
    }

    function requestRecheck(loginAnnounced = false) {
      if (!sessionLost) return;
      if (loginAnnounced) {
        recheckSession(false);
        return;
      }
      const wait = sharedLastRecheckAt() + RECHECK_MIN_INTERVAL_MS - Date.now();
      if (wait <= 0) {
        recheckSession(true);
      } else if (!recheckTimer) {
        recheckTimer = setTimeout(() => {
          recheckTimer = null;
          requestRecheck(); // another tab may have taken the slot meanwhile
        }, wait);
      }
    }

    let recheckInFlight = false;
    async function recheckSession(counted) {
      // Skip while logged in, while a check runs, and during a lockout countdown.
      if (!sessionLost || recheckInFlight || loginGateInput.disabled) return;
      recheckInFlight = true;
      if (counted) markRecheck(Date.now());
      sessionLost = false;
      try {
        // A 401 here sets sessionLost again and leaves the gate open.
        const r = await apiFetch('/api/core/status');
        if (r.ok) await afterLogin();
      } catch {
        sessionLost = true;
      } finally {
        recheckInFlight = false;
      }
    }

    if (sessionChannel) {
      sessionChannel.addEventListener('message', (e) => {
        if (e.data === 'logged-in') requestRecheck(true);
      });
    }
    window.addEventListener('focus', () => requestRecheck());
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden) requestRecheck();
    });

    onSessionLost = (lockedForSeconds) => {
      openLoginGate();
      if (lockedForSeconds > 0) lockLoginGate(lockedForSeconds);
    };

    async function bootstrap() {
      const token = extractTokenFromSearch(window.location.search);
      if (token) {
        // Remove the token from the address bar either way: it must not linger in
        // history or bookmarks, and a stale one is useless after a restart.
        const cleanUrl = new URL(window.location.href);
        cleanUrl.searchParams.delete('token');
        window.history.replaceState({}, document.title, cleanUrl.pathname + cleanUrl.search + cleanUrl.hash);
        const { result } = await exchangeToken(token);
        if (result === 'ok') announceLogin();
      }

      await pollStatus();

      for (const mod of registeredModules.values()) {
        if (isModuleEnabled(mod.id) && typeof mod.onInit === 'function') {
          mod.onInit();
        }
      }

      setInterval(() => {
        if (!document.hidden && !sessionLost) pollStatus();
      }, 500);

      document.addEventListener('visibilitychange', () => {
        if (!document.hidden) {
          pollStatus();
          const mod = registeredModules.get(activeModuleId);
          if (mod && isModuleEnabled(mod.id) && typeof mod.onActivate === 'function') {
            mod.onActivate();
          }
        }
      });
    }

    bootstrap();
  });
})(typeof globalThis !== 'undefined' ? globalThis : this);
