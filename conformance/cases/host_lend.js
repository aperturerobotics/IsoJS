// host: fixture
// A sync call borrows the bytes of the typed arrays it is passed: a write the
// host makes during the call is the program's, through every view.
const buf = new ArrayBuffer(4)
const a = new Uint8Array(buf)
const b = new Uint16Array(buf, 2, 1)
a.set([1, 2, 3, 4])
host.bump(b)
const before = [...a]
host.bump(new Uint8Array(buf, 0, 1))
host.bump(a)
return [before, [...a], [...b]]
