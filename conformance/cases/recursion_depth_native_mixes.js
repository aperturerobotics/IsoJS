// Recursion through stacked native callbacks of several kinds stops at the
// same program depth with the same error.
const out = [];
let d = 0;
const t = (name, f) => { d = 0; try { f(); out.push(name + ' ok'); } catch (e) { out.push(name + ' ' + d + ' ' + e.constructor.name + ': ' + e.message); } };
const viaMap = () => { d++; return [1].map(() => Math.max({valueOf: viaMap}))[0]; };
t('map', viaMap);
const viaSort = () => { d++; return [2, 1].sort((a, b) => Math.max({valueOf: viaSort}) - a)[0]; };
t('sort', viaSort);
const viaFrom = () => { d++; return Array.from([1], () => [1].reduce(() => Math.max({valueOf: viaFrom}), 0))[0]; };
t('from', viaFrom);
const viaGet = () => { d++; const o = {get x() { return Math.max({valueOf: viaGet}); }}; return [o].map((p) => p.x)[0]; };
t('get', viaGet);
const viaJson = () => { d++; return JSON.stringify({toJSON: viaJson}); };
t('json', viaJson);
console.log(out.join('\n'));
