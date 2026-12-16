"use strict"
try { "abc".x = 1 } catch (e) { console.log(e.message) }
try { "abc"[0] = "z" } catch (e) { console.log(e.message) }
try { (1).y = 2 } catch (e) { console.log(e.message) }
