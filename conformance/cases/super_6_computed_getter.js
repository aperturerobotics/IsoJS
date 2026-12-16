const k = "g"
const o = { get [k]() { return super.hasOwnProperty === Object.prototype.hasOwnProperty }, set [k + "s"](v) { this.r = super.valueOf === Object.prototype.valueOf } }
o.gs = 1
console.log(o.g, o.r)
