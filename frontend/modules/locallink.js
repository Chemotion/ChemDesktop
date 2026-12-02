// LocalLink Frontend Module: local file tree, upload/scan/clear actions, and Default Applications modal.
(function (root) {
  'use strict';

  const {
    getFileExtension,
    getFileIconInfo,
    computeExpirationBadge,
    parseArgsString,
    formatArgsString,
    unwrapHandlersResponse
  } = root.ChemDesktopHelpers;

  const shell = root.ChemDesktopShell;

  document.addEventListener('DOMContentLoaded', () => {
    const handlersBtn = document.getElementById('handlers-btn');
    const uploadDeleteBtn = document.getElementById('upload-delete-btn');
    const uploadAllBtn = document.getElementById('upload-all-btn');
    const scanFolderBtn = document.getElementById('scan-folder-btn');
    const clearAllBtn = document.getElementById('clear-all-btn');

    const treeContainer = document.getElementById('tree-container');
    const emptyState = document.getElementById('empty-state');
    const contextMenu = document.getElementById('context-menu');

    const handlersModal = document.getElementById('handlers-modal');
    const handlersList = document.getElementById('handlers-list');
    const handlerExtInput = document.getElementById('handler-ext-input');
    const handlerExecInput = document.getElementById('handler-exec-input');
    const handlerArgsInput = document.getElementById('handler-args-input');
    const handlersError = document.getElementById('handlers-error');
    const handlersCloseBtn = document.getElementById('handlers-close-btn');
    const handlersSaveBtn = document.getElementById('handlers-save-btn');

    let activeFile = null;
    let hasFiles = false;

    function syncToolbarButtons() {
      const busy = shell.isProcessing();
      if (uploadDeleteBtn) uploadDeleteBtn.disabled = !hasFiles || busy;
      if (uploadAllBtn) uploadAllBtn.disabled = !hasFiles || busy;
      if (clearAllBtn) clearAllBtn.disabled = !hasFiles || busy;
      if (scanFolderBtn) scanFolderBtn.disabled = busy;
    }

    function applyExpirationBadge(badgeEl, expSec, nowSec = Math.floor(Date.now() / 1000)) {
      const info = computeExpirationBadge(expSec, nowSec);
      badgeEl.dataset.exp = info.expStr;
      badgeEl.classList.remove('time-ok', 'time-warning', 'time-expired');
      badgeEl.textContent = info.text;
      badgeEl.classList.add(info.className);
      badgeEl.title = info.title;
    }

    function refreshExpirationBadges() {
      const nowSec = Math.floor(Date.now() / 1000);
      document.querySelectorAll('.time-badge[data-exp]').forEach(badge => {
        const expSec = Number(badge.dataset.exp);
        if (Number.isFinite(expSec) && expSec > 0) {
          applyExpirationBadge(badge, expSec, nowSec);
        }
      });
    }

    function fetchDownloads() {
      shell.apiFetch('/api/modules/locallink/downloads')
        .then(r => {
          if (!r.ok) throw new Error('Downloads request failed');
          return r.json();
        })
        .then(data => {
          hasFiles = Array.isArray(data) && data.some(g =>
            (Array.isArray(g.files) && g.files.length > 0) ||
            (Array.isArray(g.folders) && g.folders.some(f => Array.isArray(f.files) && f.files.length > 0))
          );
          syncToolbarButtons();

          if (!hasFiles) {
            activeFile = null;
            treeContainer.replaceChildren();
            emptyState.classList.remove('hidden');
            return;
          }

          emptyState.classList.add('hidden');
          renderTree(data);
        })
        .catch(() => {
          hasFiles = false;
          activeFile = null;
          syncToolbarButtons();
          treeContainer.replaceChildren();
          emptyState.classList.remove('hidden');
        });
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

    function triggerContextAction(action, file) {
      if (action === 'open-file') {
        openFile(file.FilePath);
      } else if (action === 'open-dir') {
        shell.runAction(`/api/modules/locallink/open-dir?path=${encodeURIComponent(file.FilePath)}`, { method: 'POST' }, 'Failed to open directory');
      } else if (action === 'set-handler') {
        const ext = getFileExtension(file && file.FileName);
        openHandlersModal(ext ? '.' + ext : '');
      } else if (action === 'upload-keep') {
        shell.runAction(`/api/modules/locallink/upload?fileId=${encodeURIComponent(file.FileId)}`, { method: 'POST' }, 'Upload failed');
      } else if (action === 'upload-delete') {
        shell.runAction(`/api/modules/locallink/upload?role=delete&fileId=${encodeURIComponent(file.FileId)}`, { method: 'POST' }, 'Upload failed');
      } else if (action === 'duplicate') {
        shell.runAction(`/api/modules/locallink/duplicate?fileId=${encodeURIComponent(file.FileId)}`, { method: 'POST' }, 'Duplicate failed');
      } else if (action === 'delete') {
        shell.runAction(`/api/modules/locallink/delete?fileId=${encodeURIComponent(file.FileId)}`, { method: 'POST' }, 'Delete failed');
      }
    }

    function showContextMenu(x, y, file) {
      contextMenu.style.left = x + 'px';
      contextMenu.style.top = y + 'px';
      contextMenu.classList.remove('hidden');

      const rect = contextMenu.getBoundingClientRect();
      const margin = 8;
      const maxX = Math.max(margin, window.innerWidth - rect.width - margin);
      const maxY = Math.max(margin, window.innerHeight - rect.height - margin);
      contextMenu.style.left = Math.max(margin, Math.min(x, maxX)) + 'px';
      contextMenu.style.top = Math.max(margin, Math.min(y, maxY)) + 'px';

      contextMenu.onclick = (e) => {
        const item = e.target.closest('.menu-item');
        const action = item ? item.dataset.action : null;
        if (!action) return;
        contextMenu.classList.add('hidden');
        triggerContextAction(action, file);
      };
    }

    function createFileRow(file, isSelected = false) {
      const row = document.createElement('div');
      row.className = isSelected ? 'file-item selected' : 'file-item';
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
        selectRow();
        showContextMenu(e.clientX, e.clientY, file);
      });

      const iconInfo = getFileIconInfo(file.FileName);
      const iconCol = document.createElement('div');
      iconCol.className = 'file-icon-wrapper ' + iconInfo.colorClass;
      iconCol.appendChild(shell.createSvg(iconInfo.iconType));
      row.appendChild(iconCol);

      const detailsCol = document.createElement('div');
      detailsCol.className = 'file-details';

      const nameSpan = document.createElement('span');
      nameSpan.className = 'file-name';
      nameSpan.textContent = file.FileName;
      detailsCol.appendChild(nameSpan);

      const metaDiv = document.createElement('div');
      metaDiv.className = 'file-meta';

      const sizeSpan = document.createElement('span');
      sizeSpan.textContent = file.FileSize || '0 B';
      metaDiv.appendChild(sizeSpan);

      const separator = document.createElement('span');
      separator.textContent = '•';
      metaDiv.appendChild(separator);

      const originSpan = document.createElement('span');
      originSpan.textContent = file.Origin || 'Unknown';
      metaDiv.appendChild(originSpan);

      const badgeContainer = document.createElement('div');
      badgeContainer.className = 'badge-container';

      if (file.IsEdited) {
        const b = document.createElement('span');
        b.className = 'badge edited';
        b.textContent = 'Edited';
        badgeContainer.appendChild(b);
      }
      if (file.IsKept) {
        const b = document.createElement('span');
        b.className = 'badge kept';
        b.textContent = 'Kept';
        badgeContainer.appendChild(b);
      }
      if (file.IsCreated) {
        const b = document.createElement('span');
        b.className = 'badge created';
        b.textContent = 'Created';
        badgeContainer.appendChild(b);
      }
      if (!file.IsKept && file.Exp > 0) {
        const tb = document.createElement('span');
        tb.className = 'badge time-badge';
        applyExpirationBadge(tb, file.Exp);
        badgeContainer.appendChild(tb);
      }

      metaDiv.appendChild(badgeContainer);
      detailsCol.appendChild(metaDiv);
      row.appendChild(detailsCol);

      const dateCol = document.createElement('div');
      dateCol.className = 'file-actions';

      const rowActions = document.createElement('div');
      rowActions.className = 'row-actions';
      rowActions.appendChild(createRowActionBtn('open-external', 'Open file', '', () => openFile(file.FilePath)));
      rowActions.appendChild(createRowActionBtn('folder-dir', 'Open containing folder', '', () => {
        shell.runAction(`/api/modules/locallink/open-dir?path=${encodeURIComponent(file.FilePath)}`, { method: 'POST' }, 'Failed to open directory');
      }));
      if (!file.IsKept && (file.IsEdited || file.IsCreated)) {
        rowActions.appendChild(createRowActionBtn('upload', 'Upload & delete locally', '', () => {
          shell.runAction(`/api/modules/locallink/upload?role=delete&fileId=${encodeURIComponent(file.FileId)}`, { method: 'POST' }, 'Upload failed');
        }));
      }
      rowActions.appendChild(createRowActionBtn('trash', 'Delete file locally', 'danger', () => {
        shell.runAction(`/api/modules/locallink/delete?fileId=${encodeURIComponent(file.FileId)}`, { method: 'POST' }, 'Delete failed');
      }));
      rowActions.appendChild(createRowActionBtn('more-vertical', 'More actions', '', (_e, btn) => {
        selectRow();
        const rect = btn.getBoundingClientRect();
        showContextMenu(rect.right - 200, rect.bottom + 4, file);
      }));
      dateCol.appendChild(rowActions);

      const dateSpan = document.createElement('span');
      dateSpan.className = 'file-date';
      if (file.FileDownloadTimeStamp) {
        const d = new Date(file.FileDownloadTimeStamp);
        dateSpan.textContent = d.toLocaleDateString() + ' ' + d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
      }
      dateCol.appendChild(dateSpan);
      row.appendChild(dateCol);
      return row;
    }

    function renderTree(groups) {
      const selectedId = activeFile ? activeFile.FileId : null;
      let nextActiveFile = null;
      const fragment = document.createDocumentFragment();

      groups.forEach(g => {
        const originCard = document.createElement('div');
        originCard.className = 'origin-group';

        const header = document.createElement('div');
        header.className = 'origin-header';
        header.appendChild(shell.createSvg('folder'));

        const nameSpan = document.createElement('span');
        nameSpan.textContent = g.origin;
        header.appendChild(nameSpan);
        originCard.appendChild(header);

        if (g.files && g.files.length > 0) {
          const rootFiles = document.createElement('div');
          rootFiles.className = 'origin-files';
          g.files.forEach(file => {
            const isSelected = selectedId !== null && file.FileId === selectedId;
            if (isSelected) nextActiveFile = file;
            rootFiles.appendChild(createFileRow(file, isSelected));
          });
          originCard.appendChild(rootFiles);
        }

        if (g.folders && g.folders.length > 0) {
          g.folders.forEach(fold => {
            const folderDiv = document.createElement('div');
            folderDiv.className = 'folder-group';

            const foldHeader = document.createElement('div');
            foldHeader.className = 'folder-header';
            foldHeader.appendChild(shell.createSvg('folder-open'));

            const foldName = document.createElement('span');
            foldName.textContent = fold.name + ` (${fold.files ? fold.files.length : 0})`;
            foldHeader.appendChild(foldName);
            folderDiv.appendChild(foldHeader);

            const foldFiles = document.createElement('div');
            foldFiles.className = 'folder-files';
            fold.files.forEach(file => {
              const isSelected = selectedId !== null && file.FileId === selectedId;
              if (isSelected) nextActiveFile = file;
              foldFiles.appendChild(createFileRow(file, isSelected));
            });
            folderDiv.appendChild(foldFiles);
            originCard.appendChild(folderDiv);
          });
        }

        fragment.appendChild(originCard);
      });

      activeFile = nextActiveFile;
      treeContainer.replaceChildren(fragment);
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

    document.addEventListener('click', (e) => {
      if (!contextMenu.contains(e.target)) {
        contextMenu.classList.add('hidden');
      }
    });

    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        contextMenu.classList.add('hidden');
        if (!handlersModal.classList.contains('hidden') && !handlersSaveBtn.disabled) {
          closeHandlersModal();
        }
      }
    });

    uploadDeleteBtn.addEventListener('click', () => {
      shell.runAction('/api/modules/locallink/upload-all?role=delete', { method: 'POST' }, 'Upload failed');
    });

    uploadAllBtn.addEventListener('click', () => {
      shell.runAction('/api/modules/locallink/upload-all', { method: 'POST' }, 'Upload failed');
    });

    scanFolderBtn.addEventListener('click', () => {
      shell.runAction('/api/modules/locallink/scan', { method: 'POST' }, 'Scan failed');
    });

    clearAllBtn.addEventListener('click', () => {
      shell.openModal({
        action: 'clear-all',
        title: 'Clear All Downloads',
        desc: 'Are you sure you want to clear all downloaded files from disk and list?',
        showTextarea: false,
        confirmText: 'Clear All',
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
    });

    handlersBtn.addEventListener('click', () => openHandlersModal(''));
    handlersCloseBtn.addEventListener('click', () => {
      if (!handlersSaveBtn.disabled) closeHandlersModal();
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
      const executable = handlerExecInput.value.trim();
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

    let expirationTimerStarted = false;

    shell.registerModule({
      id: 'locallink',
      onInit: () => {
        syncToolbarButtons();
        fetchDownloads();
        if (!expirationTimerStarted) {
          expirationTimerStarted = true;
          setInterval(() => {
            if (!document.hidden && shell.isModuleEnabled('locallink')) refreshExpirationBadges();
          }, 30000);
        }
      },
      onStatus: () => syncToolbarButtons(),
      onRevision: () => fetchDownloads(),
      onActivate: () => refreshExpirationBadges()
    });
  });
})(typeof globalThis !== 'undefined' ? globalThis : this);
