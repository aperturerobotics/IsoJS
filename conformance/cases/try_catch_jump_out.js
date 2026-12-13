// Leaving a try block that has only a catch pops its handler.
function f() { for (;;) { try { break } catch (e) { return 'stale' } } throw 'x' }
function g() { for (let i = 0; i < 2; i++) { try { continue } catch (e) { return 'stale' } } throw 'y' }
function h() { l: { try { break l } catch (e) { return 'stale' } } throw 'z' }
function k() { for (;;) { try { try { break } catch (e) { return 'inner' } } finally { } } throw 'w' }
function m() { try { return 1 } catch (e) { return 'stale' } }
const out = []
for (const fn of [f, g, h, k, m]) {
  try { out.push(fn()) } catch (e) { out.push('outer ' + e) }
}
return out
