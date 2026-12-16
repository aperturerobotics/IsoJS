console.log(JSON.parse('"a\\"b\\/c\\\\d\\be\\ff\\ng\\rh\\ti\\u0041\\ud83d\\ude00\\ud800x\\udc00"').split("").map(c => c.charCodeAt(0)))
for (const s of ['"\\x"', '"\\u12"', '"\\u12G4"', '"a\nb"', '"abc', 'fals', 'nul', 'tru', '-', '01', '1.', '1e', '[1,]', '{"a":1,}', '{,}', '[', ']', '{"a"', '{"a":', '{"a":1', '"\\u"']) { try { JSON.parse(s); console.log("ok", s) } catch (e) { console.log(e.name, e.message) } }
console.log(JSON.parse('[false, true, null, -0, 1e2, 0.5, "\\u00e9"]'), Object.is(JSON.parse("-0"), -0))
