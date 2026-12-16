const log=[];(async()=>{async function* g(){try{yield 1}finally{log.push('fin')}} for await (const x of g()) break; log.push('end')})();Promise.resolve().then(()=>log.push("b")).then(()=>log.push("c")).then(()=>log.push("d")).then(()=>log.push("e")).then(()=>log.push("f")).then(()=>log.push("g"));for(let i=0;i<12;i++)await null;
log
