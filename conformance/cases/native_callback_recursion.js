function T(name, f) { try { const r = f(); console.log(name, typeof r === 'string' ? r : JSON.stringify(r)); } catch (e) { console.log(name, 'throws', e.constructor.name, e.message); } }
T('valueOfRec', () => { const o = { valueOf() { return +o; } }; return +o; });
T('toPrimRec', () => { const o = { [Symbol.toPrimitive]() { return `${o}`; } }; return `${o}`; });
T('toStringRec', () => { const o = { toString() { return String(o); } }; return String(o); });
T('toJSONRec', () => { const o = { toJSON() { return JSON.stringify(o); } }; return JSON.stringify(o); });
T('sortRec', () => { function c(a, b) { [2, 1].sort(c); return a - b; } return [2, 1].sort(c); });
T('iterRec', () => { const o = { [Symbol.iterator]() { return [...o][Symbol.iterator](); } }; return [...o]; });
T('boundValueOfRec', () => { const o = {}; o.valueOf = function () { return +o; }.bind(null); return +o; });
T('nativeRec', () => { const o = {}; o.valueOf = Function.prototype.call.bind(function () { return +o; }); return +o; });
