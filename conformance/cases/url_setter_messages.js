const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
const u = new URL('http://a.com/p?q=1');
t(() => { u.href = 'not a url'; return u.href; });
t(() => { u.href = ''; return u.href; });
t(() => { u.searchParams = 1; });
t(() => { u.origin = 'x'; });
t(() => { u.port = 'abc'; return u.href; });
