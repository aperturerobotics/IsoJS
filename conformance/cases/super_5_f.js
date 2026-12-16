const o = { get w() { return super.hasOwnProperty("w") } }
console.log(o.w)
