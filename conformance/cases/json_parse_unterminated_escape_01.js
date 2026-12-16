const t = (s) => { try { return JSON.stringify(JSON.parse(s)) } catch (e) { return e.name + ": " + e.message } }
console.log(t('"abc\\'))
console.log(t('["x\\'))
console.log(t('"\\'))
console.log(t("[".repeat(3000) + "]".repeat(3000)).slice(0, 80))
console.log(t('{"a":1,"a":2}'))
console.log(t('1e400'))
console.log(t('"\\ud800"'))
