// Number format options of each primitive kind, converted as the locale
// host reads them.
const t = (o) => { try { return (1234.5).toLocaleString("en-US", o) } catch (e) { return e.name + ": " + e.message } }
const vals = [null, true, false, 0, 1, NaN, "2", { toString() { return "3" } }, [2]]
for (const k of ["minimumFractionDigits", "style", "useGrouping", "roundingIncrement"]) {
  console.log(k, vals.map((v) => t({ [k]: v })).join(" | "))
}
