try { const a = []; a.length = 2 ** 32 - 1; a.push(1); console.log(a.length) } catch (e) { console.log(e.name, e.message) }
try { const a = []; a.length = 2 ** 32 - 1; a.push(); console.log(a.length) } catch (e) { console.log(e.name, e.message) }
try { const a = []; a.length = 2 ** 32 - 2; a.push(1, 2); console.log(a.length) } catch (e) { console.log(e.name, e.message) }
try { const a = []; a.length = 2 ** 32 - 1; a.unshift(1); console.log(a.length) } catch (e) { console.log(e.name, e.message) }
try { const a = []; a.length = 2 ** 32 - 1; a.splice(0, 0, 1); console.log(a.length) } catch (e) { console.log(e.name, e.message) }
try { const a = []; a.length = 2 ** 32 - 1; console.log(a.toSpliced(0, 0, 1).length) } catch (e) { console.log(e.name, e.message) }
try { const a = []; a.length = 2 ** 32 - 1; console.log(a.concat([1]).length) } catch (e) { console.log(e.name, e.message) }
try { const a = []; a.length = 2 ** 32 - 1; console.log(a.slice(0).length) } catch (e) { console.log(e.name, e.message) }
try { const a = []; a.length = 2 ** 32 - 1; console.log([...a].length) } catch (e) { console.log(e.name, e.message) }
try { const a = []; a.length = 2 ** 31; console.log(a.join("").length) } catch (e) { console.log(e.name, e.message) }
try { const a = new Array(3000000).fill("xxxxxxxxxx"); console.log(a.join("yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy").length) } catch (e) { console.log(e.name, e.message) }
