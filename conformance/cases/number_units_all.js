// The runner formats no units, so what each unit identifier reaches is
// psychoscript's well-formedness check: every sanctioned unit and every
// -per- pair of them passes it and stops at the unsupported style, while any
// other identifier is refused as ill-formed. Units are grouped by message.
const units = ["acre", "bit", "byte", "celsius", "centimeter", "day", "degree", "fahrenheit", "fluid-ounce", "foot", "gallon", "gigabit", "gigabyte", "gram", "hectare", "hour", "inch", "kilobit", "kilobyte", "kilogram", "kilometer", "liter", "megabit", "megabyte", "meter", "microsecond", "mile", "mile-scandinavian", "milliliter", "millimeter", "millisecond", "minute", "month", "nanosecond", "ounce", "percent", "petabyte", "pound", "second", "stone", "terabit", "terabyte", "week", "yard", "year"];
const others = ["kilometer-per-hour", "percent-per-day", "fluid-ounce-per-mile-scandinavian", "parsec", "meter-per-parsec", "kilometer-per-hour-per-second", "Meter", "liter-per-", "-per-liter", "per", "", "meters", "foot-per-foot"];
const groups = new Map();
for (const u of [...units, ...others]) {
  let msg;
  try { msg = "ok " + (1).toLocaleString("en", { style: "unit", unit: u }); } catch (e) { msg = e.name + ": " + e.message; }
  if (!groups.has(msg)) groups.set(msg, []);
  groups.get(msg).push(u);
}
for (const [msg, us] of groups) console.log(msg, JSON.stringify(us));
try { (1).toLocaleString("en", { style: "unit" }); } catch (e) { console.log(e.name + ": " + e.message); }
