#!/usr/bin/env python3
"""Summarize a Turbolizer JSON file (--trace-turbo): per phase, the node count and
the opcodes whose counts changed since the previous phase of the same kind.
usage: 02-turbo-phases.py turbo-F-N.json [--opcodes A,B,...]"""
import json, sys, collections
path = sys.argv[1]
watch = sys.argv[3].split(',') if len(sys.argv) > 3 and sys.argv[2] == '--opcodes' else None
d = json.load(open(path))
f = d['function']
print(f"function {f['functionName']} [{f['startPosition']},{f['endPosition']}) inlinings={len(d['inlinings'])} phases={len(d['phases'])}")
prev = {}
for i, p in enumerate(d['phases']):
    t = p['type']
    if t in ('graph', 'turboshaft_graph'):
        nodes = p['data']['nodes']
        key = 'opcode' if t == 'graph' else 'title'
        live = [n for n in nodes if n.get('live', True)] if t == 'graph' else nodes
        c = collections.Counter(n[key] for n in live)
        before = prev.get(t, collections.Counter())
        delta = {k: c[k] - before[k] for k in set(c) | set(before) if c[k] != before[k]}
        prev[t] = c
        shown = sorted(delta.items(), key=lambda kv: (-abs(kv[1]), kv[0]))
        if watch:
            shown = [(k, v) for k, v in shown if k in watch]
        s = ', '.join(f"{k} {v:+d}" for k, v in shown[:8]) + (' …' if len(shown) > 8 else '')
        extra = f" blocks={len(p['data']['blocks'])}" if t == 'turboshaft_graph' else ''
        print(f"{i:2d} {t:16s} {p['name']:42s} nodes={len(live):4d}{extra}  {s}")
    elif t != 'turboshaft_custom_data':
        print(f"{i:2d} {t:16s} {p['name']}")
