// host: fixture
// An asynchronous call gets copies of the bytes of the typed arrays it is
// passed: the program runs on while the call works, so a later write is not
// the host's.
const u = new Uint16Array([1, 2])
const p = host.later(u, new Uint8Array([3]))
u[0] = 9
const [back, bytes] = await p
return [[...u], back instanceof Uint16Array, [...back], back.buffer === u.buffer, [...bytes]]
