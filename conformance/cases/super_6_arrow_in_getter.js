const o = { get w() { return (() => () => super.toString === Object.prototype.toString)()() } }
console.log(o.w)
