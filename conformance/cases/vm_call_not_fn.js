try { (1)() } catch (e) { console.log(e.message) }
try { const o = {}; o.f() } catch (e) { console.log(e.message) }
try { new (() => 1)() } catch (e) { console.log(e.message) }
try { null() } catch (e) { console.log(e.message) }
try { ({}).x.y() } catch (e) { console.log(e.message) }
