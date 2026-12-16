const o = { f() { return this.v }, v: 2 }
console.log(o?.f(), o.f?.(), o?.["f"]?.(), null?.f())
