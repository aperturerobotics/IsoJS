// Stack lines of for...of, for...in, object spread and object rest failures.
const out = [];
const t = (f) => { try { f() } catch (e) { out.push(String(e.stack).split("\n").slice(0, 2).join(" | ")) } };
const n = null, p = Promise.resolve(1);
t(() => { for (const x of 5) {} });
t(() => { for (const x of (5)) {} });
t(() => { for (const x of
  n) {} });
t(() => { for (const k in (p)) {} });
t(() => { ({ a: 1,
  ...p }) });
t(() => { const { ...r } =
  p });
t(() => { for (const [a] of [5]) {} });
return out;
