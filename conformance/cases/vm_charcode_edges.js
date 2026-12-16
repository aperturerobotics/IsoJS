const s = "hé"
console.log(s.charCodeAt(NaN), s.charCodeAt(-0.5), s.charCodeAt(-2), s.charCodeAt(1e10), s.charCodeAt(3e9), s.charCodeAt(), s.charCodeAt(undefined), s.charCodeAt(1.9), "".charCodeAt(0))
