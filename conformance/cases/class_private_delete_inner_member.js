class A { #x; m() { return delete this.#x.y; } }
new A().m();
