async function f() { await using x = null; return 1; } return f();
