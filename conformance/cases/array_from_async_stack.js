// Array.fromAsync runs an internal prelude; a stack from a rejection or a
// throwing mapper shows only program frames.
const top = (e) => [e.message, String(e.stack).split("\n").slice(0, 3)];
const r1 = await Array.fromAsync({ length: 1, 0: Promise.reject(new Error("x")) }).then(() => "ok", top);
const r2 = await Array.fromAsync([1], () => { throw new Error("m"); }).then(() => "ok", top);
const r3 = await Array.fromAsync((async function* () { yield 1; throw new Error("g"); })()).then(() => "ok", top);
const r4 = await Array.fromAsync([1, 2], async (v) => { await null; if (v === 2) throw new Error("a"); return v; }).then(() => "ok", top);
for (const r of [r1, r2, r3, r4]) console.log(JSON.stringify(r));
