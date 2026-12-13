// known-broken: array literal holes become undefined elements
const a = [1, , 3]
return [a.length, 1 in a, Object.keys(a)]
