const o = { get w() { return super.constructor === Object } }
console.log(o.w)
