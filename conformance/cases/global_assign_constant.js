// Every global is a constant; an unknown name throws on any store.
let r = []
try { Math = 1; r.push(typeof Math) } catch (e) { r.push(e.message) }
try { console = 1; r.push(typeof console) } catch (e) { r.push(e.message) }
try { x.y = 1 } catch (e) { r.push(e.message) }
try { u += 1 } catch (e) { r.push(e.message) }
try { [w] = [1] } catch (e) { r.push(e.message) }
try { for (q of [1]) {} } catch (e) { r.push(e.message) }
try { zz++ } catch (e) { r.push(e.message) }
return r
