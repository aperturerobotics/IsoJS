const o = { get w() { return super.x } }
Object.setPrototypeOf(o, {x: 2})
console.log(o.w)
