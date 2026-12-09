#!/usr/bin/env python3
"""For one Turbolizer JSON file and one graph phase, walk every node's origin chain
(origin.nodeId -> that node's origin, ...) back to the bytecode offset it came from.
usage: 05-origin-chains.py turbo.json PHASE OPCODE_PREFIX"""
import json, sys, collections
d = json.load(open(sys.argv[1])); phase, prefix = sys.argv[2], sys.argv[3]
origin = {}   # node id -> origin record, from every graph phase up to PHASE
target = None
for p in d['phases']:
    if p['type'] != 'graph': continue
    for n in p['data']['nodes']:
        origin.setdefault(n['id'], n.get('origin'))
    if p['name'] == phase:
        target = p['data']['nodes']; break
def chain(i):
    out, seen = [], set()
    while i not in seen:
        seen.add(i); o = origin.get(i)
        if not o: return out + [f"#{i}(no origin)"]
        if 'bytecodePosition' in o: return out + [f"#{i}<-bytecode@{o['bytecodePosition']}"]
        out.append(f"#{i}<-{o['reducer'] or '?'}/{o['phase'].replace('V8.TF','')}"); i = o['nodeId']
    return out
by_offset = collections.defaultdict(list)
for n in target:
    if n['opcode'].startswith(prefix) and n.get('live', True):
        c = chain(n['id']); print(n['opcode'], ' '.join(c))
        by_offset[c[-1].split('@')[-1]].append(n['id'])
print('surviving per bytecode offset:', dict(by_offset))
