function main() {
  const out = [];
  for (const C of [Set, Map]) {
    const c = new C();
    const add = (i) => C === Set ? c.add(i) : c.set(i, i);
    for (let i = 0; i < 200; i++) add(i);
    const its = [c.keys(), c.keys(), c.keys()];
    its[0].next(); its[1].next(); its[1].next();
    for (let round = 0; round < 6; round++) {
      for (let i = round * 30; i < round * 30 + 25; i++) c.delete(i);
      for (let i = 0; i < 200; i += 7) c.delete(i + 1000 * round);
      for (let i = 0; i < 40; i++) add(1000 * (round + 1) + i);
      for (const it of its) { const r = it.next(); out.push(r.done ? 'd' : r.value); }
      for (let i = 0; i < 60; i += 2) c.delete(1000 * (round + 1) + i);
      const mid = [...c.keys()].slice(5, 50);
      for (const k of mid) c.delete(k);
      for (const it of its) { const r = it.next(); out.push(r.done ? 'd' : r.value); }
      out.push(c.size);
    }
    for (const it of its) out.push([...it].length);
    out.push(c.size);
  }
  return out.join();
}
main()
