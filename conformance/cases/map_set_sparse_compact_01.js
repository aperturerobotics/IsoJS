for (const T of [Map, Set]) {
  const m = new T();
  const add = (k) => (T === Map ? m.set(k, k) : m.add(k));
  for (let i = 0; i < 200; i++) add(i);
  for (let i = 1; i <= 101; i++) m.delete(i);
  m.delete(0);
  for (let i = 102; i < 170; i++) m.delete(i);
  add(500);
  console.log(T.name, m.size, [...m.keys()].slice(0, 4));
}
