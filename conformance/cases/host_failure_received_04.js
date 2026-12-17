// host: fixture
await host.laterFail("failure").then(null, e => Promise.reject(e))
