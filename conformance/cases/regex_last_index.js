// known-broken: global regex ignores lastIndex
const r = /a/g
return [r.test('aa'), r.lastIndex, r.test('aa'), r.lastIndex, r.test('aa'), r.lastIndex]
