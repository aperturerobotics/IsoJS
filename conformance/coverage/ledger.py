"""ledger.py: classify the psychoscript lines no conformance case runs.

Usage: python3 conformance/coverage/ledger.py <psy.lcov>

Reads the llvm-cov lcov export that coverage.sh writes and prints a ledger:
totals per class, then per crate file the missed line ranges of each class.

A file is either a host file, which serves the embedding API (snapshots,
sessions, garbage collection, host calls), or a run file, which programs
execute. Each missed line takes one class:

  dead:no-caller     in a function no case entered that has no call site in
                     the crate: trait impls, host API entry points, tables
  dead:host-only     in an unentered function whose every caller is in a
                     host file or is itself host-only (computed to fixpoint)
  dead:run-caller    in an unentered function called from a function the
                     cases entered, behind a branch they did not take
  dead:dead-callers  in an unentered function whose callers are unentered
                     functions of the other classes
  dead:unnamed       in an unentered closure or macro body with no named fn
  branch:<arm>       in a function the cases entered; <arm> names what the
                     missed run's line or its opening arm shows:
                       unreachable  unreachable!, debug_assert or an arm
                                    behind a receiver check
                       host-token   Value::Token or a namespace, which only
                                    host values create
                       limit        a resource limit error or budget check
                       resume       a resumed step's thrown or finished input
                       default-arm  a catch-all `_ =>` arm
                       other        none of the above
  branch-closure     in a closure inside an entered function

The call graph is a name search, not a type-resolved one, so a dead
function counts as called when any same-named call site exists; classes
err toward run-caller rather than host-only.
"""
import collections
import re
import sys

HOST = {
    'snapshot.rs', 'session.rs', 'live_session.rs', 'module_bytes.rs', 'program.rs',
    'collector.rs', 'heap.rs', 'reach.rs', 'mem_stats.rs', 'cross.rs',
    'host.rs', 'host_function.rs', 'run.rs', 'runtime.rs', 'extension.rs',
    'providers.rs', 'offload.rs', 'data.rs',
}
CRATE = re.compile(r'^(.*/psychoscript-[0-9][^/]*/src/)(.*)$')

# Parse the lcov: per file, function start lines with hit state, and lines.
fns = collections.defaultdict(dict)
starts = {}
lines = collections.defaultdict(dict)
root = None
cur = None
for raw in open(sys.argv[1]):
    if raw.startswith('SF:'):
        m = CRATE.match(raw[3:].strip())
        cur = m.group(2) if m else None
        if m:
            root = m.group(1)
    elif cur is None:
        continue
    elif raw.startswith('FN:'):
        n, name = raw[3:].strip().split(',', 1)
        starts[(cur, name)] = int(n)
        fns[cur].setdefault(int(n), False)
    elif raw.startswith('FNDA:'):
        c, name = raw[5:].strip().split(',', 1)
        st = starts.get((cur, name))
        if st is not None and int(c) > 0:
            fns[cur][st] = True
    elif raw.startswith('DA:'):
        n, c = (int(x) for x in raw[3:].split(',')[:2])
        lines[cur][n] = max(lines[cur].get(n, 0), c)

src = {f: open(root + f).read().split('\n') for f in lines}
FNRE = re.compile(r'\bfn\s+([A-Za-z_][A-Za-z0-9_]*)')
sorted_starts = {f: sorted(v) for f, v in fns.items()}


def fn_name(f, start):
    # The identifier of the fn item at or just after its start line.
    for i in range(start - 1, min(start + 2, len(src[f]))):
        m = FNRE.search(src[f][i])
        if m:
            return m.group(1)
    return None


def enclosing(f, line):
    # The latest function start at or before line in file f.
    best = None
    for st in sorted_starts.get(f, ()):
        if st > line:
            break
        best = st
    return best


fn_index = {(f, st): (fn_name(f, st), hit) for f in fns for st, hit in fns[f].items()}
by_name = collections.defaultdict(list)
for (f, st), (n, hit) in fn_index.items():
    if n:
        by_name[n].append(hit)

# Call sites: `name(`, `name::<..>(` and path references such as Self::name.
CALL = re.compile(r'([A-Za-z_][A-Za-z0-9_]*)\s*(?:::<[^>]*>)?\s*\(')
PATH = re.compile(r'(?:Self|self|vm|crate::[a-z_:]+)::([A-Za-z_][A-Za-z0-9_]*)\b')
# Call sites inside a #[cfg(test)] module are not compiled into the runner,
# so they call nothing; tests sit at the end of a file.
test_from = {}
for f, ls in src.items():
    test_from[f] = len(ls) + 1
    for i, t in enumerate(ls, 1):
        if t.startswith('#[cfg(test)]') and i < len(ls) and re.match(r'(pub(\(crate\))? )?mod ', ls[i]):
            test_from[f] = i
            break
callers = collections.defaultdict(set)
for f, ls in src.items():
    for i, t in enumerate(ls, 1):
        if i >= test_from[f]:
            break
        s = t.split('//')[0]
        if re.search(r'\bfn\s', s):
            s = FNRE.sub('', s)
        for rx in (CALL, PATH):
            for m in rx.finditer(s):
                if m.group(1) in by_name:
                    callers[m.group(1)].add((f, enclosing(f, i)))

dead = {n for n, hits in by_name.items() if not any(hits)}
cls = {}
for n in dead:
    cs = callers.get(n, set())
    if not cs:
        cls[n] = 'no-caller'
    elif any(st is not None and fns[f].get(st, False) for f, st in cs):
        cls[n] = 'run-caller'
changed = True
while changed:
    changed = False
    for n in dead - cls.keys():
        ok = True
        for f, st in callers[n]:
            if f in HOST:
                continue
            cn = fn_index.get((f, st), (None, False))[0]
            if cls.get(cn) in ('no-caller', 'host-only'):
                continue
            ok = False
            break
        if ok:
            cls[n] = 'host-only'
            changed = True
for n in dead:
    cls.setdefault(n, 'dead-callers')

ARMS = [
    ('unreachable', re.compile(r'unreachable!|debug_assert|checked by|checked above|cannot be Grow')),
    ('host-token', re.compile(r'Value::Token|Kind::Namespace|namespace_')),
    ('limit', re.compile(r'Invalid (array|string) length|MAX_STRING_LEN|max_array_len|max_objects|'
                         r'max_strings|budget|too large|TooMany|PatternTooLarge|Maximum call stack')),
    ('resume', re.compile(r'Input::(Threw|Finished)|Err\(e\) => (return )?(Err|close)')),
    ('default-arm', re.compile(r'^\s*_ =>')),
]


def arm_class(f, line):
    # Read back from line, while the earlier lines are also missed, to the
    # line that opens the arm or statement, and match the ARMS patterns.
    k = line
    while True:
        t = src[f][k - 1]
        for name, rx in ARMS:
            if rx.search(t):
                return name
        if '=>' in t or re.match(r'\s*(if|else|match|let|return|fn)\b', t) or k <= line - 6:
            return 'other'
        if lines[f].get(k - 1) != 0:
            return 'other'
        k -= 1


def classify(f, line):
    st = enclosing(f, line)
    if st is None:
        return 'dead:unnamed'
    n, hit = fn_index[(f, st)]
    if hit:
        return 'branch:' + arm_class(f, line)
    outer = st
    while n is None and outer is not None and outer > 1:
        outer = enclosing(f, outer - 1)
        if outer is None:
            break
        n, ohit = fn_index[(f, outer)]
        if n is not None and ohit:
            return 'branch-closure'
    return 'dead:' + cls.get(n, 'unnamed')


def ranges(ls):
    out = []
    for n in ls:
        if out and out[-1][1] == n - 1:
            out[-1][1] = n
        else:
            out.append([n, n])
    return ' '.join(str(a) if a == b else '%d-%d' % (a, b) for a, b in out)


per = {}
total = collections.Counter()
seen = collections.Counter()
for f in sorted(lines):
    kind = 'host' if f in HOST else 'run'
    seen[kind] += len(lines[f])
    groups = collections.defaultdict(list)
    for n in sorted(l for l, c in lines[f].items() if c == 0):
        groups[classify(f, n)].append(n)
    per[f] = groups
    for k, v in groups.items():
        total[(kind, k)] += len(v)

missed = sum(total.values())
print('# psychoscript lines no case runs, by class (ledger.py)')
print('lines %d missed %d host-files %d/%d run-files %d/%d' % (
    seen['host'] + seen['run'], missed,
    sum(v for (k, _), v in total.items() if k == 'host'), seen['host'],
    sum(v for (k, _), v in total.items() if k == 'run'), seen['run']))
for (kind, k), v in sorted(total.items()):
    print('%-4s %-20s %6d' % (kind, k, v))
print()
for f, groups in sorted(per.items()):
    if not groups:
        continue
    print('%s %s' % ('H' if f in HOST else 'R', f))
    for k, v in sorted(groups.items()):
        print('  %-20s %5d  %s' % (k, len(v), ranges(v)))
