"""ledger.py: classify the psychoscript lines no conformance case runs.

Usage: python3 conformance/coverage/ledger.py <psy.lcov> [reasons.txt]

Reads the llvm-cov lcov export that coverage.sh writes and prints a ledger:
totals per class, the count of run-file lines no class accounts for, then per
crate file the missed line ranges of each class.

A file is either a host file, which serves the embedding API (snapshots,
sessions, garbage collection, host calls), or a run file, which programs
execute. Each missed line takes one class:

  reason:<tag>        listed in reasons.txt, which states for each range why
                      no program reaches it
  dead:no-caller      in a function no case entered that the crate never
                      names outside its definition: trait impls, which
                      dispatch reaches, and unused code
  dead:proven-callers in an unentered function no call site can enter: each
                      is in a host file, on a missed line of a proven class,
                      or inside an unentered function that is itself proven
                      (least fixpoint of reachability, so closed cycles of
                      unentered functions are proven)
  dead:run-caller     in an unentered function with a call site on a line the
                      cases ran, behind a condition they did not meet
  dead:open-callers   in an unentered function whose call sites are missed
                      lines of classes not yet proven
  dead:unnamed        in an unentered closure or macro body with no named fn
  gap:after-diverge   a line holding only a closing brace right after a
                      statement that never falls through (throw!, return,
                      continue, break, unreachable!, panic!): the brace has
                      no code, and the coverage region it ends after the
                      diverging statement can never count
  branch:<arm>        in a function the cases entered; <arm> names what the
                      missed run's line or its opening arm shows:
                        unreachable  unreachable!, debug_assert or an arm
                                     behind a receiver check
                        host-token   Value::Token or a namespace, which only
                                     host values create
                        limit        a resource limit error or budget check
                        resume       a resumed step's thrown or finished input
                        default-arm  a catch-all `_ =>` arm
                        other        none of the above
  branch-closure      in a closure inside an entered function

Proven classes are every host-file line, reason:*, gap:after-diverge,
dead:proven-callers, branch:unreachable and branch:host-token. The other classes are open: a case
should run them or reasons.txt should say why none can. The call graph is a
name search, not a type-resolved one, so a function counts as called when any
same-named call site exists; classes err toward open.

reasons.txt lines read `<file> <ranges> <tag> <evidence>`, where ranges are
comma separated `a-b` or `n` line numbers, or `fn:<name>` for every line of
the named functions in that file. A reason may cover hit lines; only missed
lines take its class.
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
# A function is its name within its file: same-named fns of one file (methods
# of different impls) merge, which errs toward open.
by_def = collections.defaultdict(list)
for (f, st), (n, hit) in fn_index.items():
    if n:
        by_def[(f, n)].append(hit)
by_name = collections.defaultdict(list)
for f, n in by_def:
    by_name[n].append(f)


def named_owner(f, line):
    # The nearest enclosing named function of line: (start, name, hit), or
    # None. A closure has no name, so its owner is the fn around it.
    st = enclosing(f, line)
    first = st
    while st is not None:
        n, hit = fn_index[(f, st)]
        if n is not None:
            return st, n, hit, st == first
        if st <= 1:
            return None
        st = enclosing(f, st - 1)
    return None


# Reasons: per (file, line) the tag a reviewed argument gives it.
reason = {}
if len(sys.argv) > 2:
    for raw in open(sys.argv[2]):
        t = raw.split('#')[0].strip()
        if not t:
            continue
        f, spec, tag = t.split()[:3]
        if f not in lines:
            sys.exit('reasons.txt: no such file %s' % f)
        if spec.startswith('fn:'):
            want = spec[3:]
            sts = [st for st in sorted_starts[f] if fn_index[(f, st)][0] == want]
            if not sts:
                sys.exit('reasons.txt: no fn %s in %s' % (want, f))
            for ln in lines[f]:
                o = named_owner(f, ln)
                if o and o[1] == want:
                    reason[(f, ln)] = tag
            continue
        for part in spec.split(','):
            a, _, b = part.partition('-')
            for ln in range(int(a), int(b or a) + 1):
                reason[(f, ln)] = tag

# Call sites: `name(`, `.name(`, and any other mention of the name, which
# covers path references such as Self::name and fn pointers in builtin
# tables. A field or local of the same name counts too, erring toward open.
CALL = re.compile(r'([A-Za-z_][A-Za-z0-9_]*)\s*(?:::<[^>]*>)?\s*\(')
PATH = re.compile(r'(?<![A-Za-z0-9_])([A-Za-z_][A-Za-z0-9_]*)\b')
# Call sites inside a #[cfg(test)] module are not compiled into the runner,
# so they call nothing; tests sit at the end of a file.
test_from = {}
for f, ls in src.items():
    test_from[f] = len(ls) + 1
    for i, t in enumerate(ls, 1):
        if t.startswith('#[cfg(test)]') and i < len(ls) and re.match(r'(pub(\(crate\))? )?mod ', ls[i]):
            test_from[f] = i
            break
# Each mention resolves to the files whose definition it can name. A path
# through a module (`string::name`, `crate::builtins::name`) names that
# module's file. A bare mention in a file with a top-level fn of that name
# names it: a module's own item shadows any glob import, and a local closure
# of the name only adds a caller, erring toward open. A method call names
# the files with an indented definition; `Self::` and type paths name every
# definition.
def stem(f):
    parts = f[:-3].split('/')
    return parts[-2] if parts[-1] == 'mod' and len(parts) > 1 else parts[-1]


files_of_stem = collections.defaultdict(set)
for f in src:
    files_of_stem[stem(f)].add(f)
TOP = {}
for f, ls in src.items():
    TOP[f] = {m.group(1) for t in ls[:test_from[f] - 1]
              for m in [re.match(r'(?:pub(?:\([^)]*\))?\s+)?(?:const\s+)?(?:unsafe\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)', t)] if m}
# Indented fn items: methods of impl and trait blocks, and fns nested in a
# body. A method call `.name(` can only name these, never a top-level fn.
INNER = {}
for f, ls in src.items():
    INNER[f] = {m.group(1) for t in ls[:test_from[f] - 1]
                for m in [re.match(r'\s+(?:pub(?:\([^)]*\))?\s+)?(?:const\s+)?(?:unsafe\s+)?(?:async\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)', t)] if m}
MODPATH = re.compile(r'([A-Za-z_][A-Za-z0-9_]*)\s*::\s*$')


def targets(f, before, n):
    # The files whose fn n a mention in f, after the text before, can name.
    defined = set(by_name[n])
    m = MODPATH.search(before)
    if m:
        named = files_of_stem.get(m.group(1), set()) & defined
        return named or defined
    if before.rstrip().endswith('.'):
        return {g for g in defined if n in INNER[g]}
    if n in TOP[f] and f in defined:
        return {f}
    return defined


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
                n = m.group(1)
                if n in by_name:
                    for g in targets(f, s[:m.start(1)], n):
                        callers[(g, n)].add((f, i))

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


DIVERGE = re.compile(r'^\s*(throw!\(|return\b|continue\b|break\b|unreachable!|panic!)')


def after_diverge(f, line):
    # Whether the line is a lone closing brace whose block's last statement,
    # on the lines just before it, never falls through.
    if src[f][line - 1].strip() not in ('}', '};', '},'):
        return False
    k = line - 2
    while k >= 0 and src[f][k].strip() == '':
        k -= 1
    if k < 0 or not src[f][k].strip().endswith(';'):
        return False
    j = k
    while j > 0 and not re.search(r'[;{}]\s*$', src[f][j - 1].strip()):
        j -= 1
    return bool(DIVERGE.match(' '.join(t.strip() for t in src[f][j:k + 1])))


def base_class(f, line):
    # The class of a missed line, with an unentered function's class left as
    # ('dead', (file, name)) for the fixpoint below.
    if (f, line) in reason:
        return 'reason:' + reason[(f, line)]
    if after_diverge(f, line):
        return 'gap:after-diverge'
    o = named_owner(f, line)
    if o is None:
        return 'dead:unnamed'
    st, n, hit, direct = o
    if hit and direct:
        return 'branch:' + arm_class(f, line)
    if hit:
        # A closure inside an entered fn: entered or not, its fn ran.
        inner = fn_index[(f, enclosing(f, line))][1]
        return 'branch:' + arm_class(f, line) if inner else 'branch-closure'
    return ('dead', (f, n))


base = {(f, n): base_class(f, n) for f in lines for n, c in lines[f].items() if c == 0}
PROVEN = re.compile(r'^(reason:|gap:after-diverge$|dead:proven-callers$|branch:unreachable$|branch:host-token$)')
dead = {k for k, hits in by_def.items() if not any(hits)}


def may_run(f, ln):
    # Whether call site (f, ln) can run: it ran, or it is a missed line whose
    # class is open. A host-file line counts as not run by a program. A line
    # inside an unentered function can run only if that function can.
    if f in HOST:
        return False
    if lines[f].get(ln, 0) > 0:
        return True
    c = base.get((f, ln))
    if c is None:
        # Not an instrumented line: a declaration or a table entry. It runs
        # when its enclosing function does; at top level it is static data.
        o = named_owner(f, ln)
        if o is None:
            return True
        if o[2]:
            return True
        return (f, o[1]) in reachable
    if isinstance(c, tuple):
        return c[1] in reachable
    return not PROVEN.match(c)


# The unentered functions some program could still enter: least fixpoint of
# "has a call site that can run", so a cycle of unentered functions with no
# runnable call site into it stays proven.
reachable = set()
changed = True
while changed:
    changed = False
    for n in dead - reachable:
        if any(may_run(f, ln) for f, ln in callers.get(n, ())):
            reachable.add(n)
            changed = True
proven_fn = {n for n in dead - reachable if callers.get(n)}


def final(f, ln):
    c = base[(f, ln)]
    if not isinstance(c, tuple):
        return c
    n = c[1]
    cs = callers.get(n)
    if not cs:
        return 'dead:no-caller'
    if n in proven_fn:
        return 'dead:proven-callers'
    if any(lines[g].get(k, 0) > 0 for g, k in cs):
        return 'dead:run-caller'
    return 'dead:open-callers'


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
        groups[final(f, n)].append(n)
    per[f] = groups
    for k, v in groups.items():
        total[(kind, k)] += len(v)

missed = sum(total.values())
open_run = sum(v for (kind, k), v in total.items() if kind == 'run' and not PROVEN.match(k))
print('# psychoscript lines no case runs, by class (ledger.py)')
print('lines %d missed %d host-files %d/%d run-files %d/%d unexplained %d' % (
    seen['host'] + seen['run'], missed,
    sum(v for (k, _), v in total.items() if k == 'host'), seen['host'],
    sum(v for (k, _), v in total.items() if k == 'run'), seen['run'], open_run))
for (kind, k), v in sorted(total.items()):
    print('%-4s %-24s %6d' % (kind, k, v))
print()
for f, groups in sorted(per.items()):
    if not groups:
        continue
    print('%s %s' % ('H' if f in HOST else 'R', f))
    for k, v in sorted(groups.items()):
        print('  %-24s %5d  %s' % (k, len(v), ranges(v)))
