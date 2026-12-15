// Literals built along the same shared shapes, with repeated keys, an
// accessor replaced by data and data replaced by an accessor.
const out = [];
for (let i = 0; i < 3; i++) {
  const a = { x: i, y: 1 };
  const b = { x: i, x: i + 10, y: 2, x: i + 20 };
  const c = { get x() { return 'g'; }, x: i };
  const d = { x: i, get x() { return 'h' + i; } };
  out.push([JSON.stringify(a), JSON.stringify(b), Object.keys(b).join(''), c.x, d.x, JSON.stringify(Object.getOwnPropertyDescriptor(c, 'x'))].join(' '));
}
return out.join(' | ');
