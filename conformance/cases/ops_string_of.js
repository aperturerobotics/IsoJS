console.log(String(Symbol("x")), `${[1, [2, 3]]}`, String(null), String([null]), String([undefined, 1]))
try { `${Symbol()}` } catch (e) { console.log(e.message) }
