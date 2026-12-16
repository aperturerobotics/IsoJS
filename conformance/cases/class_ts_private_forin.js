// lang: typescript
class A { declare #x: number; m() { for (this.#x in {}); } }
1
