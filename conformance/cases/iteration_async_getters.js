async function ta(name, f) { try { console.log(name, JSON.stringify(await f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
(async function () {
  await ta("plain", async () => { for await (var x of {}); });
  await ta("num", async () => { for await (var x of 5); });
  await ta("cnt", async () => { var c = 0; var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { c++; return undefined; } }); try { for await (var x of s); } catch (e) { return [c, e.message]; } });
  await ta("cnt2", async () => { var c = 0; var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { c++; return function* () { yield 1; }; } }); var r = []; for await (var x of s) r.push(x); return [c, r]; });
  await ta("cnt3", async () => { var c = 0; var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { c++; return 5; } }); try { for await (var x of s); } catch (e) { return [c, e.message]; } });
  await ta("ys", async () => { var c = 0; var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { c++; return undefined; } }); async function* g() { yield* s; } try { for await (var x of g()); } catch (e) { return [c, e.message]; } });
})();
