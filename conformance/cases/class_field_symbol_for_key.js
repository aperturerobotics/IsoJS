class B { [Symbol.for("q")] = function () {}; }
try { new B(); console.log("ok"); } catch (e) { console.log(e.message); }
