class B { constructor() { this.a = 1; this.b = 2; } }
class A extends B {
  constructor() {
    super();
    const f = () => this.a + this.b;
    const g = () => () => this.a * 10;
    console.log(f(), g()());
  }
}
new A();
