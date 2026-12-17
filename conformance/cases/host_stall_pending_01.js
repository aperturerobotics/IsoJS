// host: fixture
// limits: timeout=50
// A wait the host never ends, left pending: the run ends with the program.
const p = host.stall()
console.log(typeof p.then)
