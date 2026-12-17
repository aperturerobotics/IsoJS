// A replacement whose output passes the 16 MiB string cap fails as the
// reference's replace does, checked after each match.
const s = "a".repeat(1 << 20)
try { s.replace(/a{64}/g, "$&".repeat(18)) } catch (e) { console.log(e.name, e.message) }
console.log(s.replace(/a{64}/g, "$&".repeat(15)).length)
