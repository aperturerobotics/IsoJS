// lang: typescript
class A { declare #x: number; async m() { return import("x", { with: this.#x }); } }
