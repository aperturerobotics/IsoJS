// limits: steps=212
(async()=>{async function* g(){yield 1} for await (const x of g()); for (const z of [0]);})();
