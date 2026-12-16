// lang: typescript
declare module "x" { import y = require("z"); export = y; }
declare namespace N { import q = M.r; enum E { A } namespace Q { const z = <number>1; } }
declare global { var gv: number; }
export as namespace Lib;
export { type T1, type T2 };
export { type T3 } from "m";
function hoisted(a: number): number;
function hoisted(a: any) { return a * 2; }
declare function onlyDecl(): void;
console.log(hoisted(4), typeof onlyDecl);
