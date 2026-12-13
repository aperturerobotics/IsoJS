const early = typeof hoisted();
function hoisted() { return M; }
import M from 'Math';
import * as J from 'JSON';
import { default as J2, 'default' as J3 } from 'JSON';
import 'Math';
import B, * as BN from 'buffer';
let L = 1;
import L from 'Math';
const r = [early, M === Math, J.default === JSON, J2 === JSON];
r.push(Object.getPrototypeOf(J), Object.keys(J), J3 === JSON);
r.push(Object.keys(B), Object.keys(BN), Object.getPrototypeOf(B));
r.push(L);
M = 5;
r.push(M, (() => { M = 6; return M; })());
const C = 1;
import C from 'Math';
try { C = 2; } catch (e) { r.push(e.name); }
function inner() { import X from 'Math'; return X; }
try { inner(); } catch (e) { r.push(e.name, e.message); }
{ import K from 'Math'; r.push(typeof K); }
return r;
