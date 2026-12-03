// Pure, dependency-free helper utilities shared by the ChemDesktop SPA and Node unit tests.
(function (root) {
  'use strict';

  function getFileExtension(filename) {
    if (!filename) return '';
    const lastDot = filename.lastIndexOf('.');
    if (lastDot <= 0 || lastDot === filename.length - 1) return '';
    return filename.slice(lastDot + 1).toLowerCase();
  }

  function getFileIconInfo(filename) {
    const ext = getFileExtension(filename);
    if (ext === 'pdf') return { iconType: 'pdf', colorClass: 'text-red' };
    if (['doc', 'docx', 'odt', 'rtf'].includes(ext)) return { iconType: 'doc', colorClass: 'text-blue' };
    if (['xls', 'xlsx', 'ods', 'csv', 'tsv'].includes(ext)) return { iconType: 'sheet', colorClass: 'text-green' };
    if (['ppt', 'pptx', 'odp'].includes(ext)) return { iconType: 'slide', colorClass: 'text-orange' };
    if (['json', 'xml', 'yaml', 'yml', 'js', 'ts', 'jsx', 'tsx', 'py', 'go', 'c', 'cpp', 'h', 'cs', 'java', 'html', 'css', 'sh', 'sql'].includes(ext)) {
      return { iconType: 'code', colorClass: 'text-amber' };
    }
    if (['png', 'jpg', 'jpeg', 'gif', 'svg', 'bmp', 'webp', 'tif', 'tiff'].includes(ext)) {
      return { iconType: 'image', colorClass: 'text-cyan' };
    }
    if (['zip', 'gz', 'tar', 'tgz', '7z', 'rar', 'bz2', 'xz'].includes(ext)) {
      return { iconType: 'archive', colorClass: 'text-purple' };
    }
    if (['mol', 'sdf', 'cdx', 'cdxml', 'cif', 'xyz', 'pdb', 'jdx', 'dx', 'mnova', 'spc', 'mzml'].includes(ext)) {
      return { iconType: 'chem', colorClass: 'text-teal' };
    }
    if (['mp3', 'wav', 'flac', 'ogg', 'mp4', 'mov', 'avi', 'mkv', 'webm'].includes(ext)) {
      return { iconType: 'media', colorClass: 'text-pink' };
    }
    if (['txt', 'md', 'log'].includes(ext)) {
      return { iconType: 'text', colorClass: 'text-slate' };
    }
    return { iconType: 'file', colorClass: 'text-blue' };
  }

  function computeExpirationBadge(expSec, nowSec = Math.floor(Date.now() / 1000)) {
    const diffSec = expSec - nowSec;
    const expDateStr = new Date(expSec * 1000).toLocaleString();

    if (diffSec <= 0) {
      return {
        expStr: String(expSec),
        text: 'Expired',
        className: 'time-expired',
        title: `Upload link expired\nExpiration: ${expDateStr}`
      };
    }

    if (diffSec < 3600) {
      const mins = Math.floor(diffSec / 60);
      return {
        expStr: String(expSec),
        text: mins < 1 ? '<1m left' : `${mins}m left`,
        className: 'time-warning',
        title: `Expires in ${mins < 1 ? 'less than 1 minute' : `${mins} minute(s)`}\nExpiration: ${expDateStr}`
      };
    }

    if (diffSec < 86400) {
      const hours = Math.floor(diffSec / 3600);
      const mins = Math.floor((diffSec % 3600) / 60);
      return {
        expStr: String(expSec),
        text: mins > 0 ? `${hours}h ${mins}m left` : `${hours}h left`,
        className: 'time-warning',
        title: `Expires in ${hours} hour(s) and ${mins} minute(s)\nExpiration: ${expDateStr}`
      };
    }

    const days = Math.floor(diffSec / 86400);
    const remHours = Math.floor((diffSec % 86400) / 3600);
    return {
      expStr: String(expSec),
      text: `${days}d left`,
      className: 'time-ok',
      title: `Expires in ${days} day(s) and ${remHours} hour(s)\nExpiration: ${expDateStr}`
    };
  }

  // Windows "Copy as path" (Ctrl+Shift+C) wraps the path in double quotes;
  // strip one matching pair of surrounding quotes (and whitespace).
  function unquotePath(str) {
    if (typeof str !== 'string') return '';
    let s = str.trim();
    if (s.length >= 2 && (s[0] === '"' || s[0] === "'") && s[s.length - 1] === s[0]) {
      s = s.slice(1, -1).trim();
    }
    return s;
  }

  function parseArgsString(str) {
    const args = [];
    const input = (str || '').trim();
    if (!input) return args;

    let current = '';
    let quote = null;
    let inToken = false;

    for (let i = 0; i < input.length; i++) {
      const ch = input[i];
      if (quote) {
        if (ch === '\\' && quote === '"' && i + 1 < input.length && (input[i + 1] === '"' || input[i + 1] === '\\')) {
          current += input[i + 1];
          i++;
        } else if (ch === quote) {
          quote = null;
        } else {
          current += ch;
        }
      } else if (ch === '"' || ch === "'") {
        quote = ch;
        inToken = true;
      } else if (/\s/.test(ch)) {
        if (inToken) {
          args.push(current);
          current = '';
          inToken = false;
        }
      } else {
        current += ch;
        inToken = true;
      }
    }
    if (inToken) {
      args.push(current);
    }
    return args;
  }

  function formatArgsString(args) {
    if (!Array.isArray(args) || args.length === 0) return '';
    return args.map(arg => {
      const s = String(arg);
      if (s === '' || /[\s"']/.test(s)) {
        if (!s.includes('"')) {
          return `"${s}"`;
        }
        if (!s.includes("'")) {
          return `'${s}'`;
        }
        return `"${s.replace(/\\/g, '\\\\').replace(/"/g, '\\"')}"`;
      }
      return s;
    }).join(' ');
  }

  function unwrapHandlersResponse(data) {
    return (data && typeof data === 'object' && !Array.isArray(data) &&
      data.handlers && typeof data.handlers === 'object' && !Array.isArray(data.handlers))
      ? data.handlers
      : {};
  }

  function extractTokenFromSearch(search) {
    if (!search || typeof search !== 'string') return '';
    const params = new URLSearchParams(search.startsWith('?') ? search.slice(1) : search);
    return (params.get('token') || '').trim();
  }

  // Mirrors core.normalizeAccessToken: forgive spaces/underscores instead of dashes,
  // capitals and surrounding whitespace when the access token is typed by hand.
  function normalizeAccessToken(raw) {
    if (typeof raw !== 'string') return '';
    return raw.trim().toLowerCase().split(/[-\s_]+/).filter(Boolean).join('-');
  }

  const DEFAULT_RELEASES_URL = 'https://github.com/Chemotion/ChemDesktop/releases/latest';

  function sanitizeReleaseUrl(raw) {
    if (typeof raw !== 'string' || !raw.trim()) return DEFAULT_RELEASES_URL;
    try {
      const parsed = new URL(raw.trim());
      if (parsed.protocol === 'https:' && parsed.hostname.toLowerCase() === 'github.com') {
        return parsed.toString();
      }
    } catch {
      // Fallback below
    }
    return DEFAULT_RELEASES_URL;
  }

  function computeVersionPillState(appVersion, updateInfo) {
    const upd = (updateInfo && typeof updateInfo === 'object') ? updateInfo : {};
    const rawCur = (upd.currentVersion || appVersion || '0.1.0').toString().trim().replace(/^v/i, '');
    const label = rawCur ? `v${rawCur}` : 'v0.1.0';
    const latest = (upd.latestVersion || '').toString().trim().replace(/^v/i, '');
    const severity = upd.severity || 'current';
    const disabled = Boolean(upd.disabled || severity === 'disabled');
    const releaseUrl = sanitizeReleaseUrl(upd.releaseUrl);
    const showReleaseLink = severity === 'outdated' || severity === 'unpatched';

    let pillClass = '';
    let title = `ChemDesktop ${label} (up to date)`;
    let summary = `ChemDesktop ${label} is up to date.`;

    if (severity === 'outdated') {
      pillClass = 'version-outdated';
      title = latest
        ? `Update available: v${latest} (outdated version) — click for details`
        : 'Outdated version — click for update details';
      summary = latest
        ? `A newer release (v${latest}) is available. You are running an older version (${label}).`
        : `You are running an older version (${label}).`;
    } else if (severity === 'unpatched') {
      pillClass = 'version-unpatched';
      title = latest
        ? `Patch available: v${latest} (unpatched version) — click for details`
        : 'Unpatched version — click for update details';
      summary = latest
        ? `A patch update (v${latest}) is available for your release line (${label}).`
        : `A patch update is available for ${label}.`;
    } else if (disabled) {
      pillClass = 'version-disabled';
      title = 'Auto-update checks disabled — click to manage';
      summary = `ChemDesktop ${label} — automatic update checks are disabled.`;
    }

    const detailParts = [];
    if (upd.checkedAt) {
      const d = new Date(upd.checkedAt);
      if (!Number.isNaN(d.getTime())) {
        detailParts.push(`Last checked: ${d.toLocaleString()}`);
      }
    }
    if (upd.disabledUntil) {
      const untilDate = new Date(upd.disabledUntil);
      if (!Number.isNaN(untilDate.getTime())) {
        detailParts.push(`Auto-check disabled until year ${untilDate.getUTCFullYear()}`);
      }
    } else if (disabled) {
      detailParts.push('Disabled via environment configuration');
    }

    return {
      label,
      pillClass,
      title,
      summary,
      detail: detailParts.join(' · ') || 'Checks GitHub Releases passively at most once every 24 hours.',
      showReleaseLink,
      releaseUrl,
      disabled
    };
  }

  function formatUnreadBadge(count) {
    const n = Number(count);
    if (!Number.isFinite(n) || n <= 0) return '';
    if (n > 99) return '99+';
    return String(Math.floor(n));
  }

  function summarizeProfileStatus(profiles) {
    const list = Array.isArray(profiles) ? profiles : [];
    let connected = 0;
    let expired = 0;
    let offline = 0;

    for (const p of list) {
      const st = ((p && p.status) || '').toLowerCase();
      if (st === 'expired') expired++;
      else if (st === 'offline' || st === 'error') offline++;
      else connected++;
    }

    let summaryLabel = 'No ELN paired';
    if (list.length > 0) {
      if (expired > 0) summaryLabel = `${expired} expired — reconnect required`;
      else if (offline > 0) summaryLabel = `${connected}/${list.length} connected (${offline} offline)`;
      else summaryLabel = `${connected} connected`;
    }

    return {
      total: list.length,
      connected,
      expired,
      offline,
      hasExpired: expired > 0,
      summaryLabel
    };
  }

  function formatRelativeTime(isoString, nowMs = Date.now()) {
    if (!isoString) return '';
    const ts = Date.parse(isoString);
    if (Number.isNaN(ts)) return '';
    const diffSec = Math.max(0, Math.floor((nowMs - ts) / 1000));
    if (diffSec < 60) return 'just now';
    if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
    if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
    return `${Math.floor(diffSec / 86400)}d ago`;
  }

  // "sample/203247/analysis/1288451/dataset/1288452" -> "Sample 203247 › Analysis
  // 1288451 › Dataset 1288452". A word followed by a number becomes one crumb;
  // anything else is kept as its own crumb, capitalised.
  function formatElnPath(path) {
    if (typeof path !== 'string') return '';
    const parts = path.split('/').map(s => s.trim()).filter(Boolean);
    const crumbs = [];
    for (let i = 0; i < parts.length; i++) {
      const word = parts[i];
      const cap = /^[a-z]/.test(word) ? word[0].toUpperCase() + word.slice(1) : word;
      if (!/^\d+$/.test(word) && i + 1 < parts.length && /^\d+$/.test(parts[i + 1])) {
        crumbs.push(`${cap} ${parts[i + 1]}`);
        i++;
      } else {
        crumbs.push(cap);
      }
    }
    return crumbs.join(' › ');
  }

  // "https://eln.example.org/" -> "eln.example.org" (scheme and trailing slash dropped).
  function displayOrigin(origin) {
    if (typeof origin !== 'string' || !origin.trim()) return 'Unknown ELN';
    return origin.trim().replace(/^[a-z][a-z0-9+.-]*:\/\//i, '').replace(/\/+$/, '');
  }

  function linkExpired(file, nowSec) {
    return Boolean(file && file.Exp > 0 && file.Exp <= nowSec);
  }

  // One plain status per file. uploadable: an upload would send it now.
  function fileStatus(file, nowSec = Math.floor(Date.now() / 1000)) {
    const f = file || {};
    const changed = Boolean(f.IsEdited || f.IsCreated);
    if (f.IsKept) {
      return { key: 'kept', label: 'Uploaded', className: 'status-muted', uploadable: false,
        title: 'Uploaded and kept here. Later changes to this copy are not uploaded.' };
    }
    if (changed && linkExpired(f, nowSec)) {
      const when = new Date(f.Exp * 1000).toLocaleString();
      return { key: 'expired', label: 'Link expired', className: 'status-danger', uploadable: false,
        title: `Your changes cannot be uploaded: the upload link expired on ${when}. ` +
          'Open the file again from Chemotion ELN to get a new copy with a new link (this copy stays here), ' +
          'then copy your changes into the new copy.' };
    }
    if (f.IsCreated) {
      return { key: 'new', label: 'New file', className: 'status-new', uploadable: true,
        title: 'Added to this folder after the download. Uploading sends it to Chemotion ELN.' };
    }
    if (f.IsEdited) {
      return { key: 'edited', label: 'Edited', className: 'status-edited', uploadable: true,
        title: 'Changed since the download and ready to upload.' };
    }
    return { key: 'unchanged', label: 'Unchanged', className: 'status-muted', uploadable: false,
      title: 'Not changed since the download.' };
  }

  // Counts over a GroupDownloads payload: files, ready to upload, edited but expired.
  function countUploads(groups, nowSec = Math.floor(Date.now() / 1000)) {
    const out = { total: 0, ready: 0, expired: 0 };
    (Array.isArray(groups) ? groups : []).forEach(g => {
      const lists = [g && g.files].concat(((g && g.folders) || []).map(f => f && f.files));
      lists.forEach(list => (Array.isArray(list) ? list : []).forEach(file => {
        out.total++;
        const st = fileStatus(file, nowSec);
        if (st.uploadable) out.ready++;
        if (st.key === 'expired') out.expired++;
      }));
    });
    return out;
  }

  function parseModuleHash(hash) {
    if (typeof hash !== 'string') return '';
    const cleaned = hash.trim().replace(/^#/, '').toLowerCase();
    return /^[a-z0-9][a-z0-9_-]{0,31}$/.test(cleaned) ? cleaned : '';
  }

  const exported = {
    getFileExtension,
    getFileIconInfo,
    computeExpirationBadge,
    parseArgsString,
    unquotePath,
    formatArgsString,
    unwrapHandlersResponse,
    extractTokenFromSearch,
    normalizeAccessToken,
    computeVersionPillState,
    formatUnreadBadge,
    summarizeProfileStatus,
    formatRelativeTime,
    parseModuleHash,
    formatElnPath,
    displayOrigin,
    fileStatus,
    countUploads
  };

  root.ChemDesktopHelpers = exported;
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = exported;
  }
})(typeof globalThis !== 'undefined' ? globalThis : this);
