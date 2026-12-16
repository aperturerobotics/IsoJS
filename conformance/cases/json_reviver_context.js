const o = {a: 1};
const out = [];
out.push(JSON.parse(o) === o, JSON.parse([1, 2]));
JSON.parse('{"a":[1,2.50,"x"],"b":{"c":null}}', function (k, v, ctx) {
  out.push([k, typeof v, ctx && ctx.source, this === undefined ? 'u' : Array.isArray(this) ? 'arr' : typeof this]);
  return v;
});
out.push(JSON.parse('[1,2]', (k, v) => (k === '0' ? undefined : v)));
out.push(JSON.parse('{"a":1,"b":2}', function (k, v) { if (k === 'a') this.b = 9; return v; }));
out.push(JSON.stringify({a: 1, b: [1, {c: 2}]}, function (k, v) { out.push(k); return v; }));
out.push(JSON.stringify({a: 1, b: 2, 1: 3}, ['b', 1, 'a', 'b']));
out.push(JSON.stringify({x: {toJSON(k) { return 'T' + k; }}}));
out
