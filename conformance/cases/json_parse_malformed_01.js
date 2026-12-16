const cases = ["", " ", "-", "-0", "01", "-01", "1.", "1e", "1e+", ".5", "+1", "tru", "nul", "fals", "[1,]", '{"a":1,}', '"\\x"', '"\\u12"', '"\\u12G4"', '"\t"', "﻿1", "NaN", "Infinity", "-Infinity", "[", "{", '{"a"', "1 2", '"a" "b"', "[1 2]", '{"a" 1}', "0x10", "1_0", "'a'", "[,1]", "{,}", '{"a":}', "[1,,2]", "-a", "1.e5", "1e5.5", "\v1", "\f1", "trueX", "nullnull", "[true false]", '{"a":1 "b":2}', '{"a":1}}', "[]]", "1/", "/*c*/1", '"\\u0000"', '"a\nb"', '"\u0080"', "[-]", "[01]", '{"a":01}', "[1e]", "[1.]", '["\\q"]', '{"\\q":1}', '{1:2}', "{'a':1}", " 1", "1 "]
for (const s of cases) {
  try { JSON.parse(s); console.log(JSON.stringify(s), "ok") } catch (e) { console.log(JSON.stringify(s), e.message.replace("JSON.parse received invalid JSON: ", "")) }
}
