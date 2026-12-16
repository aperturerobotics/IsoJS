// lang: typescript
class A { declare #x: number; m() { return delete (this.#x as any); } }
