// A join past 1 << 24 text bytes throws a RangeError on every path to +,
// += and a template; a join of exactly that length is made.
function T(name, f) { try { const r = f(); console.log(name, typeof r === 'string' ? r : JSON.stringify(r)); } catch (e) { console.log(name, 'throws', e.constructor.name, e.message); } }
const half = 'a'.repeat(1 << 23);
const almost = 'b'.repeat((1 << 24) - 1);
const o = { s: half, toString() { return half; } };
T('exact', () => (half + half).length);
T('exactTpl', () => `${almost}x`.length);
T('add', () => (half + half + 'x').length);
T('addLocals', () => { const a = half + half; const b = 'x'; return (a + b).length; });
T('addProp', () => (o.s + o.s + 'x').length);
T('addNum', () => (almost + 12).length);
T('numAdd', () => (12 + almost).length);
T('addFloat', () => (almost + 1.5).length);
T('addObj', () => (half + o + 'x').length);
T('addBool', () => (almost + true).length);
T('plusEqLocal', () => { let t = ''; t += half; t += half; t += 'x'; return t.length; });
T('plusEqExpr', () => { let t = half; t += half; const r = (t += 'x'); return r.length; });
T('plusEqProp', () => { const p = { t: half }; p.t += half; p.t += 'x'; return p.t.length; });
T('plusEqElem', () => { const a = [half]; a[0] += half; a[0] += 'x'; return a[0].length; });
T('plusEqLoop', () => { let t = ''; for (let i = 0; i < 3; i++) t += half; return t.length; });
T('localStore', () => { const a = half + half; const b = 'x'; let c; c = a + b; return c.length; });
T('tpl', () => `${half}${half}x`.length);
T('tplMany', () => `${half}${'x'}${'y'}${'z'}${1}${2}${3}${4}${half}`.length);
T('tplNum', () => `${almost}${12}`.length);
T('concatMethod', () => almost.concat('xy').length);
T('after', () => (half + 'x').length);
