function T(name, f) { try { const r = f(); console.log(name, typeof r === 'string' ? r : JSON.stringify(r)); } catch (e) { console.log(name, 'throws', e.constructor.name, e.message); } }
function* g() { yield 1; yield 2; }
T('running', () => { const it = (function* () { yield [...it]; })(); return it.next(); });
T('runningFrom', () => { const it = (function* () { yield Array.from(it); })(); return it.next(); });
T('runningNext', () => { const it = (function* () { yield it.next(); })(); return it.next(); });
T('takeZero', () => g().take(0).next());
T('takeZeroRet', () => { const h = g().take(1); return [h.return(), h.next()]; });
T('dropRet', () => { const h = g().drop(1); return [h.return(), h.next()]; });
T('mapRetStarted', () => { const h = g().map(x => x); h.next(); return [h.return(), h.next()]; });
T('flatMapRet', () => { const h = g().flatMap(x => g()); h.next(); return [h.return(), h.next()]; });
T('destructClose', () => { const it = g(); const [a] = it; return [a, it.next()]; });
T('destructNotStarted', () => { const it = g(); const [] = it; return it.next(); });
T('zipish', () => { const a = g(); a.return(5); return [...a]; });
T('throwNotStarted', () => { const a = g(); try { a.throw(new Error('x')); } catch (e) { return [e.message, a.next()]; } });
T('helperThrow', () => { const h = g().filter(x => true); try { h.throw(1); } catch (e) { return e; } });
T('iterFromGen', () => { const w = Iterator.from(g()); return [w.return(), w.next()]; });
T('callMath', () => Math());
T('callMap', () => (new Map)());
T('callNum', () => (1)());
T('callNs', () => console());
T('callJSON', () => JSON.parse.call.call(JSON));
T('nsSym', () => [Math[Symbol.iterator], console[Symbol.toStringTag], JSON[Symbol.iterator]]);
T('boot', () => { const old = Math.max; const r = []; for (let i = 0; i < 3; i++) { Math.max = i; r.push(Math.max); } Math.max = old; return r; });
T('bootRO', () => { const r = []; for (let i = 0; i < 3; i++) { Math.PI = i; r.push(Math.PI); } return r; });
T('bootProto', () => { const r = []; const o = Array.prototype.at; for (let i = 0; i < 3; i++) { Array.prototype.at = i; r.push([].at); } Array.prototype.at = o; return r; });
T('wide', () => { const r = []; for (const n of [12, 20, 40, 60]) { const o = {}; for (let i = 0; i < n; i++) o['p' + i] = i; for (let k = 0; k < 3; k++) { o.p5 = k; o.p11 = k; r.push(o.p5 + o.p11); } } return r; });
T('wideFn', () => { function set(o, v) { o.p10 = v; return o.p10; } const r = []; for (const n of [12, 20, 40, 60]) { const o = {}; for (let i = 0; i < n; i++) o['p' + i] = i; r.push(set(o, 1), set(o, 2)); } return r; });
T('wideFrozen', () => { function set(o, v) { o.p10 = v; return o.p10; } const o = {}; for (let i = 0; i < 20; i++) o['p' + i] = i; set(o, 1); Object.defineProperty(o, 'p10', { writable: false }); return [set(o, 5), o.p10]; });
