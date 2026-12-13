// The result crosses to the host as JSON: getters run, promises settle, toJSON
// receives its key, and symbols, functions, Sets and errors take their forms.
const log = [];
const shared = [1];
return {
  sym: Symbol.iterator,
  fn: () => 1,
  undef: undefined,
  list: [undefined, () => 1, Symbol.iterator, , NaN, -Infinity],
  set: new Set([1, new Set(['a'])]),
  map: new Map([[1, 2]]),
  err: Object.assign(new TypeError('x'), { code: 7 }),
  named: Object.assign(new Error('m'), { name: 'Own', extra: 1 }),
  re: /re/g,
  get g() { return 5 },
  p: Promise.resolve([Promise.resolve(4)]),
  tj: { toJSON(k) { log.push('tj:' + k); return 'k=' + k } },
  tjs: [{ toJSON(k) { log.push('tjs:' + k); return { toJSON() { return 1 } } } }],
  date: new Date(0),
  bad: new Date(NaN),
  mine: Object.assign(new Date(0), { toJSON: () => 'mine' }),
  order: { 2: 'b', 1: 'a', x: 'x' },
  proto: JSON.parse('{"__proto__": 1, "a": 2}'),
  hidden: Object.defineProperty({ shown: 1 }, 'h', { value: 1 }),
  [Symbol.iterator]: 1,
  lone: { ['\ud800']: '\udc00x' },
  twice: { x: shared, y: shared },
  log,
};
