// lang: typescript
class A { declare #x: number; m() { for (this.#x = 0; this.#x < 3; this.#x++); } }
1
