#!/usr/bin/env python3
"""B516: every CHANGELOG line a block adds must sit under ## [Unreleased].
B785: ## [Unreleased] must have no entry before its first ### heading and no ### kind twice
(cf-release refuses such a section; the site shows it as a nameless or repeated group).
Only faults the block adds fail (exit 2); a fault already on main prints a WARN line.
Usage: changelog-check.py <worktree> --merge <ref> (every parent entry must survive)
       changelog-check.py <worktree> [--fix]   (compares main..HEAD; exit 2 on a fault)."""
import pathlib, re, subprocess, sys
wt = sys.argv[1]
# B1119: the combine checks each committed merge independently of main's tip.
if '--merge' in sys.argv:
    i = sys.argv.index('--merge')
    if len(sys.argv) != 4 or i != 2:
        sys.exit('usage: changelog-check.py <worktree> --merge <ref>')
    repo = pathlib.Path(__file__).resolve().parents[4]
    sys.exit(subprocess.run(['sh', str(repo / 'scripts/cf-release.sh'),
                             'changelog-merge-check', sys.argv[i + 1]], cwd=wt).returncode)
d = subprocess.run(['git', '-C', wt, 'diff', '-U0', 'main...HEAD', '--', 'CHANGELOG.md'], capture_output=True, text=True, check=True).stdout
text = open(wt + '/CHANGELOG.md').read().split('\n')
main_text = subprocess.run(['git', '-C', wt, 'show', 'main:CHANGELOG.md'], capture_output=True, text=True, check=True).stdout.split('\n')
old = set(main_text)


def shape_faults(lines):
    """(key, message) per fault of ## [Unreleased]; line numbers are 1-based (cf-release sectionShapeError)."""
    start = next((i for i, l in enumerate(lines) if l.startswith('## ') and l[3:].strip().lower().startswith('[unreleased]')), None)
    if start is None:
        return []
    end = next((i for i in range(start + 1, len(lines)) if lines[i].startswith('## ') or re.match(r'^\[[^\]]+\]:\s', lines[i])), len(lines))
    out, seen, heading = [], {}, None
    for i in range(start + 1, end):
        h = re.match(r'^###\s+(.+?)\s*$', lines[i])
        if h:
            heading, kind = h.group(1), h.group(1).lower()
            if kind in seen:
                out.append((('repeat', kind), f'CHANGELOG.md line {i + 1}: "### {heading}" repeats in "## [Unreleased]" (first at line {seen[kind] + 1}): merge them into one ### {heading} heading'))
            else:
                seen[kind] = i
        elif heading is None and re.match(r'^[-*]\s+\S', lines[i]):
            out.append((('before', lines[i]), f'CHANGELOG.md line {i + 1}: an entry of "## [Unreleased]" comes before its first ### heading: put each entry under ### Added, Changed, Deprecated, Removed, Fixed, Security'))
    return out


on_main = {k for k, _ in shape_faults(main_text)}
shape_bad = 0
for key, msg in shape_faults(text):
    if key in on_main:
        print('WARN (already on main) ' + msg, file=sys.stderr)
    else:
        print('CHANGELOG SHAPE: ' + msg, file=sys.stderr)
        shape_bad += 1

first_rel = next((i + 1 for i, l in enumerate(text) if re.match(r'## \[\d', l)), len(text) + 1)
bad = []
for m in re.finditer(r'^@@ -\S+ \+(\d+)(?:,(\d+))? @@', d, re.M):
    start, n = int(m.group(1)), int(m.group(2) or 1)
    for ln in range(start, start + n):
        if ln >= first_rel and text[ln - 1].strip() and text[ln - 1] not in old:  # a moved line is fine; a new one is not
            bad.append((ln, text[ln - 1]))
if bad and '--fix' in sys.argv:
    # move each bad line into [Unreleased] under the same ### heading (made if missing), then commit
    def sub_of(ln):
        for j in range(ln - 1, -1, -1):
            if text[j].startswith('### '): return text[j]
        return '### Added'
    moves = [(sub_of(ln), l) for ln, l in bad]
    for ln, _ in sorted(bad, reverse=True): del text[ln - 1]
    for sub, l in moves:
        first_rel = next(i for i, x in enumerate(text) if re.match(r'## \[\d', x))
        try: i = text.index(sub, 0, first_rel); text.insert(i + 2, l)
        except ValueError: text[first_rel:first_rel] = [sub, '', l, '']
    open(wt + '/CHANGELOG.md', 'w').write('\n'.join(text))
    subprocess.run(['git', '-C', wt, 'commit', '-qam', 'CHANGELOG lines under [Unreleased] (changelog-check --fix)'], check=True)
    print(f'moved {len(bad)} CHANGELOG line(s) to [Unreleased]', file=sys.stderr); sys.exit(2 if shape_bad else 0)
for ln, l in bad:
    print(f'CHANGELOG LINE OUTSIDE [Unreleased] at {ln}: {l[:100]}', file=sys.stderr)
sys.exit(2 if bad or shape_bad else 0)
