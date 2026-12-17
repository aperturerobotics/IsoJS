// Quoting of control characters, lone surrogates and U+10FFFF in JSON and in
// error messages, console output past the string limit and of sparse arrays.
console.log(JSON.stringify('a\rb\bc\u0001'), JSON.stringify('\ud800x'), JSON.stringify({'\udc00k': '\r'}));
const o = {a: 1}; console.log([o, o, {o}]);
const s = 'x'.repeat(1 << 20); try { console.log(Array(600).fill(s)); } catch (e) { console.log(e.message); }
try { console.log({a: Array(300).fill(s), b: Array(300).fill(s)}); } catch (e) { console.log(e.message); }
console.log(JSON.stringify('a\u{10FFFF}b'), JSON.stringify({'\u{10FFFF}': '\u{10FFFF}\ud800'}), JSON.stringify(['\u{10FFFF}']));
const sq = []; sq[1e9] = 1; sq[3] = 2; console.log(sq, sq.length);
try { BigInt('\ud800x'); } catch (e) { console.log(e.message); }
try { 'a'.normalize('N\udc00'); } catch (e) { console.log(e.message); }
try { BigInt('\u{10FFFF}z'); } catch (e) { console.log(e.message); }
