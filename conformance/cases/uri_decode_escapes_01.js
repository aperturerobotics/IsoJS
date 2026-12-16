const t = (f, s) => { try { return JSON.stringify(f(s)) } catch (e) { return e.name + ": " + e.message } }
for (const s of ["abc%20def", "a%3Bb%2F", "%C3%A9x", "%E2%82%AC", "%F0%9F%98%80", "%F4%8F%BF%BFz", "%C3a", "%C3%41", "%FF", "%80", "%", "%G1", "%E2%82", "plain", "%25"])
  console.log(s, t(decodeURIComponent, s), t(decodeURI, s))
