// Object.fromEntries, Map and Set over plain, mutated, holey, sparse and
// patched iterables, and entries read by index.
const out=[]
const show=o=>JSON.stringify(o)
out.push(show(Object.fromEntries([['a',1],['b',2],['a',3]])))
const grow=[['x',1]]; out.push(show(Object.fromEntries({[Symbol.iterator]:function*(){yield ['g',1]; yield ['h',2]}})))
const m=new Map(grow.concat([['y',2]])); out.push([...m].join(';'))
const mut=[[1,1],[2,2]]; const s=new Set(); let k=0; for (const x of mut) { if (k++<3) mut.push([9,9]) } out.push(mut.length)
const arr=[[1,'a']]; const mm=new Map(arr); out.push(mm.get(1))
const holes=[['h0'],,['h2',2]]; try { Object.fromEntries(holes) } catch (e) { out.push(e.name) }
Array.prototype[1]='P'; out.push(show(Object.fromEntries([['k']]))); out.push(show(Object.fromEntries([[ 'q', , ]]))); delete Array.prototype[1]
const sp=[]; sp[3]=['s',3]; sp.length=5; try { out.push(show(Object.fromEntries(sp))) } catch(e) { out.push(e.name) }
function args(){ return Object.fromEntries([arguments]) } out.push(show(args('ak','av')))
const it=[['i',1]]; it[Symbol.iterator]=function*(){yield ['over',1]}; out.push(show(Object.fromEntries(it)), [...new Map(it).keys()].join())
const growing=[['a',1]]; out.push(show(Object.fromEntries({[Symbol.iterator]:()=>growing.values()})))
let calls=0; const gm=[['m',1]]; new Map(gm.map(x=>(calls++,x))); out.push(calls)
const mutDuring=[['a',1],['b',2]]; const o2=Object.fromEntries(mutDuring.map(x=>x)); out.push(show(o2))
const live=[['a',1]]; let cnt=0; const proxyKey={toString(){ if(cnt++<2) live.push(['z'+cnt,cnt]); return 'k'+cnt }}; live[0][0]=proxyKey; out.push(show(Object.fromEntries(live)))
const ws=new WeakSet([{}]); out.push(typeof ws)
try { new Map([1]) } catch (e) { out.push(e.name) }
try { new Map([['a',1], 5]) } catch (e) { out.push(e.name) }
const AP=Array.prototype[Symbol.iterator]; Array.prototype[Symbol.iterator]=function*(){yield ['patched',1]}; out.push(show(Object.fromEntries([['n',1]])), new Set([1,2]).size); Array.prototype[Symbol.iterator]=AP
const AIP=Object.getPrototypeOf([][Symbol.iterator]()); const nx=AIP.next; AIP.next=function(){const r=nx.call(this); if(!r.done) out.push('next'); return r}; out.push(show(Object.fromEntries([['w',1]]))); AIP.next=nx
console.log(out.join(' | '))
