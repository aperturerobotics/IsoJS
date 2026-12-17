// Appending to an array while Array.prototype has an accessor: the write
// leaves the fast append (vm.rs 1613) and still appends.
try { Object.defineProperty(Array.prototype, 'twice', { get() { return this.length * 2; }, configurable: true }); console.log('defined'); } catch (e) { console.log('A', e.message); }
const a = [0, 1];
for (let i = 0; i < 3; i++) a[a.length] = 'x' + i;
console.log(a.length, a.twice, JSON.stringify(a));
const b = []; b[0] = 1; b[1] = b[0] + 1; console.log(b, b.twice);
