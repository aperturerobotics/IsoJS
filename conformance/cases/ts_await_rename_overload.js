// lang: typescript
function h(): number;
function h() { return 1; }
var await = 2;
console.log(await Promise.resolve(h()));
