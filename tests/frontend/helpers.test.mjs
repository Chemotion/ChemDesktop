import test from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const helpers = require('../../frontend/helpers.js');

test('getFileExtension handles standard, nested, hidden, and empty names', () => {
  assert.equal(helpers.getFileExtension('spectrum.dx'), 'dx');
  assert.equal(helpers.getFileExtension('NMR.Sample.JDX'), 'jdx');
  assert.equal(helpers.getFileExtension('.gitignore'), '');
  assert.equal(helpers.getFileExtension('trailingdot.'), '');
  assert.equal(helpers.getFileExtension(''), '');
});

test('getFileIconInfo maps chemistry, document, and fallback extensions', () => {
  assert.deepEqual(helpers.getFileIconInfo('sample.dx'), { iconType: 'chem', colorClass: 'text-teal' });
  assert.deepEqual(helpers.getFileIconInfo('molecule.cdxml'), { iconType: 'chem', colorClass: 'text-teal' });
  assert.deepEqual(helpers.getFileIconInfo('report.pdf'), { iconType: 'pdf', colorClass: 'text-red' });
  assert.deepEqual(helpers.getFileIconInfo('unknown.bin'), { iconType: 'file', colorClass: 'text-blue' });
});

test('computeExpirationBadge formats expired, warning, hours, and days states', () => {
  const now = 1_700_000_000;

  const expired = helpers.computeExpirationBadge(now - 5, now);
  assert.equal(expired.text, 'Expired');
  assert.equal(expired.className, 'time-expired');

  const soon = helpers.computeExpirationBadge(now + 45, now);
  assert.equal(soon.text, '<1m left');
  assert.equal(soon.className, 'time-warning');

  const mins = helpers.computeExpirationBadge(now + 15 * 60, now);
  assert.equal(mins.text, '15m left');
  assert.equal(mins.className, 'time-warning');

  const hours = helpers.computeExpirationBadge(now + 12 * 3600 + 5 * 60, now);
  assert.equal(hours.text, '12h 5m left');
  assert.equal(hours.className, 'time-warning');

  const exactHours = helpers.computeExpirationBadge(now + 2 * 3600, now);
  assert.equal(exactHours.text, '2h left');
  assert.equal(exactHours.className, 'time-warning');

  const days = helpers.computeExpirationBadge(now + 4 * 86400, now);
  assert.equal(days.text, '4d left');
  assert.equal(days.className, 'time-ok');
});

test('parseArgsString and formatArgsString round-trip complex arguments', () => {
  const raw = '--headless --out "my folder/file.mol" \'--flag=a b\' "{file}"';
  const parsed = helpers.parseArgsString(raw);
  assert.deepEqual(parsed, ['--headless', '--out', 'my folder/file.mol', '--flag=a b', '{file}']);

  const formatted = helpers.formatArgsString(parsed);
  assert.deepEqual(helpers.parseArgsString(formatted), parsed);
  assert.equal(helpers.formatArgsString([]), '');
});

test('unwrapHandlersResponse unwraps valid objects and rejects arrays/null', () => {
  assert.deepEqual(helpers.unwrapHandlersResponse({ handlers: { '.dx': { executable: 'mnova' } } }), {
    '.dx': { executable: 'mnova' }
  });
  assert.deepEqual(helpers.unwrapHandlersResponse({ handlers: ['bad'] }), {});
  assert.deepEqual(helpers.unwrapHandlersResponse(null), {});
  assert.deepEqual(helpers.unwrapHandlersResponse([]), {});
});

test('extractTokenFromSearch reads pairing token from query string safely', () => {
  assert.equal(helpers.extractTokenFromSearch('?token=abc_123&foo=bar'), 'abc_123');
  assert.equal(helpers.extractTokenFromSearch('token=%20tok%20'), 'tok');
  assert.equal(helpers.extractTokenFromSearch('?foo=bar'), '');
  assert.equal(helpers.extractTokenFromSearch(''), '');
});

test('computeVersionPillState classifies current, unpatched (yellow), outdated (red), disabled, and untrusted URLs', () => {
  const current = helpers.computeVersionPillState('0.1.0', {
    currentVersion: '0.1.0',
    latestVersion: '0.1.0',
    severity: 'current'
  });
  assert.equal(current.label, 'v0.1.0');
  assert.equal(current.pillClass, '');
  assert.equal(current.showReleaseLink, false);
  assert.match(current.summary, /ChemDesktop/);

  const unpatched = helpers.computeVersionPillState('0.1.0', {
    currentVersion: '0.1.0',
    latestVersion: '0.1.2',
    severity: 'unpatched',
    releaseUrl: 'https://github.com/Chemotion/ChemDesktop/releases/tag/v0.1.2'
  });
  assert.equal(unpatched.pillClass, 'version-unpatched');
  assert.equal(unpatched.showReleaseLink, true);
  assert.equal(unpatched.releaseUrl, 'https://github.com/Chemotion/ChemDesktop/releases/tag/v0.1.2');

  const outdated = helpers.computeVersionPillState('0.1.0', {
    currentVersion: '0.1.0',
    latestVersion: '0.2.0',
    severity: 'outdated',
    releaseUrl: 'https://evil.example/bad'
  });
  assert.equal(outdated.pillClass, 'version-outdated');
  assert.equal(outdated.showReleaseLink, true);
  assert.equal(outdated.releaseUrl, 'https://github.com/Chemotion/ChemDesktop/releases/latest');

  const disabled = helpers.computeVersionPillState('0.1.0', {
    currentVersion: '0.1.0',
    severity: 'disabled',
    disabled: true,
    disabledUntil: '2126-11-27T09:00:00Z'
  });
  assert.equal(disabled.pillClass, 'version-disabled');
  assert.equal(disabled.disabled, true);
  assert.match(disabled.detail, /2126/);
});

test('notification helpers format unread badges, profile summaries, and relative timestamps', () => {
  assert.equal(helpers.formatUnreadBadge(0), '');
  assert.equal(helpers.formatUnreadBadge(-3), '');
  assert.equal(helpers.formatUnreadBadge(5), '5');
  assert.equal(helpers.formatUnreadBadge(120), '99+');

  assert.deepEqual(helpers.summarizeProfileStatus([]), {
    total: 0,
    connected: 0,
    expired: 0,
    offline: 0,
    hasExpired: false,
    summaryLabel: 'No ELN paired'
  });

  const mixed = helpers.summarizeProfileStatus([
    { status: 'connected' },
    { status: 'offline' },
    { status: 'expired' }
  ]);
  assert.equal(mixed.hasExpired, true);
  assert.equal(mixed.expired, 1);
  assert.match(mixed.summaryLabel, /reconnect required/);

  const now = Date.parse('2026-11-30T12:00:00Z');
  assert.equal(helpers.formatRelativeTime('2026-11-30T11:59:30Z', now), 'just now');
  assert.equal(helpers.formatRelativeTime('2026-11-30T11:45:00Z', now), '15m ago');
  assert.equal(helpers.formatRelativeTime('2026-11-30T09:00:00Z', now), '3h ago');
  assert.equal(helpers.formatRelativeTime('2026-11-28T12:00:00Z', now), '2d ago');
});

test('parseModuleHash sanitizes valid and invalid module hashes', () => {
  assert.equal(helpers.parseModuleHash('#notifications'), 'notifications');
  assert.equal(helpers.parseModuleHash('#Assistant_1'), 'assistant_1');
  assert.equal(helpers.parseModuleHash('locallink'), 'locallink');
  assert.equal(helpers.parseModuleHash('#../evil'), '');
  assert.equal(helpers.parseModuleHash('#-bad'), '');
  assert.equal(helpers.parseModuleHash(''), '');
});

test('normalizeAccessToken forgives spaces, underscores, capitals and padding', () => {
  assert.equal(helpers.normalizeAccessToken('acid-zoom-crane-jolt'), 'acid-zoom-crane-jolt');
  assert.equal(helpers.normalizeAccessToken('  Acid Zoom  crane_JOLT '), 'acid-zoom-crane-jolt');
  assert.equal(helpers.normalizeAccessToken('acid--zoom-crane-jolt-'), 'acid-zoom-crane-jolt');
  assert.equal(helpers.normalizeAccessToken('   '), '');
  assert.equal(helpers.normalizeAccessToken(undefined), '');
});

test('formatElnPath turns ELN paths into readable crumbs', () => {
  assert.equal(helpers.formatElnPath('sample/203247/analysis/1288451/dataset/1288452'),
    'Sample 203247 › Analysis 1288451 › Dataset 1288452');
  assert.equal(helpers.formatElnPath('/reports//2024/'), 'Reports 2024');
  assert.equal(helpers.formatElnPath('misc/notes'), 'Misc › Notes');
  assert.equal(helpers.formatElnPath(''), '');
  assert.equal(helpers.formatElnPath(null), '');
});

test('displayOrigin drops the scheme and trailing slash', () => {
  assert.equal(helpers.displayOrigin('https://eln.example.org/'), 'eln.example.org');
  assert.equal(helpers.displayOrigin('http://127.0.0.1:3000'), '127.0.0.1:3000');
  assert.equal(helpers.displayOrigin(''), 'Unknown ELN');
});

test('fileStatus gives one status per file and refuses expired uploads', () => {
  const now = 1_000_000;
  assert.equal(helpers.fileStatus({ IsEdited: true, Exp: now + 60 }, now).key, 'edited');
  assert.equal(helpers.fileStatus({ IsEdited: true, Exp: now + 60 }, now).uploadable, true);
  const expired = helpers.fileStatus({ IsEdited: true, Exp: now - 1 }, now);
  assert.equal(expired.key, 'expired');
  assert.equal(expired.uploadable, false);
  assert.match(expired.title, /open the file again from Chemotion ELN/i);
  assert.equal(helpers.fileStatus({ IsCreated: true, Exp: 0 }, now).key, 'new');
  assert.equal(helpers.fileStatus({ IsEdited: true, IsKept: true }, now).key, 'kept');
  assert.equal(helpers.fileStatus({ Exp: now - 1 }, now).key, 'unchanged');
});

test('countUploads counts ready and expired files across groups', () => {
  const now = 1_000_000;
  const groups = [
    { origin: 'a', files: [{ IsEdited: true, Exp: now + 5 }], folders: [
      { name: 'x', files: [{ IsEdited: true, Exp: now - 5 }, { IsCreated: true }, {}] }
    ] },
    { origin: 'b', files: null, folders: null }
  ];
  assert.deepEqual(helpers.countUploads(groups, now), { total: 4, ready: 2, expired: 1 });
  assert.deepEqual(helpers.countUploads(null, now), { total: 0, ready: 0, expired: 0 });
});

test('unquotePath strips the quotes Windows "Copy as path" adds', () => {
  assert.equal(helpers.unquotePath('"C:\\Program Files\\x.exe"'), 'C:\\Program Files\\x.exe');
  assert.equal(helpers.unquotePath('  "/usr/bin/x"  '), '/usr/bin/x');
  assert.equal(helpers.unquotePath('/usr/bin/x'), '/usr/bin/x');
  assert.equal(helpers.unquotePath('"unbalanced'), '"unbalanced');
});
