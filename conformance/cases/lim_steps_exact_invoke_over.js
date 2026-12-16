// limits: steps=203
const a = [1];
a.join = () => "x";
Math.abs.call(null, 1);
return a + "";
