// host: fixture
const a = host.value("failure")
function f() { throw a }
f()
