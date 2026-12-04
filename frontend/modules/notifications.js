// Notifications Frontend Module: paired ELN profile status cards, unread badge, and notifications feed.
(function (root) {
  'use strict';

  const {
    formatUnreadBadge,
    summarizeProfileStatus,
    formatRelativeTime
  } = root.ChemDesktopHelpers;

  const shell = root.ChemDesktopShell;

  document.addEventListener('DOMContentLoaded', () => {
    const badgeEl = document.getElementById('notifications-badge');
    const expiredDotEl = document.getElementById('notifications-expired-dot');
    const summaryEl = document.getElementById('notif-profiles-summary');
    const profilesBarEl = document.getElementById('notif-profiles-bar');
    const listEl = document.getElementById('notif-list');
    const emptyStateEl = document.getElementById('notif-empty-state');

    const syncBtn = document.getElementById('notif-sync-btn');
    const markAllBtn = document.getElementById('notif-mark-all-btn');
    const pairBtn = document.getElementById('notif-pair-btn');

    const pairModal = document.getElementById('pair-modal');
    const pairOriginInput = document.getElementById('pair-origin-input');
    const pairNameInput = document.getElementById('pair-name-input');
    const pairAccountInput = document.getElementById('pair-account-input');
    const pairTokenInput = document.getElementById('pair-token-input');
    const pairError = document.getElementById('pair-error');
    const pairCancelBtn = document.getElementById('pair-cancel-btn');
    const pairSaveBtn = document.getElementById('pair-save-btn');

    let lastProfilesDigest = '';
    let lastItemsDigest = '';
    let pollTimerStarted = false;

    function renderBadges(unreadCount, profiles) {
      const badgeText = formatUnreadBadge(unreadCount);
      if (badgeEl) {
        badgeEl.textContent = badgeText;
        badgeEl.classList.toggle('hidden', badgeText === '');
      }
      const summary = summarizeProfileStatus(profiles);
      if (expiredDotEl) {
        expiredDotEl.classList.toggle('hidden', !summary.hasExpired);
      }
      if (summaryEl) {
        summaryEl.textContent = summary.summaryLabel;
      }
    }

    function renderProfiles(profiles) {
      if (!profilesBarEl) return;
      const list = Array.isArray(profiles) ? profiles : [];
      if (list.length === 0) {
        profilesBarEl.replaceChildren();
        return;
      }

      const frag = document.createDocumentFragment();
      list.forEach(prof => {
        const card = document.createElement('div');
        card.className = 'notif-profile-card';

        const meta = document.createElement('div');
        meta.className = 'notif-profile-meta';

        const nameEl = document.createElement('span');
        nameEl.className = 'notif-profile-name';
        nameEl.textContent = prof.name || prof.origin;
        meta.appendChild(nameEl);

        const originEl = document.createElement('span');
        originEl.className = 'notif-profile-origin';
        // With several accounts on one ELN, the account tells the cards apart.
        const where = prof.account ? `${prof.account} · ${prof.origin}` : prof.origin;
        originEl.textContent = prof.lastError ? `${where} — ${prof.lastError}` : where;
        meta.appendChild(originEl);

        card.appendChild(meta);

        const actions = document.createElement('div');
        actions.className = 'notif-profile-actions';

        const status = (prof.status || 'connected').toLowerCase();
        const statusPill = document.createElement('span');
        statusPill.className = `profile-status-pill ${status}`;
        statusPill.textContent = status === 'expired' ? 'Expired' : status;
        actions.appendChild(statusPill);

        if (status === 'expired') {
          const reconnectBtn = document.createElement('button');
          reconnectBtn.type = 'button';
          reconnectBtn.className = 'btn btn-primary btn-sm';
          reconnectBtn.textContent = 'Reconnect';
          reconnectBtn.addEventListener('click', () => {
            shell.runAction('/api/modules/notifications/reconnect', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ profileId: prof.id })
            }, 'Failed to open reconnect page');
          });
          actions.appendChild(reconnectBtn);
        }

        const unpairBtn = document.createElement('button');
        unpairBtn.type = 'button';
        unpairBtn.className = 'btn btn-danger btn-sm';
        unpairBtn.textContent = 'Unpair';
        unpairBtn.addEventListener('click', async () => {
          const ok = await shell.runAction('/api/modules/notifications/unpair', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ profileId: prof.id })
          }, 'Failed to unpair ELN');
          if (ok) fetchNotificationState();
        });
        actions.appendChild(unpairBtn);

        card.appendChild(actions);
        frag.appendChild(card);
      });

      profilesBarEl.replaceChildren(frag);
    }

    function renderItems(items) {
      if (!listEl || !emptyStateEl) return;
      const arr = Array.isArray(items) ? items : [];
      if (arr.length === 0) {
        listEl.replaceChildren();
        emptyStateEl.classList.remove('hidden');
        return;
      }
      emptyStateEl.classList.add('hidden');

      const frag = document.createDocumentFragment();
      arr.forEach(item => {
        const card = document.createElement('div');
        card.className = item.read ? 'notif-card' : 'notif-card unread';

        const content = document.createElement('div');
        content.className = 'notif-card-content';

        const titleEl = document.createElement('div');
        titleEl.className = 'notif-card-title';
        titleEl.textContent = item.title || 'Notification';
        content.appendChild(titleEl);

        if (item.body) {
          const bodyEl = document.createElement('div');
          bodyEl.className = 'notif-card-body';
          bodyEl.textContent = item.body;
          content.appendChild(bodyEl);
        }

        const metaEl = document.createElement('div');
        metaEl.className = 'notif-card-meta';
        const srcEl = document.createElement('span');
        srcEl.textContent = item.profileName || item.origin || '';
        metaEl.appendChild(srcEl);
        const rel = formatRelativeTime(item.createdAt);
        if (rel) {
          const sep = document.createElement('span');
          sep.textContent = '•';
          metaEl.appendChild(sep);
          const timeEl = document.createElement('span');
          timeEl.textContent = rel;
          metaEl.appendChild(timeEl);
        }
        content.appendChild(metaEl);
        card.appendChild(content);

        const actions = document.createElement('div');
        actions.className = 'notif-card-actions';

        if (!item.read) {
          const ackBtn = document.createElement('button');
          ackBtn.type = 'button';
          ackBtn.className = 'btn btn-secondary btn-sm';
          ackBtn.textContent = 'Mark Read';
          ackBtn.addEventListener('click', async (e) => {
            e.stopPropagation();
            const ok = await shell.runAction('/api/modules/notifications/ack', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ id: item.id, profileId: item.profileId })
            }, 'Failed to acknowledge notification');
            if (ok) fetchNotificationState();
          });
          actions.appendChild(ackBtn);
        }

        card.appendChild(actions);
        card.addEventListener('click', async () => {
          const ok = await shell.runAction('/api/modules/notifications/open', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ id: item.id, profileId: item.profileId })
          }, 'Failed to open notification link');
          if (ok) fetchNotificationState();
        });

        frag.appendChild(card);
      });

      listEl.replaceChildren(frag);
    }

    function fetchNotificationState() {
      shell.apiFetch('/api/modules/notifications/state')
        .then(r => {
          if (!r.ok) throw new Error('Notifications state request failed');
          return r.json();
        })
        .then(data => {
          const profiles = Array.isArray(data.profiles) ? data.profiles : [];
          const items = Array.isArray(data.items) ? data.items : [];
          renderBadges(data.unreadCount || 0, profiles);

          const nextProfilesDigest = JSON.stringify(profiles);
          if (nextProfilesDigest !== lastProfilesDigest) {
            lastProfilesDigest = nextProfilesDigest;
            renderProfiles(profiles);
          }

          const nextItemsDigest = JSON.stringify(items);
          if (nextItemsDigest !== lastItemsDigest) {
            lastItemsDigest = nextItemsDigest;
            renderItems(items);
          }

          if (markAllBtn) markAllBtn.disabled = !data.unreadCount;
          if (syncBtn) syncBtn.disabled = profiles.length === 0;
        })
        .catch(() => {
          // Ignore transient disconnect states handled by core shell.
        });
    }

    function showPairError(msg) {
      pairError.textContent = msg;
      pairError.classList.remove('hidden');
    }

    function clearPairError() {
      pairError.textContent = '';
      pairError.classList.add('hidden');
    }

    function openPairModal() {
      clearPairError();
      pairSaveBtn.disabled = false;
      pairOriginInput.value = '';
      pairNameInput.value = '';
      if (pairAccountInput) pairAccountInput.value = '';
      pairTokenInput.value = '';
      pairModal.classList.remove('hidden');
      pairOriginInput.focus();
    }

    function closePairModal() {
      clearPairError();
      pairSaveBtn.disabled = false;
      pairModal.classList.add('hidden');
    }

    if (syncBtn) {
      syncBtn.addEventListener('click', async () => {
        syncBtn.disabled = true;
        await shell.runAction('/api/modules/notifications/poll', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' }, 'Failed to sync notifications');
        fetchNotificationState();
        syncBtn.disabled = false;
      });
    }

    if (markAllBtn) {
      markAllBtn.addEventListener('click', async () => {
        const ok = await shell.runAction('/api/modules/notifications/ack', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ all: true })
        }, 'Failed to mark notifications read');
        if (ok) fetchNotificationState();
      });
    }

    if (pairBtn) pairBtn.addEventListener('click', openPairModal);
    if (pairCancelBtn) pairCancelBtn.addEventListener('click', closePairModal);
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && pairModal && !pairModal.classList.contains('hidden') && !pairSaveBtn.disabled) {
        closePairModal();
      }
    });

    if (pairSaveBtn) {
      pairSaveBtn.addEventListener('click', async () => {
        clearPairError();
        const origin = pairOriginInput.value.trim();
        const name = pairNameInput.value.trim();
        const account = pairAccountInput ? pairAccountInput.value.trim() : '';
        const token = pairTokenInput.value.trim();
        if (!origin) {
          showPairError('ELN origin URL is required');
          pairOriginInput.focus();
          return;
        }
        if (!token) {
          showPairError('Pairing token is required');
          pairTokenInput.focus();
          return;
        }

        pairSaveBtn.disabled = true;
        try {
          const r = await shell.apiFetch('/api/modules/notifications/pair', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ origin, name, account, token })
          });
          if (!r.ok) {
            showPairError((await r.text()).trim() || 'Pairing failed');
            return;
          }
          const paired = await r.json();
          closePairModal();
          await shell.runAction('/api/modules/notifications/poll', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(paired && paired.id ? { profileId: paired.id } : {})
          }, 'Initial sync failed');
          fetchNotificationState();
        } catch {
          showPairError('Pairing failed');
        } finally {
          pairSaveBtn.disabled = false;
        }
      });
    }

    shell.registerModule({
      id: 'notifications',
      onInit: () => {
        fetchNotificationState();
        if (!pollTimerStarted) {
          pollTimerStarted = true;
          setInterval(() => {
            if (!document.hidden && shell.isModuleEnabled('notifications')) fetchNotificationState();
          }, 5000);
        }
      },
      onRevision: () => fetchNotificationState(),
      onActivate: () => fetchNotificationState()
    });
  });
})(typeof globalThis !== 'undefined' ? globalThis : this);
