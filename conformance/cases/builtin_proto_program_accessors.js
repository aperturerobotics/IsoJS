// Getters a program adds to Symbol.prototype and Promise.prototype, and
// setters that Object.assign and callbacks run.
try { Object.defineProperty(Symbol.prototype, 'foo', { get() { return 'sym getter ' + typeof this; }, configurable: true }); console.log(Symbol.iterator.foo); } catch (e) { console.log(String(e)); }
try { Object.defineProperty(Promise.prototype, 'gg', { get() { return 'promise getter'; }, configurable: true }); const { gg } = Promise.resolve(1); console.log(gg); } catch (e) { console.log(String(e)); }
const t = { set a(v) { console.log('setter a', v); } };
try { Object.assign(t, { a: 1 }); console.log('assigned'); } catch (e) { console.log(String(e)); }
try { Array.prototype.push.call({ set 0(v) { console.log('set 0', v); }, length: 0 }, 5); } catch (e) { console.log(String(e)); }
try { const o = { set x(v) { console.log('x set', v); } }; JSON.parse('{"x":1}', function (k, v) { return v; }); [1].forEach(function () { o.x = 2; }); } catch (e) { console.log(String(e)); }
try { const o = { get only() { return 1; } }; Object.assign(o, { only: 2 }); } catch (e) { console.log(String(e)); }
Promise.resolve(0)
