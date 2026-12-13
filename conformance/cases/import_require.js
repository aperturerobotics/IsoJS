const r = [typeof require, require.name, require.length];
r.push(require('Math') === Math, require('JSON').stringify([1]));
r.push(Object.keys(require('url')), Object.keys(require('util')));
for (const s of ['nope', './x', '/x', 'file:x', 'node:fs', 'fs/promises', 'std:x', 'bun', 'path/posix']) {
  try { require(s); } catch (e) { r.push(e.name + ': ' + e.message); }
}
try { require(1); } catch (e) { r.push(e.name + ': ' + e.message); }
const ok = await import('Math');
r.push(ok.default === Math, Object.keys(ok), ok === await import('node:Math'));
r.push(await import({ toString() { return 'JSON'; } }).then(n => typeof n.default.parse));
r.push(await import('JSON', { with: {} }).then(() => 'opts'));
r.push(await import('nope').then(() => 1, e => e.name + ': ' + e.message));
return r;
