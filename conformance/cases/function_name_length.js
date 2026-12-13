function f(a, b = 1, ...c) {}
return [f.length, f.name, ({ m() {} }).m.name]
