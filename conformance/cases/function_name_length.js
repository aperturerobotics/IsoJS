// known-broken: functions lack name and length
function f(a, b = 1, ...c) {}
return [f.length, f.name, ({ m() {} }).m.name]
