// lang: typescript
let z = 1
class A { declare #x: number; m() { return this.#x } }
function f() { return z.#q }
