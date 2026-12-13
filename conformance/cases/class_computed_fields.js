const log = []
let i = 0
class A { [(log.push('k1'), 'a' + i++)] = (log.push('v1'), 1); static [(log.push('k2'), 's')] = 2; [(log.push('k3'), 'b')] = 3 }
log.push('mid')
const a = new A()
return [log, Object.keys(a), A.s]
