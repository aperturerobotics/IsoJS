const out = [];
const u = undefined, o = { a: {} };
try { u() } catch (e) { out.push(e.stack) }
try { (u)() } catch (e) { out.push(e.stack) }
try { o.a.z() } catch (e) { out.push(e.stack) }
try { (o.a).z() } catch (e) { out.push(e.stack) }
try { new u() } catch (e) { out.push(e.stack) }
try { o.a.b.c } catch (e) { out.push(e.stack) }
try { (o.a.b).c } catch (e) { out.push(e.stack) }
try { o.a.b[1] } catch (e) { out.push(e.stack) }
try { 1 + (0, o.a.b.c) } catch (e) { out.push(e.stack) }
try { [...5] } catch (e) { out.push(e.stack) }
try { for (const x of 5) {} } catch (e) { out.push(e.stack) }
try { const { a } = null } catch (e) { out.push(e.stack) }
try { 1n + 1 } catch (e) { out.push(e.stack) }
try { o.a.b = (void 0).x } catch (e) { out.push(e.stack) }
try { null[Symbol()] } catch (e) { out.push(e.stack) }
try { x = 1; let x } catch (e) { out.push(e.stack) }
return out;
