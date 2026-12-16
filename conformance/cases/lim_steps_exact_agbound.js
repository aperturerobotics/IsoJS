// limits: steps=263
(async()=>{const o={async *g(){yield 1}}; const it=o.g(); const x={[Symbol.asyncIterator]:function(){return it}.bind(null)}; for await (const y of x) break; for (const z of [0]);})();
