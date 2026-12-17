const t = (name, f) => { try { console.log(name, JSON.stringify(f())) } catch (e) { console.log(name, e.name, e.message) } };
t("big nan", () => String([3n, NaN, 1n, NaN, 2].sort()));
t("num stepped", () => { const a = []; for (let i = 0; i < 5000; i++) a.push((i * 7919) % 5000); const s = a.sort(); return [s[0], s[1], s[4999]] });
t("big stepped", () => { const a = []; for (let i = 0; i < 5000; i++) a.push(i % 2 ? BigInt(i) : i); const s = a.sort(); return String([s[0], s[1], s[4999]]) });
t("str stepped", () => { const a = []; for (let i = 0; i < 5000; i++) a.push("s" + ((i * 7919) % 5000)); const s = a.sort(); return [s[0], s[4999]] });
t("rev1 frozen", () => Object.freeze([1]).reverse());
t("rev0 sealed", () => Object.seal([]).reverse());
