function main() {
  const out = [];
  const t = (f) => { try { out.push(String(f())); } catch (e) { out.push(e.name + ':' + e.message); } };
  t(() => /[\f\n\r\t\v]/v.test('\t'));
  t(() => /[\q{\n\t|ab}]/v.test('ab'));
  t(() => /[\q{\d}]/v.test('d'));
  t(() => /[\q{\b}]/v.test('\b'));
  t(() => new RegExp('\\8', 'u').source);
  t(() => new RegExp('(a)\\5', 'u').source);
  t(() => /\B/.test('ab'));
  const b = Buffer.alloc(4);
  t(() => b.readUInt8(1.5));
  t(() => b.readUInt8(2 ** 40));
  t(() => b.readUInt8(-(2 ** 40)));
  t(() => b.readUInt8([1]));
  t(() => b.readUInt8({}));
  t(() => b.readUInt8(new Date(1)));
  t(() => /(?<a>x)|(?<a>y)/.exec('y').groups.a);
  t(() => /(?:(?<a>x)|(?<a>y))\k<a>/.exec('yy')[0]);
  t(() => 'yy'.replace(/(?:(?<a>x)|(?<a>y))\k<a>/, '[$<a>]'));
  t(() => Iterator.from({ get [Symbol.iterator]() { return function () { return [1, 2].values(); }; } }).toArray().join());
  t(() => Iterator.from({ [Symbol.iterator]() { return { get next() { return () => ({ done: true }); } }; } }).toArray().length);
  t(() => Iterator.from({ get next() { return () => ({ done: true }); } }).toArray().length);
  t(() => [1, , 3].reduce((a, x) => a + x));
  t(() => [1, , 3].reduceRight((a, x) => a + x));
  const nf = (o) => t(() => (1234.5).toLocaleString('en', o));
  nf({ numberingSystem: 'a' }); nf({ currency: 'US', style: 'currency' }); nf({ roundingIncrement: 3 });
  nf({ minimumFractionDigits: 1, maximumFractionDigits: 2 }); nf({ roundingIncrement: 5, roundingPriority: 'morePrecision', maximumFractionDigits: 2 });
  nf({ roundingIncrement: 5, maximumFractionDigits: 2, minimumFractionDigits: 1 });
  nf({ useGrouping: true }); nf({ useGrouping: 'true' }); nf({ useGrouping: 'bogus' }); nf({ useGrouping: 'always' });
  nf({ useGrouping: null }); nf({ useGrouping: 5n }); nf({ useGrouping: [] }); nf({ notation: {toString() { return 'compact'; }} });
  const dy = (o, l) => t(() => new Date(Date.UTC(2023, 4, 5)).toLocaleDateString(l || 'en-US', o));
  dy({ year: '2-digit' }); dy({ year: '2-digit' }, 'ja-JP-u-ca-japanese'); dy({ year: '2-digit' }, 'de'); dy({ year: '2-digit', timeZone: 'UTC' }, 'ar-EG');
  t(() => new Date(Date.UTC(2023, 4, 5)).toLocaleString('en-US', { year: '2-digit' }));
  return out;
}
main()
