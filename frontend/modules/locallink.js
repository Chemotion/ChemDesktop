// LocalLink Frontend Module: local file tree, upload/scan/clear actions, and Default Applications modal.
(function (root) {
  'use strict';

  const {
    getFileExtension,
    getFileIconInfo,
    computeExpirationBadge,
    parseArgsString,
    unquotePath,
    formatArgsString,
    unwrapHandlersResponse,
    formatElnPath,
    displayOrigin,
    fileStatus,
    countUploads,
    formatRelativeTime
  } = root.ChemDesktopHelpers;

  const shell = root.ChemDesktopShell;

  const COLLAPSED_KEY = 'chemdesktop.locallink.collapsed';

  document.addEventListener('DOMContentLoaded', () => {
    const uploadBtn = document.getElementById('upload-btn');
    const uploadBtnLabel = document.getElementById('upload-btn-label');
    const moreBtn = document.getElementById('files-more-btn');
    const summaryChip = document.getElementById('files-summary');
    const expiredNotice = document.getElementById('expired-notice');

    const viewport = document.getElementById('files-viewport');
    const treeContainer = document.getElementById('tree-container');
    const emptyState = document.getElementById('empty-state');

    const handlersModal = document.getElementById('handlers-modal');
    const handlersList = document.getElementById('handlers-list');
    const handlerExtInput = document.getElementById('handler-ext-input');
    const handlerExecInput = document.getElementById('handler-exec-input');
    const handlerArgsInput = document.getElementById('handler-args-input');
    const handlersError = document.getElementById('handlers-error');
    const handlersCloseBtn = document.getElementById('handlers-close-btn');
    const handlersSaveBtn = document.getElementById('handlers-save-btn');

    let activeFile = null;
    let lastGroups = [];
    let counts = { total: 0, ready: 0, expired: 0 };

    const collapsed = new Set((() => {
      try { return JSON.parse(localStorage.getItem(COLLAPSED_KEY) || '[]'); } catch { return []; }
    })());
    function toggleCollapsed(key) {
      if (collapsed.has(key)) collapsed.delete(key); else collapsed.add(key);
      try { localStorage.setItem(COLLAPSED_KEY, JSON.stringify([...collapsed])); } catch { /* private mode */ }
      renderTree(lastGroups);
    }

    const nowSec = () => Math.floor(Date.now() / 1000);
    const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;

    // Toolbar: one primary "Upload N edited files" (only when there are any),
    // and a ⋯ menu for the rarely needed actions.
    function syncToolbar() {
      const busy = shell.isProcessing();
      uploadBtn.classList.toggle('hidden', counts.ready === 0);
      uploadBtn.disabled = busy;
      uploadBtnLabel.textContent = counts.ready === 1 ? 'Upload 1 edited file' : `Upload ${counts.ready} edited files`;
      uploadBtn.title = busy ? 'Wait for the current transfer to finish' : 'Upload the edited files back to Chemotion ELN';

      summaryChip.classList.toggle('hidden', counts.total === 0);
      summaryChip.textContent = plural(counts.total, 'file', 'files');

      expiredNotice.classList.toggle('hidden', counts.expired === 0);
      if (counts.expired > 0) {
        expiredNotice.textContent = counts.expired === 1
          ? 'The upload link of 1 edited file has expired, so its changes cannot be uploaded. ' +
            'Open it again from Chemotion ELN to get a new copy with a new link (this copy stays here), then copy your changes into it.'
          : `The upload links of ${counts.expired} edited files have expired, so their changes cannot be uploaded. ` +
            'Open them again from Chemotion ELN to get new copies with new links (these copies stay here), then copy your changes into them.';
      }
    }

    function uploadAll(role) {
      const q = role === 'delete' ? '?role=delete' : '';
      shell.runAction(`/api/modules/locallink/upload-all${q}`, { method: 'POST' }, 'Upload failed');
    }

    function uploadOne(file, role) {
      const q = role === 'delete' ? 'role=delete&' : '';
      shell.runAction(`/api/modules/locallink/upload?${q}fileId=${encodeURIComponent(file.FileId)}`, { method: 'POST' }, 'Upload failed');
    }

    function uploadChoices(onKeep, onDelete) {
      return [
        { label: 'Upload and keep local copies', onSelect: onKeep },
        { label: 'Upload and delete local copies', onSelect: onDelete }
      ];
    }

    // The list scrolls inside its card: fade its lower edge while more is below.
    function syncScrollCue() {
      const more = viewport.scrollHeight - viewport.scrollTop - viewport.clientHeight > 4;
      viewport.classList.toggle('more-below', more);
    }
    viewport.addEventListener('scroll', syncScrollCue, { passive: true });
    window.addEventListener('resize', syncScrollCue);

    function render(groups) {
      lastGroups = Array.isArray(groups) ? groups : [];
      counts = countUploads(lastGroups, nowSec());
      syncToolbar();
      if (counts.total === 0) {
        activeFile = null;
        treeContainer.replaceChildren();
        emptyState.classList.remove('hidden');
      } else {
        emptyState.classList.add('hidden');
        renderTree(lastGroups);
      }
      syncScrollCue();
    }

    function fetchDownloads() {
      shell.apiFetch('/api/modules/locallink/downloads')
        .then(r => {
          if (!r.ok) throw new Error('Downloads request failed');
          return r.json();
        })
        .then(render)
        .catch(() => render([]));
    }

    function createRowActionBtn(iconType, title, extraClass, onClick) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'row-action-btn' + (extraClass ? ' ' + extraClass : '');
      btn.title = title;
      btn.setAttribute('aria-label', title);
      btn.appendChild(shell.createSvg(iconType));
      btn.addEventListener('click', (e) => {
        e.stopPropagation();
        onClick(e, btn);
      });
      btn.addEventListener('dblclick', (e) => e.stopPropagation());
      return btn;
    }

    function openFile(filePath) {
      shell.runAction(`/api/modules/locallink/open?path=${encodeURIComponent(filePath)}`, { method: 'POST' }, 'Failed to open file');
    }

    function openFolder(filePath) {
      shell.runAction(`/api/modules/locallink/open-dir?path=${encodeURIComponent(filePath)}`, { method: 'POST' }, 'Failed to open folder');
    }

    function fileMenuItems(file) {
      const st = fileStatus(file, nowSec());
      const items = [
        { label: 'Open file', onSelect: () => openFile(file.FilePath) },
        { label: 'Open containing folder', onSelect: () => openFolder(file.FilePath) },
        { label: 'Set default application…', onSelect: () => {
          const ext = getFileExtension(file && file.FileName);
          openHandlersModal(ext ? '.' + ext : '');
        } },
        'divider'
      ];
      if (st.uploadable) {
        items.push(...uploadChoices(() => uploadOne(file, ''), () => uploadOne(file, 'delete')), 'divider');
      } else if (st.key === 'expired') {
        items.push({ label: 'Upload link expired', disabled: true, title: st.title }, 'divider');
      }
      items.push(
        { label: 'Duplicate file', onSelect: () => shell.runAction(`/api/modules/locallink/duplicate?fileId=${encodeURIComponent(file.FileId)}`, { method: 'POST' }, 'Duplicate failed') },
        'divider',
        { label: 'Delete file locally', danger: true, onSelect: () => confirmDelete(file, st) }
      );
      return items;
    }

    function confirmDelete(file, st) {
      const doDelete = () => shell.runAction(`/api/modules/locallink/delete?fileId=${encodeURIComponent(file.FileId)}`, { method: 'POST' }, 'Delete failed');
      if (!st.uploadable && st.key !== 'expired') {
        doDelete();
        return;
      }
      shell.openModal({
        action: 'delete-file',
        title: 'Delete edited file?',
        desc: `"${file.FileName}" has changes that are not in Chemotion ELN. Deleting it here loses them.`,
        confirmText: 'Delete',
        onConfirm: async () => {
          shell.closeModal();
          await doDelete();
        }
      });
    }

    function createFileRow(file, isSelected) {
      const st = fileStatus(file, nowSec());
      const row = document.createElement('div');
      row.className = 'file-item' + (isSelected ? ' selected' : '') + ` status-${st.key}`;
      row.dataset.fileId = file.FileId;
      row.title = file.FilePath || file.FileName;

      function selectRow() {
        document.querySelectorAll('.file-item').forEach(r => r.classList.remove('selected'));
        row.classList.add('selected');
        activeFile = file;
      }

      row.addEventListener('click', selectRow);
      row.addEventListener('dblclick', () => openFile(file.FilePath));
      row.addEventListener('contextmenu', (e) => {
        e.preventDefault();
        e.stopPropagation();
        selectRow();
        shell.showMenu(e.clientX, e.clientY, fileMenuItems(file));
      });

      const iconInfo = getFileIconInfo(file.FileName);
      const iconCol = document.createElement('div');
      iconCol.className = 'file-icon-wrapper ' + iconInfo.colorClass;
      iconCol.appendChild(shell.createSvg(iconInfo.iconType));
      row.appendChild(iconCol);

      const detailsCol = document.createElement('div');
      detailsCol.className = 'file-details';

      // The name opens the file: the most common action is one click away.
      const nameBtn = document.createElement('button');
      nameBtn.type = 'button';
      nameBtn.className = 'file-name';
      nameBtn.textContent = file.FileName;
      nameBtn.title = `Open ${file.FileName}`;
      nameBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        selectRow();
        openFile(file.FilePath);
      });
      nameBtn.addEventListener('dblclick', (e) => e.stopPropagation());
      detailsCol.appendChild(nameBtn);

      const metaDiv = document.createElement('div');
      metaDiv.className = 'file-meta';
      const addMeta = (text, title, cls) => {
        const span = document.createElement('span');
        span.textContent = text;
        if (title) span.title = title;
        if (cls) span.className = cls;
        metaDiv.appendChild(span);
      };
      addMeta(file.FileSize || '0 B');
      if (file.FileDownloadTimeStamp) {
        const d = new Date(file.FileDownloadTimeStamp);
        if (!Number.isNaN(d.getTime())) {
          addMeta(`downloaded ${formatRelativeTime(file.FileDownloadTimeStamp)}`, `Downloaded ${d.toLocaleString()}`);
        }
      }
      // Time left to upload, only where there is something to upload.
      if (st.uploadable && file.Exp > 0) {
        const info = computeExpirationBadge(file.Exp, nowSec());
        if (info.className !== 'time-expired') {
          addMeta(`upload link: ${info.text}`, info.title, info.className === 'time-warning' ? 'meta-warning' : '');
        }
      }
      detailsCol.appendChild(metaDiv);
      row.appendChild(detailsCol);

      const right = document.createElement('div');
      right.className = 'file-actions';

      const pill = document.createElement('span');
      pill.className = `status-pill ${st.className}`;
      pill.textContent = st.label;
      pill.title = st.title;
      right.appendChild(pill);

      if (st.uploadable) {
        right.appendChild(createRowActionBtn('upload', 'Upload this file', '', (_e, btn) => {
          selectRow();
          shell.showMenuBelow(btn, uploadChoices(() => uploadOne(file, ''), () => uploadOne(file, 'delete')));
        }));
      }
      right.appendChild(createRowActionBtn('more-vertical', 'More actions', '', (_e, btn) => {
        selectRow();
        shell.showMenuBelow(btn, fileMenuItems(file));
      }));
      row.appendChild(right);
      return row;
    }

    function groupHeader(className, key, iconType, text, count, title) {
      const header = document.createElement('button');
      header.type = 'button';
      header.className = className;
      const isCollapsed = collapsed.has(key);
      header.setAttribute('aria-expanded', String(!isCollapsed));
      if (title) header.title = title;
      const chevron = shell.createSvg('chevron');
      chevron.classList.add('chevron');
      header.appendChild(chevron);
      header.appendChild(shell.createSvg(iconType));
      const label = document.createElement('span');
      label.className = 'group-label';
      label.textContent = text;
      header.appendChild(label);
      const c = document.createElement('span');
      c.className = 'group-count';
      c.textContent = String(count);
      header.appendChild(c);
      header.addEventListener('click', () => toggleCollapsed(key));
      return header;
    }

    function renderTree(groups) {
      const selectedId = activeFile ? activeFile.FileId : null;
      let nextActiveFile = null;
      const fragment = document.createDocumentFragment();
      const addRows = (container, files) => {
        files.forEach(file => {
          const isSelected = selectedId !== null && file.FileId === selectedId;
          if (isSelected) nextActiveFile = file;
          container.appendChild(createFileRow(file, isSelected));
        });
      };

      groups.forEach(g => {
        const rootFiles = Array.isArray(g.files) ? g.files : [];
        const folders = (Array.isArray(g.folders) ? g.folders : []).filter(f => Array.isArray(f.files) && f.files.length > 0);
        const total = rootFiles.length + folders.reduce((n, f) => n + f.files.length, 0);
        if (total === 0) return;

        const originCard = document.createElement('section');
        originCard.className = 'origin-group';
        const originKey = 'o:' + g.origin;
        originCard.appendChild(groupHeader('origin-header', originKey, 'server', displayOrigin(g.origin), total, g.origin));

        if (!collapsed.has(originKey)) {
          if (rootFiles.length > 0) {
            const rootList = document.createElement('div');
            rootList.className = 'origin-files';
            addRows(rootList, rootFiles);
            originCard.appendChild(rootList);
          }
          folders.forEach(fold => {
            const folderDiv = document.createElement('div');
            folderDiv.className = 'folder-group';
            const folderKey = 'f:' + g.origin + '|' + fold.name;
            folderDiv.appendChild(groupHeader('folder-header', folderKey, 'folder', formatElnPath(fold.name) || fold.name, fold.files.length, fold.name));
            if (!collapsed.has(folderKey)) {
              const list = document.createElement('div');
              list.className = 'folder-files';
              addRows(list, fold.files);
              folderDiv.appendChild(list);
            }
            originCard.appendChild(folderDiv);
          });
        }
        fragment.appendChild(originCard);
      });

      activeFile = nextActiveFile;
      treeContainer.replaceChildren(fragment);
      syncScrollCue();
    }

    // Default Applications modal
    function showHandlersError(msg) {
      handlersError.textContent = msg;
      handlersError.classList.remove('hidden');
    }

    function clearHandlersError() {
      handlersError.textContent = '';
      handlersError.classList.add('hidden');
    }

    function renderHandlersList(handlers) {
      const entries = Object.entries(handlers || {}).sort((a, b) => a[0].localeCompare(b[0]));
      if (entries.length === 0) {
        const empty = document.createElement('div');
        empty.className = 'handlers-empty';
        empty.textContent = 'No custom file handlers registered. Files open with your OS default.';
        handlersList.replaceChildren(empty);
        return;
      }

      const fragment = document.createDocumentFragment();
      entries.forEach(([ext, handler]) => {
        const row = document.createElement('div');
        row.className = 'handler-row';

        const info = document.createElement('div');
        info.className = 'handler-info';

        const extSpan = document.createElement('span');
        extSpan.className = 'handler-ext';
        extSpan.textContent = ext;
        info.appendChild(extSpan);

        const cmdSpan = document.createElement('span');
        cmdSpan.className = 'handler-cmd';
        const argsText = formatArgsString(handler && handler.args);
        const execText = (handler && handler.executable) || '';
        const fullCmd = argsText ? `${execText} ${argsText}` : execText;
        cmdSpan.textContent = fullCmd;
        cmdSpan.title = fullCmd;
        info.appendChild(cmdSpan);
        row.appendChild(info);

        const actions = document.createElement('div');
        actions.className = 'handler-row-actions';

        const editBtn = document.createElement('button');
        editBtn.type = 'button';
        editBtn.className = 'btn btn-secondary btn-sm';
        editBtn.textContent = 'Edit';
        editBtn.addEventListener('click', () => {
          clearHandlersError();
          handlerExtInput.value = ext;
          handlerExecInput.value = execText;
          handlerArgsInput.value = argsText;
          handlerExecInput.focus();
        });
        actions.appendChild(editBtn);

        const removeBtn = document.createElement('button');
        removeBtn.type = 'button';
        removeBtn.className = 'btn btn-danger btn-sm';
        removeBtn.textContent = 'Remove';
        removeBtn.addEventListener('click', async () => {
          clearHandlersError();
          removeBtn.disabled = true;
          try {
            const r = await shell.apiFetch(`/api/modules/locallink/handlers?ext=${encodeURIComponent(ext)}`, { method: 'DELETE' });
            if (!r.ok) {
              const msg = (await r.text()).trim() || 'Failed to remove handler';
              showHandlersError(msg);
              shell.setClientStatus(msg);
              return;
            }
            shell.setClientStatus(`Removed handler for ${ext}`);
            await loadHandlers();
          } catch {
            showHandlersError('Failed to remove handler');
            shell.setClientStatus('Failed to remove handler');
          } finally {
            removeBtn.disabled = false;
          }
        });
        actions.appendChild(removeBtn);

        row.appendChild(actions);
        fragment.appendChild(row);
      });

      handlersList.replaceChildren(fragment);
    }

    async function loadHandlers() {
      try {
        const r = await shell.apiFetch('/api/modules/locallink/handlers');
        if (!r.ok) {
          const msg = (await r.text()).trim() || 'Failed to load file handlers';
          showHandlersError(msg);
          renderHandlersList({});
          return {};
        }
        const data = await r.json();
        const rawHandlers = unwrapHandlersResponse(data);
        renderHandlersList(rawHandlers);
        return rawHandlers;
      } catch {
        showHandlersError('Failed to load file handlers');
        renderHandlersList({});
        return {};
      }
    }

    async function openHandlersModal(prefillExt) {
      clearHandlersError();
      handlersSaveBtn.disabled = false;
      handlerExtInput.value = prefillExt || '';
      handlerExecInput.value = '';
      handlerArgsInput.value = '';
      handlersModal.classList.remove('hidden');

      const handlers = await loadHandlers();
      if (prefillExt) {
        const normalized = prefillExt.startsWith('.') ? prefillExt.toLowerCase() : '.' + prefillExt.toLowerCase();
        const existing = handlers[prefillExt] || handlers[normalized];
        if (existing) {
          handlerExecInput.value = existing.executable || '';
          handlerArgsInput.value = formatArgsString(existing.args);
        }
        handlerExecInput.focus();
      } else {
        handlerExtInput.focus();
      }
    }

    function closeHandlersModal() {
      clearHandlersError();
      handlersSaveBtn.disabled = false;
      handlersModal.classList.add('hidden');
    }

    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && !handlersModal.classList.contains('hidden') && !handlersSaveBtn.disabled) {
        closeHandlersModal();
      }
    });

    uploadBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      if (uploadBtn.disabled) return;
      shell.showMenuBelow(uploadBtn, uploadChoices(() => uploadAll(''), () => uploadAll('delete')));
    });

    moreBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      const busy = shell.isProcessing();
      shell.showMenuBelow(moreBtn, [
        { label: 'Scan download folder for new files', disabled: busy,
          title: 'Add files that were copied into the download folder to this list',
          onSelect: () => shell.runAction('/api/modules/locallink/scan', { method: 'POST' }, 'Scan failed') },
        { label: 'Default applications…', onSelect: () => openHandlersModal('') },
        'divider',
        { label: 'Clear all…', danger: true, disabled: busy || counts.total === 0, onSelect: confirmClearAll }
      ]);
    });

    function confirmClearAll() {
      const unsaved = counts.ready + counts.expired;
      shell.openModal({
        action: 'clear-all',
        title: 'Clear all downloads?',
        desc: (unsaved > 0
          ? `${plural(unsaved, 'file has', 'files have')} changes that are not in Chemotion ELN; they will be lost. `
          : '') + 'This deletes every downloaded file from this computer and empties the list.',
        showTextarea: false,
        confirmText: 'Clear all',
        onConfirm: async () => {
          try {
            const r = await shell.apiFetch('/api/modules/locallink/clear-all', { method: 'POST' });
            if (!r.ok) {
              const msg = (await r.text()).trim() || 'Clear all failed';
              shell.showModalError(msg);
              shell.setClientStatus(msg);
              return;
            }
            shell.closeModal();
            fetchDownloads();
          } catch {
            shell.showModalError('Clear all failed');
            shell.setClientStatus('Clear all failed');
          }
        }
      });
    }

    shell.addSettingsRow({
      label: 'Default applications',
      description: 'Open some file types with a program other than the system default.',
      buttonText: 'Manage…',
      onClick: () => openHandlersModal('')
    });

    handlersCloseBtn.addEventListener('click', () => {
      if (!handlersSaveBtn.disabled) closeHandlersModal();
    });
    // A path pasted with Windows "Copy as path" arrives in quotes: drop them.
    handlerExecInput.addEventListener('paste', (e) => {
      const text = e.clipboardData && e.clipboardData.getData('text');
      if (!text) return;
      const cleaned = unquotePath(text);
      if (cleaned === text) return;
      e.preventDefault();
      const { selectionStart: start, selectionEnd: end, value } = handlerExecInput;
      handlerExecInput.value = value.slice(0, start) + cleaned + value.slice(end);
      handlerExecInput.setSelectionRange(start + cleaned.length, start + cleaned.length);
    });
    handlersModal.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && (e.target === handlerExtInput || e.target === handlerExecInput || e.target === handlerArgsInput)) {
        e.preventDefault();
        handlersSaveBtn.click();
      }
    });
    handlersSaveBtn.addEventListener('click', async () => {
      if (handlersSaveBtn.disabled) return;
      clearHandlersError();
      const extension = handlerExtInput.value.trim();
      const executable = unquotePath(handlerExecInput.value);
      const args = parseArgsString(handlerArgsInput.value);

      if (!extension) {
        showHandlersError('Extension cannot be empty');
        handlerExtInput.focus();
        return;
      }
      if (!executable) {
        showHandlersError('Executable path cannot be empty');
        handlerExecInput.focus();
        return;
      }

      handlersSaveBtn.disabled = true;
      try {
        const r = await shell.apiFetch('/api/modules/locallink/handlers', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ extension, executable, args })
        });
        if (!r.ok) {
          const msg = (await r.text()).trim() || 'Failed to save handler';
          showHandlersError(msg);
          shell.setClientStatus(msg);
          return;
        }
        handlerExtInput.value = '';
        handlerExecInput.value = '';
        handlerArgsInput.value = '';
        const normalized = extension.startsWith('.') ? extension.toLowerCase() : '.' + extension.toLowerCase();
        shell.setClientStatus(`Saved handler for ${normalized}`);
        await loadHandlers();
      } catch {
        showHandlersError('Failed to save handler');
        shell.setClientStatus('Failed to save handler');
      } finally {
        handlersSaveBtn.disabled = false;
      }
    });

    let clockTimerStarted = false;

    shell.registerModule({
      id: 'locallink',
      onInit: () => {
        syncToolbar();
        fetchDownloads();
        if (!clockTimerStarted) {
          clockTimerStarted = true;
          // Time left and "Link expired" depend on the clock, not only on the server.
          setInterval(() => {
            if (!document.hidden && shell.isModuleEnabled('locallink') && lastGroups.length > 0) render(lastGroups);
          }, 30000);
        }
      },
      onStatus: () => syncToolbar(),
      onRevision: () => fetchDownloads(),
      onActivate: () => { if (lastGroups.length > 0) render(lastGroups); }
    });
  });
})(typeof globalThis !== 'undefined' ? globalThis : this);
