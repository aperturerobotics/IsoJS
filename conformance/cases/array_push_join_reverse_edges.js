// Array edges: at past a dense end, push past 2^32 - 1 on a sparse array,
// toReversed on frozen and foreign receivers, toLocaleString results that
// convert by a call, and join past the string limit on each path.
const out = [];
const t = (name, f) => { try { out.push([name, f()]); } catch (e) { out.push([name, e.constructor.name, e.message]); } };
t("atLen", () => { const a = [1]; a.length = 5; return [a.at(3), a.at(-1)]; });
t("atShrink", () => { const a = [1, 2, 3]; return a.at({ valueOf() { a.length = 1; return 2; } }); });
t("pushSparse1", () => { const a = []; a[4294967294] = 1; return a.push(1); });
t("pushSparse2", () => { const a = []; a[4294967294] = 1; return a.push(1, 2); });
t("pushSparseOk", () => { const a = []; a[4294967293] = 1; return a.push(1); });
t("revFrozen", () => Object.freeze([1, 2, 3]).toReversed());
t("revLike", () => Array.prototype.toReversed.call({ length: 2, 0: "a", 1: "b" }));
t("revSparse", () => { const a = [1]; a[5] = 2; return a.toReversed().length; });
t("tlsObj", () => [1, { toLocaleString() { return { toString() { return "X"; } }; } }].toLocaleString());
t("tlsObj2", () => [{ toLocaleString() { return { valueOf() { return 7; }, toString: undefined }; } }].toLocaleString());
t("joinBig", () => Array(20000).fill(10n ** 1000n).join().length);
t("joinStr", () => Array(20000).fill("x".repeat(1000)).join().length);
t("joinObj", () => { const s = "x".repeat(1000); return Array(20000).fill({ toString() { return s; } }).join().length; });
t("joinObjSep", () => ["a", "b"].join({ toString() { return "-"; } }));
t("tlsLimit", () => { const s = "y".repeat(1000000); return Array(20).fill({ toLocaleString() { return s; } }).toLocaleString().length; });
t("toStrPending", () => Array.prototype.toString.call({ join: 1 }));
console.log(JSON.stringify(out));
