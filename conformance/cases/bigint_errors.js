const errs = []
for (const f of [() => 1n >>> 0n, () => 1n / 0n, () => 2n ** -1n, () => +1n, () => 1n * 2]) {
  try { f() } catch (e) { errs.push(e.name) }
}
return errs
