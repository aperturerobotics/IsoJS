// host: fixture
// A program may end before an asynchronous call it started settles.
const log = []
host.later(1).then(() => log.push('settled'))
host.laterFail('error').catch(() => log.push('caught'))
log.push('end')
return log
