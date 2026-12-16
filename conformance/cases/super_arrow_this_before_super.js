class A extends Object {
  constructor() {
    const early = () => this;
    try { early(); } catch (e) { console.log(e.constructor.name); }
    super();
    console.log(early() === this);
  }
}
new A();
