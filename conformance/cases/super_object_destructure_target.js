const o = { m() { ({ a: super.x } = { a: 1 }); } };
o.m();
