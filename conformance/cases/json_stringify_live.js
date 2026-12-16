const out = [];
out.push(JSON.stringify({a: 1, b: 2}, function (k, v) { if (k === 'a') this.b = 9; return v; }));
out.push(JSON.stringify({a: 1, b: 2}, function (k, v) { if (k === 'a') delete this.b; return v; }));
out.push(JSON.stringify({a: 1, b: 2}, function (k, v) { if (k === 'a') this.c = 3; return v; }));
out.push(JSON.stringify([1, 2, 3], function (k, v) { if (k === '0') this.length = 1; return v; }));
const o = {a: {toJSON() { o.b = 'changed'; return 1; }}, b: 2};
out.push(JSON.stringify(o));
out.push(JSON.stringify({get a() { return 5; }, b: [1]}));
out.push(JSON.stringify({a: [1, {b: 2}]}, ['a', 'b']));
out
