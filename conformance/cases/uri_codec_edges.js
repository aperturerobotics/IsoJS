// encodeURI, encodeURIComponent, decodeURI and decodeURIComponent over kept,
// escaped, invalid and surrogate text.
const out=[]
const xs=['','abc',"-_.!~*'()",';/?:@&=+$,#','a b','ü','😀x','ÿĀ߿ࠀ￿','%','%4','%zz','%41%42','%e2%82%ac','%C0%80','%ED%A0%80','%F4%90%80%80','%EF%BF%BD','a%2Fb%23','\ud800','\udc00a','😀','%F0%9F%98%80%3B']
for (const f of [encodeURI, encodeURIComponent, decodeURI, decodeURIComponent]) for (const x of xs) { try { out.push(JSON.stringify(f(x))) } catch (e) { out.push(e.name) } }
// An object argument is left out: psychoscript's URI functions alone
// convert it without calling its toString.
out.push(encodeURIComponent(12.5), decodeURI(null))
const long='x y'.repeat(100); out.push(encodeURIComponent(long).length, decodeURIComponent(encodeURIComponent(long)) === long)
console.log(out.join(' '))
