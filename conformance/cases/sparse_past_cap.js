// limits: array=4
function T(f) { try { console.log(String(f())); } catch (e) { console.log(e.name, e.message); } }
const mk = () => { const a = []; for (let i = 0; i < 6; i++) a[i] = i; return a; };
T(() => mk().length + ' ' + mk()[5]);
T(() => mk().join());
T(() => mk().toString());
T(() => JSON.stringify(mk()));
T(() => mk().indexOf(5));
T(() => mk().includes(5));
T(() => mk().map(x => x).length);
T(() => mk().filter(x => x > 3).join());
T(() => { let s = 0; mk().forEach(x => s += x); return s; });
T(() => mk().slice(2).length);
T(() => [...mk()].length);
T(() => { const r = []; for (const x of mk()) r.push(x); return r.length; });
T(() => Object.keys(mk()).length);
T(() => mk().reverse().length);
T(() => mk().reduce((a, b) => a + b));
T(() => mk().at(-1));
T(() => mk().pop());
T(() => mk().some(x => x == 5));
T(() => mk().find(x => x == 5));
T(() => mk().lastIndexOf(5));
T(() => mk().concat([1]).length);
T(() => mk().sort().length);
T(() => mk().fill(0).length);
T(() => Array.from(mk()).length);
T(() => mk().flat().length);
T(() => mk().entries().next().value);
