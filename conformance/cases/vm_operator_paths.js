function main() {
  const out = [];
  const t = (f) => { try { out.push(String(f())); } catch (e) { out.push(e.name + ':' + e.message); } };
  function am(a, b, c) { return a + b * c; }
  function sm(a, b, c) { return a - b * c; }
  function ms(a, b, c) { return a * b - c; }
  t(() => am(1, 1n, 2)); t(() => sm(1, 1n, 2)); t(() => ms(1n, 2, 3));
  const m = new Map([[1, 2]]);
  t(() => { const {size} = m; return size; });
  t(() => { const k = 'si' + 'ze'; const {[k]: s} = m; return s; });
  t(() => { const k = 'si' + 'ze'; return m[k]; });
  t(() => { m.size += 1; return m.size; });
  class A { get g() { return () => 'got'; } get h() { return 'h'; } }
  class B extends A { f() { return super.g(); } k() { return super.h; } }
  t(() => new B().f()); t(() => new B().k());
  function* gen() { try { yield 1; } catch (e) { out.push('caught ' + e); } yield 2; }
  t(() => { const it = gen(); it.next(); return JSON.stringify(it.throw('x')); });
  t(() => { const it = gen(); it.next(); return JSON.stringify(it.return(5)); });
  function* inner() { yield 1; yield 2; }
  function* outer() { const r = yield* inner(); return r; }
  t(() => { const it = outer(); it.next(); return JSON.stringify(it.return(7)); });
  t(() => { const it = outer(); it.next(); try { it.throw(3); } catch (e) { return 'th ' + e; } });
  t(() => { let x = 1; x--; let y = 'a'; y--; return x + ',' + y; });
  t(() => { const o = {}; Object.defineProperty(o, 'x', {get() { return 1; }}); return [...[1, 2], ...'ab'].join(); });
  t(() => { const s = Symbol.iterator; const o = {[s]: 1}; return typeof o[Symbol.iterator]; });
  t(() => { let a = 1, b = 2; const r = [a + b, 1.5 + 2.5]; return r.join(); });
  return out;
}
main()
