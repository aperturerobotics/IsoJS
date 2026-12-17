// Built-ins that call a value the program handed them reject or throw the
// call's TypeError when that value is not a function.
const t = async (label, f) => { try { console.log(label, String(await f())); } catch (e) { console.log(label, e.name + ": " + e.message); } };
await t("try 5", () => Promise.try(5));
await t("try null", () => Promise.try(null, 1));
await t("try str", () => Promise.try("f"));
await t("groupBy", () => Map.groupBy([1], 5));
await t("from next", () => [...Iterator.from({ next: 5 })]);
await t("iter method", () => [...{ [Symbol.iterator]: 5 }]);
await t("iter method str", () => Array.from({ [Symbol.iterator]: "s" }));
await t("flatMap", () => [...[1].values().flatMap(() => ({ [Symbol.iterator]: 3 }))]);
await t("asyncFrom", () => Array.fromAsync({ [Symbol.asyncIterator]: 4 }));
console.log("end");
