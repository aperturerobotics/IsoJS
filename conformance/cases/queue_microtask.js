const log = []
queueMicrotask(() => log.push('m'))
log.push('s')
await null
return log
