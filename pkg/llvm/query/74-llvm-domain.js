  // query/74 (llvm domain, pkg/llvm): LLVM registers its tracks, stages, snapshots, remarks and debug-location sites
  // with the core (TRACE-002 design-doc 02 §2.3), and documents today's names as the llvm.v1 fragment (§4.10).
  // One scope with the core's files and every domain's; traceapi.Install joins them in file-name order.

  // ───────────────────────── stages: the function timeline, with the host's pass summaries ─────────────────────────
  // A stage is one event of the function's timeline (the same events fn.timeline(track) selects), with the fields of
  // the host's PassStep for that ordinal: changed, measures (instructions as nodes, blocks, calls, op:<opcode>), delta.
  // Loop-fragment prints have no PassStep: their changed, measures and delta are null (the next print carries them).
  const STAGE_EVENT = new WeakMap();
  function llvmPassSteps(variant, track, names) {
    const by = new Map();
    if (!hasBridge('timeline')) return by;
    names.forEach(n => callBridge('timeline', [variant, track, n]).forEach(s => { if (!by.has(s.ordinal)) by.set(s.ordinal, s); }));
    return by;
  }
  function llvmMeasures(stats) {
    if (!stats) return null;
    const out = { nodes: stats.instructions, blocks: stats.blocks, calls: stats.calls, intrinsics: stats.intrinsics, vector: stats.vector, lines: stats.lines };
    if (stats.stackLoads) out.stackLoads = stats.stackLoads;
    if (stats.stackStores) out.stackStores = stats.stackStores;
    Object.keys(stats.opcodes || {}).sort().forEach(op => { out['op:' + op] = stats.opcodes[op]; });
    return out;
  }
  function llvmStage(e, track, steps, d) {
    const s = steps.get(e.ordinal) || null;
    const st = { track, compile: null, ordinal: e.ordinal, name: e.pass, changed: s ? s.changed : null, measures: s ? llvmMeasures(s.stats) : null,
      delta: s ? s.delta : null, ref: e.ref, variant: e.variant, 'function': nameAt(d, e), pass: e.pass, header: e.header,
      printed: s ? s.printed : null, first: s ? s.first : null, loopPasses: s ? s.loopPasses || [] : [],
      scope: Object.assign({}, resolvedScopes.get(eventKey(e)) || e.scope) };
    STAGE_EVENT.set(st, e);
    return st;
  }
  function llvmStages(h, track, options) {
    Object.keys(options).forEach(k => { if (k !== 'follow') throw unknownName('unknownOption', 'llvm stages option', k, ['follow']); });
    const follow = !!options.follow;
    const sel = h.timeline(track, follow ? { follow: true } : undefined);
    const names = [h.name].concat(follow ? h.aliases().filter(x => x.phase === track).map(x => x.name) : []);
    const label = functionLabel(h) + '.stages("' + track + '"' + (follow ? ', { follow: true }' : '') + ')';
    return new StageRows({ dom: DOMAINS.get('llvm'), variant: h.variant, fn: h.name, track, compile: null, label, sel,
      list: ctx => {
        const steps = llvmPassSteps(h.variant, track, names), out = [];
        sel._each(ctx, e => { out.push(llvmStage(e, track, steps, sel._domain)); return false; });
        return out;
      } }, label);
  }
  function llvmEventOf(st) {
    const e = STAGE_EVENT.get(st);
    if (!e) throw QueryError('internal', 'an llvm stage without its header event');
    return e;
  }
  // The snapshot of a stage is today's: irSnapshot (or machineSnapshot for the machine level) of its print.
  function llvmSnapshot(st, level) {
    const e = llvmEventOf(st);
    return level === 'machine' ? machineSnapshot(e, st['function']) : irSnapshot(e, st['function']);
  }
  // Nodes of an IR snapshot: its instructions. Printed local names are not identities across prints, so a node's id is
  // its position in the function; sites are null (a print after a pass carries !dbg references, not their metadata).
  // inputs is computed when first read: parsing every instruction's operands would double the cost of a measure.
  function llvmNode(inst) {
    const n = { id: inst.index, op: inst.opcode, label: inst.text };
    let inputs;
    Object.defineProperty(n, 'inputs', { enumerable: true, get() { if (inputs === undefined) inputs = operandsOf(inst); return inputs; } });
    n.site = null;
    n.attrs = { line: inst.line, block: inst.block, result: inst.result };
    return n;
  }
  function llvmNodes(snap) {
    if (!snap.instructions) return [];
    if (!snap._nodes) Object.defineProperty(snap, '_nodes', { enumerable: false, value: snap.instructions.map(llvmNode) });
    return snap._nodes;
  }
  function llvmStageText(st, src, options) {
    const e = llvmEventOf(st), maxLines = options.maxLines || 400;
    const snap = irSnapshot(e, st['function']), whole = printOf(e);
    const text = snap && snap.functionText ? snap.functionText : whole.print, lines = text.split('\n');
    return { kind: 'text', stage: st.name, ordinal: st.ordinal, scope: snap && snap.functionText ? 'function' : 'print', 'function': st['function'],
      source: sourceWitness(e), lineRange: snap && snap.lineRange ? snap.lineRange : [1, lines.length], truncated: lines.length > maxLines,
      text: lines.slice(0, maxLines).join('\n'), trailer: snap && snap.functionText ? null : trailerInfo(whole) };
  }
  // Measuring LLVM stages is measuring the timeline: the same rows (with track and stage), the same gaps.
  function llvmMeasure(rows, metric) {
    const base = rows._src.sel;
    const sel = new EventSelection(base._domain, rows._label, (ctx, visit) => rows._each(ctx, st => visit(llvmEventOf(st))), base._base);
    sel._track = rows._src.track;
    sel._opts.parent = rows;
    return measureTimeline(sel, metric);
  }

  // ───────────────────────── sites: debug locations ─────────────────────────
  // A site is a source location of the module given to the pipeline: an instruction's own !dbg location (the innermost
  // one when it was inlined; inlinedAt keeps the call site's key). Its key is the input file's digest (12 hex digits)
  // with line and column, so a remark at that location has the same key.
  const llvmInputs = new Map();
  function llvmFileKey(variant, file) {
    if (!file) return 'unknown';
    if (!llvmInputs.has(variant)) {
      const info = hasBridge('variantInfo') ? callBridge('variantInfo', [variant]) : null;
      llvmInputs.set(variant, (info && info.inputs) || []);
    }
    const base = String(file).split('/').pop();
    const input = llvmInputs.get(variant).filter(i => String(i.path).split('/').pop() === base)[0];
    return input ? String(input.sha256).slice(0, 12) : base;
  }
  function llvmSite(variant, fn, file, line, column, inlinedAt, scope) {
    return { key: llvmFileKey(variant, file) + ':' + line + ':' + column, variant, 'function': fn, offset: null, position: null,
      file: file || null, line, column, text: null, inlinedAt: inlinedAt || null, scope: scope || null };
  }
  function diFields(s) {
    const out = {}, re = /(\w+): ("(?:[^"\\]|\\.)*"|![0-9]+|[^,]+)/g;
    let m;
    while ((m = re.exec(s)) !== null) out[m[1]] = m[2].trim();
    return out;
  }
  function parseDebugMetadata(text) {
    const md = new Map(), re = /^!(\d+) = (?:distinct )?!(DILocation|DISubprogram|DILexicalBlock|DILexicalBlockFile|DIFile)\((.*)\)\s*$/gm;
    let m;
    while ((m = re.exec(text)) !== null) md.set(m[1], { kind: m[2], fields: diFields(m[3]) });
    return md;
  }
  function scopeFile(md, ref, depth) {
    const e = md.get(String(ref || '').replace(/^!/, ''));
    if (!e || depth > 32) return { file: null, subprogram: null };
    if (e.kind === 'DIFile') return { file: unquote(e.fields.filename || '""'), subprogram: null };
    const own = e.fields.file ? scopeFile(md, e.fields.file, depth + 1).file : null;
    const parent = e.kind !== 'DISubprogram' && e.fields.scope ? scopeFile(md, e.fields.scope, depth + 1) : { file: null, subprogram: null };
    return { file: own || parent.file, subprogram: e.kind === 'DISubprogram' ? unquote(e.fields.name || '""') : parent.subprogram };
  }
  const llvmSiteCache = new Map();
  function llvmDebugSites(variant, fn, text) {
    const key = variant + '|' + fn;
    if (llvmSiteCache.has(key)) return llvmSiteCache.get(key);
    const md = parseDebugMetadata(text), lines = text.split('\n'), at = findDefine(lines, fn), out = [], seen = new Set();
    const locSite = (id, depth) => {
      const loc = md.get(id);
      if (!loc || loc.kind !== 'DILocation' || depth > 32) return null;
      const sc = scopeFile(md, loc.fields.scope, 0);
      const outer = loc.fields.inlinedAt ? locSite(loc.fields.inlinedAt.replace(/^!/, ''), depth + 1) : null;
      return llvmSite(variant, fn, sc.file, Number(loc.fields.line || 0), Number(loc.fields.column || 0), outer ? outer.key : null, sc.subprogram);
    };
    for (let i = at + 1; at >= 0 && i < lines.length && lines[i].replace(/\s+$/, '') !== '}'; i++) {
      const m = /!dbg !(\d+)/.exec(lines[i]);
      if (!m) continue;
      const s = locSite(m[1], 0);
      if (!s || seen.has(s.key)) continue;
      seen.add(s.key);
      out.push(s);
    }
    llvmSiteCache.set(key, out);
    return out;
  }
  function llvmSites(variant, fn) {
    const m = initialModuleOf(variant), facts = debugFacts(m.text, fn);
    if (!facts.functionDefined) throw Unavailable('absent', 'functionNotDefined', fn + ' is not defined in the module given to the pipeline');
    if (!facts.dbgAttachmentsInFunction)
      throw Unavailable('unavailable', 'missingDebugLocations', 'the module given to the pipeline has no debug locations in ' + fn + ' (capture with --debug-lines)');
    return llvmDebugSites(variant, fn, m.text);
  }

  // ───────────────────────── events: optimization remarks ─────────────────────────
  // A remark is an event of kind remark; its type is the remark's own kind (passed, missed, analysis, …) and its ref
  // cites the remarks file (FileRef: file, fileSHA, entry = the remark's index in it).
  const llvmRemarkEvents = new Map(), llvmRemarkSpecs = new Map();
  function llvmRemarkRef(variant, r) {
    const k = variant + '|' + r.phase;
    if (!llvmRemarkSpecs.has(k)) llvmRemarkSpecs.set(k, hasBridge('remarkSpec') ? callBridge('remarkSpec', [variant, r.phase]) : null);
    const spec = llvmRemarkSpecs.get(k);
    return { variant, phase: r.phase, file: spec ? spec.path : null, fileSHA: spec ? spec.sha256 : null, entry: r.index };
  }
  function llvmRemarkEvent(variant, r) {
    return { kind: 'remark', type: r.kind, variant, 'function': r['function'] || null,
      site: r.file && r.line ? llvmSite(variant, r['function'] || null, r.file, r.line, r.column || 0, null, null) : null,
      time: null, ref: llvmRemarkRef(variant, r), phase: r.phase, index: r.index, pass: r.pass, name: r.name, message: r.message,
      args: r.args || [], file: r.file || null, line: r.line || null, column: r.column || null, hotness: r.hotness === undefined ? null : r.hotness };
  }
  function llvmEvents(variant, fn, kind) {
    if (kind !== 'remark') return [];
    const key = variant + '|' + (fn || '');
    if (!llvmRemarkEvents.has(key)) {
      const phases = remarkPhases(variant);
      if (!phases.length)
        throw Unavailable('unavailable', 'missingRemarksArtifact', 'no LLVM optimization-remarks artifact was captured for ' + variant + ' (capture records them unless --remarks=false); that is not zero remarks');
      let out = [];
      phases.forEach(p => { out = out.concat(remarkRows(variant, p, { 'function': fn || '', kind: '', pass: '', name: '' }).map(r => llvmRemarkEvent(variant, r))); });
      llvmRemarkEvents.set(key, out);
    }
    return llvmRemarkEvents.get(key);
  }

  // ───────────────────────── docs ─────────────────────────
  function llvmVariantInfo(variant) { try { return hasBridge('variantInfo') ? callBridge('variantInfo', [variant]) : null; } catch (err) { return null; } }
  function llvmDocs(h, what) {
    const variant = what === 'variant' ? h.name : h.variant, info = llvmVariantInfo(variant), tracks = phasesOf(variant);
    const remarks = remarkPhases(variant).length ? 'remarks captured' : 'no remarks captured';
    return { title: (what === 'function' ? h.name + ' · ' : '') + 'llvm · ' + variant,
      summary: (info && info.target ? info.target + ' ' + (info.level || '') + ' · ' : '') + 'tracks ' + tracks.join(', ') + ' · ' + remarks };
  }

  core.domain({
    name: 'llvm',
    tracks: ['middle', 'backend'],
    kinds: ['remark'],
    nodeUnit: 'static instruction sites',
    fields: {
      stage: ['variant', 'function', 'pass', 'header', 'printed', 'first', 'loopPasses', 'scope'],
      site: ['inlinedAt', 'scope'],
      event: { remark: ['phase', 'index', 'pass', 'name', 'message', 'args', 'file', 'line', 'column', 'hotness'] },
    },
    variant: name => new Run(name),
    describeVariant: v => ({ variant: v, domain: 'llvm', phases: new Run(v).phases() }),
    tracksOf: variant => phasesOf(variant),
    normalizeTrack: (variant, track) => normalizePhase(variant, track),
    stages: llvmStages,
    snapshot: llvmSnapshot,
    nodesOf: llvmNodes,
    text: llvmStageText,
    measure: llvmMeasure,
    events: llvmEvents,
    sites: llvmSites,
    docs: { 'function': h => llvmDocs(h, 'function'), variant: h => llvmDocs(h, 'variant') },
  });

  // ───────────────────────── llvm.v1: today's names ─────────────────────────
  // They stay methods of the LLVM handles and keep their answers; the registry marks them legacy and shows the
  // grammar's form, and calling one on another domain's handle is notInDomain with that form as the fix.
  LEGACY_DOCS.set('llvm', {
    'function': {
      timeline: { signature: 'timeline(phase, { follow }?)', summary: 'the function\'s dumps in one stream', grammar: 'stages(track, { follow })', core: 'stages(track)' },
      passes: { signature: 'passes(phase?, { all, pass }?)', summary: 'the passes that changed the function (eager)', grammar: 'stages(track).where({ changed: true })', core: 'stages(track)' },
      passTotals: { signature: 'passTotals(phase?)', summary: 'per pass: runs, changes, summed deltas (eager)', grammar: 'stages(track) grouped by name' },
      stats: { signature: 'stats(phase, ordinal?)', summary: 'the function\'s size at its last print (eager)', grammar: 'stages(track).last() → measures' },
      remarks: { signature: 'remarks({ kind, pass, name }?)', summary: 'the function\'s remarks (eager)', grammar: 'events("remark").where({ type })', core: 'events("remark")' },
      aliases: { signature: 'aliases()', summary: 'earlier names of the function, newest first', grammar: 'stages(track, { follow: true })' },
      argument: { signature: 'argument(i)', summary: 'an argument, for q.ir pointer filters', grammar: 'q.ir…pointer(fn.argument(i))' },
      initialState: { signature: 'initialState()', summary: 'the function in the module given to the pipeline', grammar: 'v.initialModule().state(name)' },
      'with': { signature: 'with(fragment)', summary: 'a fragment\'s members for this function', grammar: 'use(fragment)' },
    },
    variant: {
      phases: { signature: 'phases()', summary: 'the variant\'s streams', grammar: 'tracks()' },
      renames: { signature: 'renames()', summary: 'functions that continued under another name', grammar: 'renames()' },
      initialModule: { signature: 'initialModule()', summary: 'the module given to the pipeline', grammar: 'initialModule()' },
      remarks: { signature: 'remarks()', summary: 'the variant\'s remarks', grammar: 'events("remark")', core: 'events("remark")' },
      describe: { signature: 'describe()', summary: 'target, level, tools, commands', grammar: 'doc()' },
      module: { signature: 'module(kind)', summary: 'the initial or final module, or the assembly', grammar: 'module(kind)' },
    },
  });
