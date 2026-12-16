// host: fixture
// An asynchronous host failure the program does not catch ends the run with
// its kind.
console.log('before')
await host.laterFail('failure')
console.log('after')
