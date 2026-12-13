const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } };
return [
  t(() => [10, 9, 1, 2, 100].sort()), t(() => [3, NaN, -0, 0, -Infinity, 1, NaN, Infinity].sort().map(x => Object.is(x, -0) ? '-0' : String(x))),
  t(() => [3n, 1, 2n, 0.5, NaN, -1n].sort().map(String)), t(() => [10, '9', 1].sort()), t(() => ['b', undefined, 'a', , 'c'].sort()),
  t(() => [{}, 1].sort()), t(() => [{}].sort()), t(() => [[2], [10], [1]].sort()), t(() => [new Error('b'), new TypeError('a')].sort().map(String)),
  t(() => [/b/, /a/].sort().map(String)), t(() => [new Date(10), new Date(9)].sort().map(d => d.getTime())), t(() => [() => 1, 2].sort()),
  t(() => [{ toString() { return 'b' } }, 'a'].sort()), t(() => [true, false, null, 'nul'].sort()), t(() => [10, 9, 1].toSorted()),
  t(() => [new Uint8Array([2]), new Uint8Array([1])].sort().map(String)), t(() => [new Map(), 1].sort()), t(() => [Symbol.iterator, 'a'].sort().map(String)),
  t(() => [[], {}].toSorted()), t(() => [2, 1].sort(undefined)), t(() => [1e21, 2, 1e-7].sort().map(String)), t(() => [5, 1, 4].sort((a, b) => b - a)),
  t(() => [new Uint16Array([2]), 1].sort()),
];
