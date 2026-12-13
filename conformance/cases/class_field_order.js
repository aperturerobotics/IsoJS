// known-broken: class construction unsupported
const log = []
class B { constructor() { log.push('B') } }
class A extends B { a = log.push('fa'); constructor() { log.push('pre'); super(); log.push('post') } }
new A()
return log
