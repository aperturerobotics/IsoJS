const o = { m() { return super.toString === Object.prototype.toString } }
console.log(o.m())
