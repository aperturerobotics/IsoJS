const o = { toString() { return 'S' } }
return `${o}` + String(o)
