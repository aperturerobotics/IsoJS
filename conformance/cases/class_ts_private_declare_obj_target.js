// lang: typescript
class A { declare #x: number; m() { ({ a: this.#x } = { a: 1 }) } }
1
