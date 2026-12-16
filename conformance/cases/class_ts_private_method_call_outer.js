// lang: typescript
class A { declare #x: number; m() { return g(this.#x).#x(); } }
function g(v: any) { return v; }
