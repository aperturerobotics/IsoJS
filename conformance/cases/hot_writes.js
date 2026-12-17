// Local loops that write array elements and own properties, and read
// properties of stack values, run whole in the hot loop; each access the hot
// loop cannot answer (an object value, a frozen, sealed or non-extensible
// array, a hole past the end, a setter, a getter, a shape change, a
// primitive or promise base) leaves it mid-loop for the full access.
function double(a, b) {
  for (let i = 0; i < a.length; i++) {
    b[i] = a[i] * 2;
  }
  return b;
}
console.log(double([1, 2, 3], [0, 0, 0]).join(), double([1, 2, 3], []).join());
console.log(double([1, 2, 3], [0, , 0]).join(), double([1, 2], ['a', 'b']).join());
function tryDouble(a, b) {
  try {
    double(a, b);
  } catch (e) {
    return e.name + ' ' + b.join();
  }
  return b.join();
}
console.log(tryDouble([1, 2, 3], Object.freeze([7, 8, 9])));
console.log(tryDouble([1, 2, 3], Object.seal([7, 8, 9])));
console.log(tryDouble([1, 2, 3], Object.preventExtensions([7, 8])));
console.log(tryDouble([1, 2], new Float64Array(2)));

function chain(a) {
  let last;
  for (let i = 0; i < a.length; i++) {
    last = a[i] = i * 3;
  }
  return last + ':' + a.join();
}
console.log(chain([0, 0, 0]), chain([]));

function boxes(a) {
  for (let i = 0; i < a.length; i++) {
    a[i] = { n: i };
  }
  return a.map((o) => o.n).join();
}
console.log(boxes([0, 0, 0]));

function keyed(o, ks) {
  for (let i = 0; i < ks.length; i++) {
    o[ks[i]] = i;
  }
  return JSON.stringify(o);
}
console.log(keyed({}, ['a', 'b', 'a']), keyed([], [0, '1', 2.5]));
console.log(keyed({}, [{ toString() { return 'k'; } }, true, null]));

function sumV(a) {
  let s = 0;
  for (let i = 0; i < a.length; i++) {
    s += a[i].v;
  }
  return s;
}
const proto = { get v() { return 100; } };
console.log(sumV([{ v: 1 }, { v: 2 }]), sumV([{ v: 1 }, { w: 2, v: 3 }, { v: 4 }]));
console.log(sumV([{ v: 1 }, Object.create(proto), { v: 2 }]), sumV([{ v: 1 }, 'str', { v: 2 }]));
console.log(sumV([{ v: 1 }, [5, 6], { v: 2 }]));

function lens(a) {
  let s = 0;
  for (let i = 0; i < a.length; i++) {
    s += a[i].length;
  }
  return s;
}
console.log(lens([[1, 2], [3], 'abcd', []]));

function count(o, k) {
  for (let i = 0; i < k; i++) {
    o.c = o.c + i;
  }
  return o.c;
}
function tryCount(o, k) {
  try {
    return count(o, k);
  } catch (e) {
    return e.name + ' ' + o.c;
  }
}
console.log(count({ c: 0 }, 5), count({ c: 'x' }, 3), tryCount(Object.freeze({ c: 1 }), 3));
let seen = 0;
console.log(count({ get c() { return 2; }, set c(x) { seen += x; } }, 3), seen);
console.log(count(Object.create({ c: 10 }), 3));

function stamp(os) {
  for (let i = 0; i < os.length; i++) {
    os[i].t = i;
  }
  return os.map((o) => o.t).join();
}
console.log(stamp([{ t: 0 }, { t: 0, u: 1 }, {}, { t: 0 }]));

function setObj(o, k) {
  for (let i = 0; i < k; i++) {
    o.c = { i };
  }
  return o.c.i;
}
console.log(setObj({ c: 0 }, 3));

function nullBase(a) {
  try {
    for (let i = 0; i < a.length; i++) {
      a[i][i] = 1;
    }
  } catch (e) {
    return e instanceof TypeError;
  }
  return false;
}
console.log(nullBase([[0], [0, 0], null]));

function onPromise(p, k) {
  try {
    for (let i = 0; i < k; i++) {
      p['then'] = i;
    }
  } catch (e) {
    return e.name;
  }
  return 'ok';
}
console.log(onPromise(Promise.resolve(1), 2));

// The hot loop runs from the first back edge on, so these restricted
// receivers and converting keys arrive after it has started.
function fillFirst(bs) {
  for (let i = 0; i < bs.length; i++) {
    bs[i][0] = i;
  }
}
function tryFill(last) {
  const bs = [[9], [9], [9], last];
  try {
    fillFirst(bs);
  } catch (e) {
    return e.name + ' ' + bs.join('|');
  }
  return bs.join('|');
}
console.log(tryFill(Object.freeze([9])), tryFill(Object.seal([9])), tryFill(Object.preventExtensions([9])));
console.log(tryFill(Object.preventExtensions([])), tryFill([]), tryFill(new Int8Array(1)));

let conversions = 0;
const counted = { toString() { conversions++; return 'a'; } };
function bump(o, ks) {
  for (let i = 0; i < ks.length; i++) {
    o[ks[i]] += 1;
  }
  return JSON.stringify(o);
}
console.log(bump({ a: 0, true: 0 }, ['a', 'a', counted, true, 'a']), conversions);

function setKeys(o, ks) {
  try {
    for (let i = 0; i < ks.length; i++) {
      o[ks[i]] = i;
    }
  } catch (e) {
    return e.name + ': ' + e.message;
  }
  return 'ok';
}
console.log(setKeys(Promise.resolve(1), ['then', 'then', 'missing']), setKeys({}, ['a', 'b', 'c']));
