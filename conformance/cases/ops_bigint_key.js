const o = {}
o[10n] = 1
o[null] = 2
o[undefined] = 3
o[true] = 4
console.log(Object.keys(o), o["10"], o.null)
