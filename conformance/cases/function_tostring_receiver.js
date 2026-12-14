const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => Function.prototype.toString.call({}));
t(() => Function.prototype.toString.call(1));
