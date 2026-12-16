// lang: typescript
class A { declare #x: number; m() { ({ ...this.#x } = {}) } }
1
