// A recursion through a native reaches the same program depth as plain
// recursion: native frames between program frames do not count toward
// the call stack bound.
const out = [];
let d = 0;
const run = (name, f) => { d = 0; try { f(); } catch (e) { out.push(name + ' ' + d + ' ' + e.message); } };
const viaMax = () => { d++; return Math.max({valueOf: viaMax}); };
run('max', viaMax);
const viaSub = () => { d++; return 1 - {valueOf: viaSub}; };
run('sub', viaSub);
const viaMap = () => { d++; return [1].map(viaMap)[0]; };
run('map', viaMap);
const plain = () => { d++; return plain() + 1; };
run('plain', plain);
const viaStr = () => { d++; return `${{toString: viaStr}}`; };
run('str', viaStr);
console.log(out.join('\n'));
