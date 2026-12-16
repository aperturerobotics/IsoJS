// host: fixture
const x = 1;
console.log(JSON.stringify(host.tag`a\n${x}bA${'y'}\unicode`));
console.log(JSON.stringify(host.tag``), JSON.stringify(host.tag`${x}`));
console.log(JSON.stringify(host.tag(['a'], 1)));
const fake = ['a']; fake.raw = ['r'];
console.log(JSON.stringify(host.tag(fake)));
function get(s) { return s; }
const strings = get`p\tq${1}`;
console.log(JSON.stringify(host.tag(strings, 2)), JSON.stringify(host.tag(strings.raw)));
console.log(JSON.stringify(host.tag()), JSON.stringify(host.tag(1)));
const t = { host };
console.log(JSON.stringify(t.host.tag`m${2}`));
const sites = [];
for (let i = 0; i < 2; i++) sites.push(host.tag`loop${i}`);
console.log(JSON.stringify(sites));
console.log(JSON.stringify(host.echo`e${1}`), Object.isFrozen(host.echo`f`[0]));
(async () => {
  console.log(JSON.stringify(await host.laterTag`l\x41${1}`));
  console.log(JSON.stringify(await host.laterTag('plain')));
  console.log(JSON.stringify(await host.laterTag(strings, 3)));
})();
