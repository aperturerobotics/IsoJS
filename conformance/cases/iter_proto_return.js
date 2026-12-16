const log = []
function mk(opts) {
  let i = 0
  const res = (done, value) => opts.resGetters ? { get done() { log.push("done"); return done }, get value() { log.push("value"); return value } } : { done, value }
  const it = {}
  const next = function () { i++; if (opts.nextThrows && i === 2) throw new Error("next threw"); return res(i > 3, i) }
  if (opts.nextGetter) Object.defineProperty(it, "next", { get() { log.push("get next"); if (opts.nextGetterThrows) throw new Error("get next threw"); return next } })
  else it.next = next
  if (opts.ret !== undefined) {
    if (opts.retGetter) Object.defineProperty(it, "return", { get() { log.push("get return"); return opts.ret } })
    else it.return = opts.ret
  }
  if (opts.thr !== undefined) it.throw = opts.thr
  const src = {}
  if (opts.iterGetter) Object.defineProperty(src, Symbol.iterator, { get() { log.push("get iter"); if (opts.iterGetterThrows) throw new Error("get iter threw"); return () => it } })
  else src[Symbol.iterator] = opts.iterValue !== undefined ? opts.iterValue : () => it
  return src
}
const uses = {
  forOf(s) { const o = []; for (const x of s) { o.push(x); if (x === 2) break } return o },
  spread(s) { return [...s] },
  destr(s) { const [a, b] = s; return [a, b] },
  destrRest(s) { const [a, ...r] = s; return [a, r] },
  from(s) { return Array.from(s) },
  args(s) { return Math.max(...s) },
  ystar(s) { function* g() { const r = yield* s; return r } return [...g()] },
  ystarEarly(s) { function* g() { yield* s } const it = g(); it.next(); return it.return(9) },
  ystarThrow(s) { function* g() { yield* s } const it = g(); it.next(); return it.throw(new Error("in")) },
  set(s) { return [...new Set(s)] },
}
function run(name, opts) {
  for (const [u, f] of Object.entries(uses)) {
    log.length = 0
    try { console.log(name, u, JSON.stringify(f(mk(opts))), log.join(",")) } catch (e) { console.log(name, u, "threw", e.name, e.message, log.join(",")) }
  }
}
run("retGetter", { ret: function () { log.push("return called"); return {} }, retGetter: true })
run("retPrim", { ret: function () { return 1 } })
run("retThrows", { ret: function () { throw new Error("ret threw") } })
run("thrFn", { thr: function (e) { log.push("throw " + e.message); return { done: true, value: "t" } } })
run("thrNotFn", { thr: 5, ret: function () { log.push("ret"); return {} } })
