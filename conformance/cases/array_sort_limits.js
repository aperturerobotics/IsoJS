// Sort and typed array with() limits, and the Array.fromAsync builtin.
const out = [];
const t = (i, f) => { try { const v = f(); out.push([i, v === undefined ? "undef" : v]); } catch (e) { out.push([i, e.name, e.message]); } };
t("typed with high", () => new Uint8Array(2).with(5, 1));
t("typed with neg", () => new Uint8Array(2).with(-3, 1));
t("typed with conv first", () => { const l = []; try { new Uint8Array(2).with(9, { valueOf() { l.push("v"); return 1; } }); } catch (e) { l.push(e.name); } return l; });
t("sort huge", () => { const a = []; a.length = 4294967295; a[5] = 1; a.sort(); return a.length; });
t("sort sparse big", () => { const a = []; a[50000000] = 1; a.sort(); return a.length; });
t("toSorted huge", () => { const a = []; a.length = 4294967295; return a.toSorted().length; });
t("fromAsync type", () => typeof Array.fromAsync);
console.log(JSON.stringify(out));
