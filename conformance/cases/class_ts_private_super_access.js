// lang: typescript
class B {}
class A extends B { declare #x: number; m() { return super.y + this.#x } }
1
