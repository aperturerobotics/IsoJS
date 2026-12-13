const pats = [['(', ''], ['a', 'uv'], ['[z-a]', ''], ['\\u{}', 'u'], ['(?<a>x)(?<a>y)', ''],
  ['\\p{Foo}', 'u'], ['[a&&b--c]', 'v'], ['(?ii:a)', ''], ['a{2,1}', ''], ['(?<=a)*', ''],
  ['\\k<b>(?<a>x)', ''], ['\\-', 'u'], ['\\', ''], ['[^\\q{ab}]', 'v']];
for (const [p, f] of pats) {
  try { new RegExp(p, f); console.log('ok', p) } catch (e) { console.log(e.name, e.message) }
}
for (const m of ['match', 'matchAll', 'search']) {
  try { 'x'[m]('a)') } catch (e) { console.log(e.message) }
}
const ok = [['\\k<a>', ''], ['(?<a>x)|(?<a>y)', ''], ['(?=a)*', ''], ['\\8\\1', ''], ['\\c1', ''], [']', '']];
return ok.map(([p, f]) => String(new RegExp(p, f)))
