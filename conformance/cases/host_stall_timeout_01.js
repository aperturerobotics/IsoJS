// host: fixture
// limits: timeout=50
// A wait the host never ends runs into the timeout.
console.log("before")
await host.stall()
console.log("after")
