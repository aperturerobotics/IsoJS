const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => Array.prototype.push.call({}, 1));
t(() => Array.prototype.sort.call({ length: 2, 0: 2, 1: 1 })[0]);
t(() => Array.prototype.splice.call({ length: 1, 0: 1 }, 0, 1).length);
t(() => Array.prototype.reverse.call('ab'));
t(() => Array.prototype.fill.call({ length: 2 }, 0)[1]);
t(() => Array.prototype.copyWithin.call({ length: 2, 0: 1 }, 1, 0)[1]);
