  // query/82 (v8 domain, pkg/v8): V8 registers its handles, tracks, stages, graph nodes, bytecode sites and events with
  // the core (TRACE-002 design-doc 02 §2.3; design-doc 01 §5.5), and its shorthands as the v8.v1 fragment.
  // One scope with the core's files and every domain's; traceapi.Install joins them in file-name order.

  // ───────────────────────── handles ─────────────────────────
  // A v8 variant is one run of one program; a v8 function is one function of it, named by its label: "(top)" for the
  // program's top-level code, its debug name when that is unique, else its id (name#bytecode-digest).
  const v8FunctionLists = new Map(), v8Descriptions = new Map();
  function v8Functions(variant) {
    if (!v8FunctionLists.has(variant)) v8FunctionLists.set(variant, callBridge('v8Functions', [variant]));
    return v8FunctionLists.get(variant);
  }
  function v8Describe(variant) {
    if (!v8Descriptions.has(variant)) v8Descriptions.set(variant, callBridge('v8Describe', [variant]));
    return v8Descriptions.get(variant);
  }
  class V8Variant {
    constructor(name) { this.name = name; }
    _handleKind() { return { noun: 'variant', domain: 'v8', label: 'a.variant("' + this.name + '")' }; }
    // The program's functions, by the names function(name) takes; { compiled: true } keeps those TurboFan compiled.
    functions(filter) {
      if (filter !== undefined && !isPlainObject(filter)) throw QueryError('badArgument', 'functions(filter) takes { compiled }', { fix: 'v.functions({ compiled: true })' });
      Object.keys(filter || {}).forEach(k => { if (k !== 'compiled') throw unknownName('unknownOption', 'functions filter', k, ['compiled']); });
      return v8Functions(this.name).filter(f => !filter || filter.compiled === undefined || (f.compiles.length > 0) === !!filter.compiled).map(f => f.name);
    }
    function(name) {
      if (name instanceof Param) throw QueryError('badArgument', 'function(param) is refused: handles are eager, so a parameter cannot choose one',
        { fix: 'build one plan per function and choose with q.choose(param, { name: plan, … })' });
      requireString(name, 'function(name)', 'a.variant("' + this.name + '").function("' + (this.functions()[0] || '(top)') + '")');
      const fs = v8Functions(this.name);
      let f = fs.filter(x => x.name === name || x.id === name)[0];
      if (!f && name === '') f = fs.filter(x => x.top)[0];
      if (!f) {
        const named = fs.filter(x => x.debugName === name);
        if (named.length > 1) throw QueryError('ambiguous', this.name + ' has ' + named.length + ' functions named ' + name + '; name one by its id',
          { valid: named.map(x => x.id) });
        f = named[0];
      }
      if (!f) throw unknownName('unknownFunction', 'function of ' + this.name, name, fs.map(x => x.name));
      return new V8Function(this.name, f);
    }
    toJSON() { return { variant: this.name, domain: 'v8' }; }
  }
  class V8Function {
    constructor(variant, info) {
      this.variant = variant; this.name = info.name; this.id = info.id;
      Object.defineProperty(this, '_info', { value: info, enumerable: false });
    }
    _handleKind() { return { noun: 'function', domain: 'v8', label: functionLabel(this) }; }
    toJSON() { return { variant: this.variant, 'function': this.name, id: this.id }; }
  }
  installVariantCore(V8Variant.prototype);
  installFunctionCore(V8Function.prototype);
  [V8Variant.prototype, V8Function.prototype].forEach(p => { p.doc = docMethod; p.use = useOnHandle; });
  exposable(V8Variant, 'variant');
  exposable(V8Function, 'function');

  // ───────────────────────── stages: one TurboFan compile's phases ─────────────────────────
  // fn.stages(track) reads the function's last compile; { compile: id } names one by its optimization id. A stage's
  // ordinal is its index in the Turbolizer file's phases, which is also its ref's entry.
  function v8Stages(h, track, options) {
    Object.keys(options).forEach(k => { if (k !== 'compile') throw unknownName('unknownOption', 'v8 stages option', k, ['compile']); });
    const compile = options.compile === undefined ? -1 : options.compile;
    if (compile !== -1) {
      const ids = v8CompileIds(h);
      if (typeof compile !== 'number' || ids.indexOf(compile) < 0)
        throw unknownName('unknownCompile', 'TurboFan compile of ' + h.name + ' (an optimization id)', String(compile), ids.map(String), functionLabel(h) + '.stages("' + track + '", { compile: ' + (ids[0] === undefined ? 0 : ids[0]) + ' })');
    }
    const label = functionLabel(h) + '.stages("' + track + '"' + (compile >= 0 ? ', { compile: ' + compile + ' }' : '') + ')';
    return new StageRows({ dom: DOMAINS.get('v8'), variant: h.variant, fn: h.name, track, compile: compile >= 0 ? compile : null, label,
      list: () => {
        const out = callBridge('v8Stages', [h.variant, h.name, track, compile]);
        if (!out.length) throw Unavailable('absent', 'notCompiled', h.name + ' was not compiled by TurboFan in ' + h.variant + ' (fn.events("tier") shows how far it got)');
        return out;
      } }, label);
  }
  function v8CompileIds(h) { return callBridge('v8Compiles', [h.variant, h.name]).map(c => c.compile); }
  // The snapshot of a graph stage: its nodes, each with the bytecode site its origin chain leads to. Codegen stages are
  // text, so they have no nodes to count.
  function v8Snapshot(st) {
    return cacheSnapshot('v8|' + st.variant + '|' + st.compile + '|' + st.ordinal, () => {
      if (st.track === 'codegen')
        return { status: 'unsupported', reason: 'textStage', why: st.name + ' is a ' + st.type + ' stage: text, not a graph (read it with .text())', domain: 'v8', stage: st };
      const nodes = callBridge('v8Nodes', [st.variant, st.compile, st.ordinal]);
      return { status: 'available', domain: 'v8', stage: st, nodes, approxBytes: 300 * nodes.length };
    });
  }
  function v8StageText(st, src, options) {
    const t = callBridge('v8Text', [st.variant, st.compile, st.ordinal]), maxLines = options.maxLines || 400, lines = t.text.split('\n');
    return { kind: 'text', stage: st.name, track: st.track, compile: st.compile, ordinal: st.ordinal, 'function': st['function'], ref: st.ref,
      lineRange: [1, Math.min(lines.length, maxLines)], truncated: lines.length > maxLines, text: lines.slice(0, maxLines).join('\n') };
  }

  // ───────────────────────── events and sites ─────────────────────────
  // A kind the variant was captured without is unavailable (with the flag it needs), never an empty list.
  const V8_MISSING = { tier: 'missingFunctionEvents', compile: 'missingTraceOpt', ic: 'missingLogIC', map: 'missingLogMaps',
    feedback: 'missingFeedbackVector', deopt: 'missingTraceDeopt' };
  const v8EventCache = new Map(), v8SiteCache = new Map();
  function v8Events(variant, fn, kind) {
    const missing = v8Describe(variant).unavailable.filter(u => u.kind === kind)[0];
    if (missing) throw Unavailable('unavailable', V8_MISSING[kind], variant + ' was captured without ' + missing.flag + ', so it has no ' + kind + ' events (that is not zero events)');
    const key = variant + '|' + (fn || '') + '|' + kind;
    if (!v8EventCache.has(key)) v8EventCache.set(key, callBridge('v8Events', [variant, fn || '', kind]));
    return v8EventCache.get(key);
  }
  function v8Sites(variant, fn) {
    const key = variant + '|' + fn;
    if (!v8SiteCache.has(key)) v8SiteCache.set(key, callBridge('v8Sites', [variant, fn]));
    return v8SiteCache.get(key);
  }

  // ───────────────────────── docs ─────────────────────────
  function v8Docs(h, what) {
    const variant = what === 'variant' ? h.name : h.variant, d = v8Describe(variant);
    const out = { title: (what === 'function' ? h.name + ' · ' : '') + 'v8 · ' + variant,
      summary: d.program + ' under node ' + d.node + ' (V8 ' + d.v8 + ')' + (d.flags && d.flags !== 'default' ? ' with ' + d.flags : '') +
        ' · tracks turbofan, turboshaft, codegen · events ' + Object.keys(d.events).filter(k => d.events[k]).map(k => k + ' ' + d.events[k]).join(', '),
      unavailable: d.unavailable };
    if (what === 'function') {
      const ids = v8Functions(h.variant).filter(f => f.name === h.name)[0].compiles;
      out.summary = (ids.length ? 'compiled by TurboFan ' + ids.length + ' time' + (ids.length > 1 ? 's' : '') + ' (opt ids ' + ids.join(', ') + ')' : 'never compiled by TurboFan') + ' · ' + out.summary;
    }
    return out;
  }

  const V8_DOMAIN = core.domain({
    name: 'v8',
    tracks: ['turbofan', 'turboshaft', 'codegen'],
    kinds: ['tier', 'compile', 'ic', 'map', 'feedback', 'deopt'],
    nodeUnit: 'graph nodes',
    fields: {
      stage: ['variant', 'function', 'type', 'osr'],
      site: ['slot', 'feedback'],
      event: {
        tier: ['ms', 'compile'],
        compile: ['compile', 'osr', 'target', 'reason', 'took'],
        ic: ['from', 'to', 'fromState', 'toState', 'map', 'key', 'modifier', 'slowReason', 'line', 'column', 'slot'],
        map: ['from', 'to', 'reason', 'name', 'line', 'column'],
        feedback: ['compile', 'slot', 'state', 'maps', 'invocations', 'text'],
        deopt: ['compile', 'reason', 'pc', 'code', 'scriptOffset', 'inlining', 'location', 'logRef', 'feedbackAtCompile'],
      },
    },
    // addresses and optimization ids name things inside one run only
    runLocal: { stage: ['compile'], event: { tier: ['compile'], compile: ['compile'], ic: ['map'], map: ['from', 'to'],
      feedback: ['compile', 'maps'], deopt: ['compile', 'pc', 'code'] } },
    variant: name => new V8Variant(name),
    describeVariant: v => { const d = v8Describe(v); return { variant: v, domain: 'v8', program: d.program, flags: d.flags, functions: d.functions, compiles: d.compiles }; },
    tracksOf: () => ['turbofan', 'turboshaft', 'codegen'],
    stages: v8Stages,
    snapshot: v8Snapshot,
    text: v8StageText,
    events: v8Events,
    sites: v8Sites,
    docs: { 'function': h => v8Docs(h, 'function'), variant: h => v8Docs(h, 'variant') },
  });

  // ───────────────────────── v8.v1: shorthands ─────────────────────────
  // Each member is one expression of the grammar; calling one on another domain's handle is notInDomain with that form.
  // Built after the registration: a fragment's target names a registered domain.
  const V8_V1 = fragment('v8.v1')
    .on('v8.function', {
      ics: (fn, spec) => fn.events('ic', spec),
      deopts: (fn, spec) => fn.events('deopt', spec),
      history: fn => fn.events('tier'),
      // the feedback TurboFan read for the function's last compile, unless the spec names one ({ compile: id })
      feedback: (fn, spec) => {
        const ids = fn.compiles().map(c => c.compile);
        return fn.events('feedback', Object.assign(ids.length ? { compile: ids[ids.length - 1] } : {}, spec || {}));
      },
      compiles: fn => callBridge('v8Compiles', [fn.variant, fn.name]),
      describe: fn => copyRecord(v8Functions(fn.variant).filter(f => f.name === fn.name)[0]),
    })
    .on('v8.variant', {
      describe: v => copyRecord(v8Describe(v.name)),
    })
    .doc({ title: 'v8.v1', summary: 'shorthands of the v8 domain: each is one grammar expression or an eager listing',
      members: {
        ics: { signature: 'ics(spec?)', summary: 'the function\'s inline-cache events', core: 'events("ic")' },
        deopts: { signature: 'deopts(spec?)', summary: 'the function\'s deoptimizations', core: 'events("deopt")' },
        history: { signature: 'history()', summary: 'the function\'s tier events: parsed, interpreted, baseline, turbofan', core: 'events("tier")' },
        feedback: { signature: 'feedback(spec?)', summary: 'the feedback slots TurboFan read at the last compile', core: 'events("feedback")' },
        compiles: { signature: 'compiles()', summary: 'the function\'s TurboFan compiles (eager): opt id, osr, tracks, deopts', core: 'stages("turbofan", { compile })' },
        describe: { signature: 'describe()', summary: 'a function: id, extent, bytecode length, compiles, code objects; a variant: program, flags, event counts, unavailable kinds (eager)' },
      } });
  V8_DOMAIN.fragments.push(V8_V1);
