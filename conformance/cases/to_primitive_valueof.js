// known-broken: ToPrimitive never calls valueOf
const o = { valueOf() { return 41 } }
return o + 1
