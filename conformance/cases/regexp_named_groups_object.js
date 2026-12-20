// The groups objects of exec, matchAll, replace callbacks and d flag
// indices have no prototype, and duplicate names take the group that
// took part.
const out=[]
const dup=/(?<a>x)|(?<a>y)/
for (const s of ['x','y','z']) { const m=dup.exec(s); out.push(m ? JSON.stringify(m.groups)+Object.keys(m.groups) : 'null') }
for (const m of 'a1b22c333'.matchAll(/(?<l>[a-z])(?<n>\d+)/g)) out.push(m.groups.l+m.groups.n+m.index)
out.push('2020-01-02'.replace(/(?<y>\d+)-(?<m>\d+)-(?<d>\d+)/, '$<d>/$<m>/$<y>'))
out.push('ab'.replace(/(?<p>a)(?<q>z)?/, (...a)=>JSON.stringify(a[a.length-1])+(Object.getPrototypeOf(a[a.length-1])===null)))
const d=/(?<w>\w)(?<o>\d)?/dg.exec('ab')
out.push(JSON.stringify(d.indices), JSON.stringify(d.indices.groups), 'o' in d.groups, d.groups.o)
const r=/(?<k>q)/; const c=structuredClone(r); out.push(r.exec('q').groups.k, c.exec('qq').groups.k)
const g=/(?<x>a)/.exec('a').groups; g.y=1; out.push(JSON.stringify(g), String(g.toString))
out.push(JSON.stringify('aXbX'.split(/(?<s>X)/)))
console.log(out.join(' | '))
const m2=/(?<a>x)|(?<b>y)/.exec("y");console.log(Object.getPrototypeOf(m2.groups)===null, JSON.stringify(m2.groups), Object.keys(m2.groups).join())
"xy".replace(/(?<a>x)/, (...r)=>{console.log(Object.getPrototypeOf(r[r.length-1])===null);return ""})
const d2=/(?<a>x)(?<a2>z)?/d.exec("x");console.log(JSON.stringify(d2.indices.groups), Object.getPrototypeOf(d2.indices.groups)===null)
