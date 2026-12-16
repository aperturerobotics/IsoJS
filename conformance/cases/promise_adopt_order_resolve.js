const log=[];new Promise(r=>r(Promise.resolve(1))).then(()=>log.push("a"));Promise.resolve().then(()=>log.push("b")).then(()=>log.push("c")).then(()=>log.push("d")).then(()=>log.push("e"));for(let i=0;i<6;i++)await null;
log
