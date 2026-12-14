const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => new URLSearchParams(5).toString());
t(() => new URLSearchParams(() => 1).toString());
t(() => new URLSearchParams(Math).toString());
t(() => new URLSearchParams([[1]]).toString());
t(() => new URLSearchParams([[1, 2, 3]]).toString());
t(() => new URLSearchParams(true).toString());
t(() => new Headers(5));
t(() => new Headers(Math));
