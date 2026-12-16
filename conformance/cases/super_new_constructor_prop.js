class A extends Object { m() { return new super.constructor(); } }
console.log(new A().m() instanceof Object);
