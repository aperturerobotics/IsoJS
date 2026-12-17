const out = [];
const show = (v) => typeof v === "symbol" ? String(v) : v;
const t = (name, f) => { try { out.push([name, show(f())]); } catch (e) { out.push([name, e.constructor.name, e.code, e.message]); } };
const b = Buffer.alloc(8);
const vals = [null, true, 10n, Symbol.iterator, "x".repeat(30), "x".repeat(28), Object.create(null), { constructor: 5 }, { constructor: { name: 3 } }, new (class Foo {})(), () => 1, [1]];
vals.forEach((v, i) => {
  t("off" + i, () => b.readUInt8(v));
  t("big" + i, () => b.writeBigInt64BE(v));
  t("alloc" + i, () => Buffer.alloc(v).length);
  t("copy" + i, () => b.copy(Buffer.alloc(2), v));
});
t("offUndef", () => b.readUInt8(undefined));
t("bigUndef", () => b.writeBigInt64BE(undefined));
t("allocUndef", () => Buffer.alloc(undefined));
t("copyUndef", () => b.copy(Buffer.alloc(2), undefined));
console.log(JSON.stringify(out));
