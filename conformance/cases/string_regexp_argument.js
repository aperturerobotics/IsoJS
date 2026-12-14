const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => 'abc'.startsWith(/a/));
t(() => 'abc'.endsWith(/c/));
t(() => 'abc'.includes(/b/));
