const o = { v: 1, m() { return [1].map(() => this.v) } }
return o.m()
