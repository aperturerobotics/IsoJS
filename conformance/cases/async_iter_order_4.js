const log=[];(async()=>{async function* g(){yield* [1,2]} for await (const x of g()) log.push('a'+x)})();Promise.resolve().then(()=>log.push("b")).then(()=>log.push("c")).then(()=>log.push("d")).then(()=>log.push("e")).then(()=>log.push("f")).then(()=>log.push("g"));for(let i=0;i<12;i++)await null;
log
