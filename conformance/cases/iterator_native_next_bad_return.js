// Iterators whose next is a bound native or a native returning a non-object,
// and a return() answering a non-object when Array.from, destructuring,
// for of and new Map close them.
const ai = [1, 2].values();
const bound = { [Symbol.iterator]() { return { next: ai.next.bind(ai) }; } };
for (const x of bound) console.log('bound', x);
console.log([...{ [Symbol.iterator]() { const m = new Map([[1, 2]]).entries(); return { next: m.next.bind(m) }; } }].length);
try { for (const x of { [Symbol.iterator]() { return { next: Math.random }; } }) console.log(x); } catch (e) { console.log(String(e)); }
const badReturn = () => ({ [Symbol.iterator]() { return { next() { return { value: 1, done: false }; }, return() { console.log('ret called'); return 1; } }; } });
try { Array.from(badReturn(), () => { throw new Error('map'); }); } catch (e) { console.log(String(e)); }
try { const [a] = badReturn(); console.log(a); } catch (e) { console.log(String(e)); }
try { for (const x of badReturn()) break; } catch (e) { console.log(String(e)); }
try { new Map(badReturn()); } catch (e) { console.log(String(e)); }
