// ChemDesktop Core Shell: session auth exchange, /api/core/status polling,
// module tabs, theme, update pill/modal, portable settings export/import, and SVG helpers.
(function (root) {
  'use strict';

  const {
    extractTokenFromSearch,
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
  let latestAppVersion = '0.1.0';
  let latestUpdateInfo = null;
  let currentReleaseUrl = '';
  let currentUpdateDisabled = false;
  let activeModalAction = null;
  let customModalHandler = null;

  // Set once the server rejects this page's session (401/429), e.g. after ChemDesktop
  // restarted and this tab still holds the previous run's cookie. The session cannot
  // recover without a fresh ?token= link, so the page stops calling the API instead of
  // polling with dead credentials.
  let sessionLost = false;
  const SESSION_LOST_STATUSES = new Set([401, 429]);

  async function apiFetch(url, options = {}) {
    if (sessionLost) {
      return new Response('Session expired — reopen ChemDesktop', { status: 401 });
    }
    const opts = Object.assign({}, options);
    const headers = Object.assign({ 'X-Requested-With': 'ChemDesktop' }, opts.headers || {});
    opts.headers = headers;
    const resp = await fetch(url, opts);
    if (SESSION_LOST_STATUSES.has(resp.status)) {
      sessionLost = true;
    }
    return resp;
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

    if (iconType === 'folder') {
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

  const shellAPI = {
    apiFetch,
    createSvg,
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
    const themeBtn = document.getElementById('theme-btn');
    const themeBtnLabel = document.getElementById('theme-btn-label');
    const exportBtn = document.getElementById('export-btn');
    const importBtn = document.getElementById('import-btn');
    const settingsBtn = document.getElementById('settings-btn');
    const settingsModal = document.getElementById('settings-modal');
    const settingsFeedback = document.getElementById('settings-feedback');
    const settingsCloseBtn = document.getElementById('settings-close-btn');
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

    function setClientStatus(msg) {
      clientStatusText = msg;
      clientStatusExpiresAt = Date.now() + 10000;
      clientStatusBaseSeq = lastServerStatusSeq;
      statusMessage.textContent = msg;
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

      document.body.classList.toggle('light', !data.theme);
      if (themeBtnLabel) themeBtnLabel.textContent = data.theme ? 'Switch to Light' : 'Switch to Dark';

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
            statusMessage.textContent = 'Session expired — reopen ChemDesktop from the tray, or run chemdesktop again';
          } else {
            statusMessage.textContent = 'Server Disconnected';
          }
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

    if (themeBtn) {
      themeBtn.addEventListener('click', async () => {
        const isDarkNow = !document.body.classList.contains('light');
        const ok = await runAction('/api/core/theme', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ isDark: !isDarkNow })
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
      if (exportBtn) exportBtn.focus();
    }

    function closeSettingsModal() {
      if (!settingsModal) return;
      setSettingsFeedback('');
      settingsModal.classList.add('hidden');
    }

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

    async function bootstrap() {
      const token = extractTokenFromSearch(window.location.search);
      if (token) {
        try {
          const resp = await apiFetch('/api/core/auth/exchange', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ token })
          });
          if (resp.ok) {
            const cleanUrl = new URL(window.location.href);
            cleanUrl.searchParams.delete('token');
            window.history.replaceState({}, document.title, cleanUrl.pathname + cleanUrl.search + cleanUrl.hash);
          }
        } catch {
          // Fall through; pollStatus reports session state.
        }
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
