class A extends Object { constructor() { super(); } m() { [super.x] = [1]; } }
new A().m();
