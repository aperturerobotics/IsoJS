// limits: steps=111
(async()=>{const it={[Symbol.asyncIterator](){return {next(){return Promise.resolve({done:false,value:1})},return(){return {done:true}}}}}; for await (const x of it) break; for (const z of [0]);})();
