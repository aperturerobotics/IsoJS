// limits: steps=213
(async()=>{async function* g(){try{yield 1}finally{await 0}} for await (const x of g()) break; for (const z of [0]);})();
