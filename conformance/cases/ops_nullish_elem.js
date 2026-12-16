try { null[0] = 1 } catch (e) { console.log(e.message) }
try { undefined["k"] = 1 } catch (e) { console.log(e.message) }
try { let u; u[Symbol.iterator] = 1 } catch (e) { console.log(e.message) }
