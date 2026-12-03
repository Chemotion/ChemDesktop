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
    formatArgsString,
    unwrapHandlersResponse,
    extractTokenFromSearch,
    normalizeAccessToken,
    computeVersionPillState,
    formatUnreadBadge,
    summarizeProfileStatus,
    formatRelativeTime,
    parseModuleHash
  };

  root.ChemDesktopHelpers = exported;
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = exported;
  }
})(typeof globalThis !== 'undefined' ? globalThis : this);
