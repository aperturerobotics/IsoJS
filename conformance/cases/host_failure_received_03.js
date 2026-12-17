// host: fixture
const [r] = await Promise.allSettled([host.laterFail("failure")])
throw r.reason
