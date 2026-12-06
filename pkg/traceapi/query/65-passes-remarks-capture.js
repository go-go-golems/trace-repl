  // query/65: pass summaries, optimization remarks, capture metadata and comparisons (one scope with the other files here; install.go joins them in file-name order)
  // The host computes these in Go from the verified streams (tracearchive.FunctionTimeline, Remarks): a timeline of a
  // 20,000-line function is a second there and would not fit a cell's deadline as JavaScript parsing every print.
  function hasBridge(method) { return !!bridge && typeof bridge[method] === 'function'; }
  function requireBridge(method, what) {
    if (!hasBridge(method)) throw QueryError('unavailable', what + ' needs a host that provides __trace.' + method + ' (this session has none)');
  }
  function remarkPhases(variant) { return hasBridge('remarkPhases') ? callBridge('remarkPhases', [variant]) : []; }
  function remarksAvailable() { return index().variants.some(v => remarkPhases(v).length > 0); }
  // Remark pass names (the "Pass:" field) and the pipeline passes that emit them. A remark carries no ordinal, so
  // forEvent(e) returns the remarks of every run of e's pass on e's function.
  const REMARK_PASSES = {
    inline: ['InlinerPass', 'AlwaysInlinerPass', 'ModuleInlinerPass'], 'loop-vectorize': ['LoopVectorizePass'],
    'slp-vectorizer': ['SLPVectorizerPass'], licm: ['LICMPass'], gvn: ['GVNPass'], 'gvn-hoist': ['GVNHoistPass'], 'gvn-sink': ['GVNSinkPass'],
    'loop-unroll': ['LoopUnrollPass', 'LoopFullUnrollPass'], 'loop-unroll-and-jam': ['LoopUnrollAndJamPass'], 'loop-delete': ['LoopDeletionPass'],
    'loop-idiom': ['LoopIdiomRecognizePass'], sroa: ['SROAPass'], tailcallelim: ['TailCallElimPass'], memcpyopt: ['MemCpyOptPass'],
    'simple-loop-unswitch': ['SimpleLoopUnswitchPass'], 'loop-distribute': ['LoopDistributePass'], 'loop-load-elim': ['LoopLoadEliminationPass'],
    'loop-interchange': ['LoopInterchangePass'], 'loop-flatten': ['LoopFlattenPass'], dse: ['DSEPass'], 'annotation-remarks': ['AnnotationRemarksPass'],
    'hotcoldsplit': ['HotColdSplittingPass'], 'loop-versioning-licm': ['LoopVersioningLICMPass'], openmp: ['OpenMPOptPass', 'OpenMPOptCGSCCPass'],
    regalloc: ['greedy', 'regallocfast', 'regallocbasic'], prologepilog: ['prologepilog'], 'machine-outliner': ['machine-outliner'],
    'early-ifcvt': ['early-ifcvt'], machinelicm: ['machinelicm', 'early-machinelicm'], 'asm-printer': ['asm-printer'],
    'stack-protector': ['stack-protector'], 'sdagisel': ['amdgpu-isel', 'x86-isel', 'riscv-isel', 'wasm-isel', 'finalize-isel'],
  };
  function remarkRows(variant, phase, filter) {
    requireBridge('remarks', 'remarks');
    return callBridge('remarks', [variant, phase || '', filter || {}]);
  }
  // Replaces the placeholder of query/60: remarks are available when the capture recorded them.
  Remarks.prototype._plan = function (label, eventPick, filter) {
    const v = this.variant, self = this;
    return new FnPlan('remarks', label, ctx => {
      const phases = remarkPhases(v);
      if (!phases.length) {
        const out = { kind: 'remarks', status: 'unavailable', reason: 'missingRemarksArtifact', variant: v,
          why: 'no LLVM optimization-remarks artifact was captured for this variant (capture records them unless --remarks=false); that is different from an artifact with zero matching remarks',
          note: 'remarks from another compiler (e.g. GCC) carry their own provenance and are never attributed to LLVM' };
        if (eventPick) { const r = eventPick._resolve(ctx); out.event = r.status === 'found' ? sourceWitness(r.record) : { status: r.status }; }
        return out;
      }
      let f = Object.assign({}, filter || {}), passes = null, event = null, note = null;
      if (eventPick) {
        const r = eventPick._resolve(ctx);
        if (r.status !== 'found') return { kind: 'remarks', status: r.status, variant: v, rows: [], count: 0 };
        event = r.record;
        const fn = event.function || (resolveScope(event) || {}).function;
        if (fn) f.function = fn;
        passes = Object.keys(REMARK_PASSES).filter(k => REMARK_PASSES[k].indexOf(event.pass) >= 0);
        note = passes.length
          ? 'remarks carry no ordinal: these are the remarks of every run of ' + event.pass + ' on ' + (fn || 'the module') + ' (remark pass ' + passes.join(', ') + ')'
          : 'no remark pass is known to come from ' + event.pass + '; the rows are empty';
      }
      let rows = [];
      phases.forEach(p => { if (!f.phase || f.phase === p) rows = rows.concat(remarkRows(v, p, { function: f.function || '', kind: f.kind || '', pass: f.pass || '', name: f.name || '' })); });
      if (passes) rows = rows.filter(r => passes.indexOf(r.pass) >= 0);
      if (typeof self._where === 'function') rows = rows.filter(self._where);
      const out = { kind: 'remarks', status: 'available', variant: v, count: rows.length, rows };
      if (event) out.event = sourceWitness(event);
      if (note) out.note = note;
      return out;
    });
  };
  Remarks.prototype.forFunction = function (fn) { return this._plan('a.variant("' + this.variant + '").remarks().forFunction("' + fn + '")', null, { function: fn }); };
  Remarks.prototype.all = function (filter) {
    if (filter !== undefined && (filter === null || typeof filter !== 'object'))
      throw QueryError('badArgument', 'remarks().all(filter) takes { function, kind, pass, name, phase }', { fix: 'run.remarks().all({ kind: "missed", pass: "loop-vectorize" })' });
    return this._plan('a.variant("' + this.variant + '").remarks().all(' + (filter ? JSON.stringify(filter) : '') + ')', null, filter || {});
  };
  // Eager forms: plain rows now, and counts by kind, pass and name.
  Remarks.prototype.list = function (filter) { const r = q.run(this.all(filter || {})); return r.rows || []; };
  Remarks.prototype.summary = function (filter) {
    const counts = new Map();
    this.list(filter).forEach(r => { const k = r.kind + '|' + r.pass + '|' + r.name; counts.set(k, (counts.get(k) || 0) + 1); });
    return Array.from(counts.entries()).map(([k, n]) => { const [kind, pass, name] = k.split('|'); return { kind, pass, name, count: n }; })
      .sort((x, y) => y.count - x.count || (x.pass < y.pass ? -1 : x.pass > y.pass ? 1 : 0));
  };
  Remarks.prototype.phases = function () { return remarkPhases(this.variant); };
  Remarks.prototype.help = function () { return helpText('remarks'); };

  // ── pass summaries of one function (computed by the host) ──
  function passSteps(variant, phase, fn) {
    requireBridge('timeline', 'passes()');
    return callBridge('timeline', [variant, phase, fn]);
  }
  FunctionHandle.prototype.passes = function (phase, options) {
    const p = normalizePhase(this.variant, phase === undefined ? defaultPhase(this.variant) : requireString(phase, 'passes(phase)'));
    const o = options || {};
    Object.keys(o).forEach(k => { if (['all', 'pass'].indexOf(k) < 0) throw unknownName('unknownOption', 'passes option', k, ['all', 'pass']); });
    return passSteps(this.variant, p, this.name)
      .filter(s => (o.all || s.changed || s.first) && (!o.pass || s.pass === o.pass))
      .map(s => ({ ordinal: s.ordinal, pass: s.pass, changed: s.changed, first: s.first, printed: s.printed,
        instructions: s.stats ? s.stats.instructions : null, blocks: s.stats ? s.stats.blocks : null, calls: s.stats ? s.stats.calls : null,
        delta: s.delta, loopPasses: s.loopPasses || [], ref: s.ref }));
  };
  FunctionHandle.prototype.passTotals = function (phase) {
    const p = normalizePhase(this.variant, phase === undefined ? defaultPhase(this.variant) : requireString(phase, 'passTotals(phase)'));
    requireBridge('passTotals', 'passTotals()');
    return callBridge('passTotals', [this.variant, p, this.name]);
  };
  FunctionHandle.prototype.stats = function (phase, ordinal) {
    const p = normalizePhase(this.variant, requireString(phase, 'stats(phase, ordinal?)'));
    const steps = passSteps(this.variant, p, this.name);
    if (!steps.length) throw QueryError('absent', this.name + ' is printed nowhere in ' + this.variant + '/' + p);
    if (ordinal === undefined) return steps[steps.length - 1].stats;
    const s = steps.filter(x => x.ordinal <= ordinal).pop();
    if (!s) throw QueryError('noEarlierPrint', this.name + ' has no print at or before ordinal ' + ordinal + ' in ' + this.variant + '/' + p);
    return Object.assign({ asOf: s.ordinal, pass: s.pass }, s.stats);
  };
  FunctionHandle.prototype.remarks = function (filter) {
    return new Remarks(this.variant).list(Object.assign({}, filter || {}, { function: this.name }));
  };
  // ── capture metadata ──
  Run.prototype.describe = function () {
    const info = hasBridge('variantInfo') ? callBridge('variantInfo', [this.name]) : null;
    return { variant: this.name, phases: this.phases(), remarks: remarkPhases(this.name), capture: info };
  };
  Run.prototype.module = function (kind) {
    requireBridge('module', 'run.module(kind)');
    return callBridge('module', [this.name, requireString(kind, 'module(kind)', 'run.module("final")')]);
  };
  // ── comparisons between variants (two levels, two targets) of this capture ──
  // a.comparePasses({ left: "x86_64-o2", right: "wasm32-o2", function: "f", phase: "middle", rightFunction? })
  archive.comparePasses = function (spec) {
    const s = spec || {};
    ['left', 'right', 'function'].forEach(k => { if (typeof s[k] !== 'string' || !s[k]) throw QueryError('badArgument', 'comparePasses needs { left, right, function } (variant, variant, function name)', { fix: 'a.comparePasses({ left: "' + index().variants[0] + '", right: "' + (index().variants[1] || index().variants[0]) + '", function: "f" })' }); });
    [s.left, s.right].forEach(v => { if (index().variants.indexOf(v) < 0) throw unknownName('unknownVariant', 'variant', v, index().variants); });
    requireBridge('comparePasses', 'comparePasses');
    const rows = callBridge('comparePasses', [s.left, s.right, s.phase || 'middle', s.function, s.rightFunction || s.function]);
    return s.all ? rows : rows.filter(r => r.only !== 'neither');
  };
  archive.compareRemarks = function (spec) {
    const s = spec || {};
    ['left', 'right'].forEach(k => { if (typeof s[k] !== 'string' || index().variants.indexOf(s[k]) < 0) throw unknownName('unknownVariant', 'variant', s[k], index().variants); });
    const count = (v, fn) => { const m = new Map(); new Remarks(v).list(fn ? { function: fn } : {}).forEach(r => { const k = r.kind + '|' + r.pass + '|' + r.name; m.set(k, (m.get(k) || 0) + 1); }); return m; };
    const l = count(s.left, s.function), r = count(s.right, s.rightFunction || s.function), keys = new Set([...l.keys(), ...r.keys()]);
    return Array.from(keys).map(k => { const [kind, pass, name] = k.split('|'); const a0 = l.get(k) || 0, b0 = r.get(k) || 0; return { kind, pass, name, left: a0, right: b0, difference: b0 - a0 }; })
      .sort((x, y) => Math.abs(y.difference) - Math.abs(x.difference) || (x.pass < y.pass ? -1 : x.pass > y.pass ? 1 : 0));
  };
  archive.manifest = function () { return hasBridge('manifest') ? callBridge('manifest', []) : null; };
  function defaultPhase(variant) { const ps = phasesOf(variant); return ps.indexOf('middle') >= 0 ? 'middle' : ps[0]; }
