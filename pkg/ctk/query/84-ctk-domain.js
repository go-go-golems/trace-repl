  // query/84 (ctk domain, pkg/ctk): compiler-toolkit's apps/js registers its handles, tracks, stages, ops, bytecode sites
  // and refusals with the core (TRACE-002 design-doc 01 §6; CTK-JS-TRACE-REPL design-doc 01), and its shorthands as the
  // ctk.v1 fragment. One scope with the core's files and every domain's; traceapi.Install joins them in file-name order.

  // ───────────────────────── handles ─────────────────────────
  // A ctk variant is one program compiled whole by apps/js; a ctk function is one function of it, named as the v8
  // domain names the same function: "(top)", its debug name when that is unique, else its key (name#bytecode-digest).
  const ctkFunctionLists = new Map(), ctkDescriptions = new Map();
  function ctkFunctions(variant) {
    if (!ctkFunctionLists.has(variant)) ctkFunctionLists.set(variant, callBridge('ctkFunctions', [variant]));
    return ctkFunctionLists.get(variant);
  }
  function ctkDescribe(variant) {
    if (!ctkDescriptions.has(variant)) ctkDescriptions.set(variant, callBridge('ctkDescribe', [variant]));
    return ctkDescriptions.get(variant);
  }
  class CtkVariant {
    constructor(name) { this.name = name; }
    _handleKind() { return { noun: 'variant', domain: 'ctk', label: 'a.variant("' + this.name + '")' }; }
    // The program's functions, by the names function(name) takes; { compiled: true } keeps those apps/js compiled.
    functions(filter) {
      if (filter !== undefined && !isPlainObject(filter)) throw QueryError('badArgument', 'functions(filter) takes { compiled }', { fix: 'v.functions({ compiled: true })' });
      Object.keys(filter || {}).forEach(k => { if (k !== 'compiled') throw unknownName('unknownOption', 'functions filter', k, ['compiled']); });
      return ctkFunctions(this.name).filter(f => !filter || filter.compiled === undefined || f.compiled === !!filter.compiled).map(f => f.name);
    }
    // A function by its label, its key (the v8 domain's id) or apps/js's own id.
    function(name) {
      if (name instanceof Param) throw QueryError('badArgument', 'function(param) is refused: handles are eager, so a parameter cannot choose one',
        { fix: 'build one plan per function and choose with q.choose(param, { name: plan, … })' });
      requireString(name, 'function(name)', 'a.variant("' + this.name + '").function("' + (this.functions()[0] || '(top)') + '")');
      const fs = ctkFunctions(this.name);
      const f = fs.filter(x => x.name === name || x.id === name || x.ctkId === name)[0];
      if (!f) throw unknownName('unknownFunction', 'function of ' + this.name, name, fs.map(x => x.name));
      return new CtkFunction(this.name, f);
    }
    toJSON() { return { variant: this.name, domain: 'ctk' }; }
  }
  class CtkFunction {
    constructor(variant, info) {
      this.variant = variant; this.name = info.name; this.id = info.id;
      Object.defineProperty(this, '_info', { value: info, enumerable: false });
    }
    _handleKind() { return { noun: 'function', domain: 'ctk', label: functionLabel(this) }; }
    toJSON() { return { variant: this.variant, 'function': this.name, id: this.id }; }
  }
  installVariantCore(CtkVariant.prototype);
  installFunctionCore(CtkFunction.prototype);
  [CtkVariant.prototype, CtkFunction.prototype].forEach(p => { p.doc = docMethod; p.use = useOnHandle; });
  exposable(CtkVariant, 'variant');
  exposable(CtkFunction, 'function');

  // ───────────────────────── stages: one function's steps through one IR ─────────────────────────
  // ign has one stage (translate), tjs one (speculate-whole), mid one per step that changed the function (lower, then
  // mid's passes). A stage's ordinal is its index in the track; its ref cites the stage's entry (seq) in stages.json.
  function ctkStages(h, track, options) {
    Object.keys(options).forEach(k => { throw unknownName('unknownOption', 'ctk stages option', k, []); });
    const label = functionLabel(h) + '.stages("' + track + '")';
    return new StageRows({ dom: DOMAINS.get('ctk'), variant: h.variant, fn: h.name, track, compile: null, label,
      list: () => {
        const out = callBridge('ctkStages', [h.variant, h.name, track]);
        if (!out.length && track === 'native') throw Unavailable('absent', 'noNativeCosts', h.name + ' has no native calls track in ' + h.variant +
          ' (capture a compiled function with --ctk-native-costs)');
        if (!out.length) throw Unavailable('absent', 'notCompiled', h.name + ' has no ' + track + ' stage in ' + h.variant +
          ' (apps/js refused it: fn.events("refused") says why)');
        return out;
      } }, label);
  }
  // The snapshot of a stage: its ops, each with the bytecode site it came from.
  function ctkSnapshot(st) {
    return cacheSnapshot('ctk|' + st.variant + '|' + st['function'] + '|' + st.track + '|' + st.ordinal, () => {
      const nodes = callBridge('ctkNodes', [st.variant, st['function'], st.track, st.ordinal]);
      return { status: 'available', domain: 'ctk', stage: st, nodes, approxBytes: 250 * nodes.length };
    });
  }
  function ctkStageText(st, src, options) {
    const t = callBridge('ctkText', [st.variant, st['function'], st.track, st.ordinal]), maxLines = options.maxLines || 400, lines = t.text.split('\n');
    return { kind: 'text', stage: st.name, track: st.track, ordinal: st.ordinal, 'function': st['function'], ref: st.ref,
      lineRange: [1, Math.min(lines.length, maxLines)], truncated: lines.length > maxLines, text: lines.slice(0, maxLines).join('\n') };
  }

  // ───────────────────────── events and sites ─────────────────────────
  const ctkEventCache = new Map(), ctkSiteCache = new Map();
  function ctkEvents(variant, fn, kind) {
    const key = variant + '|' + (fn || '') + '|' + kind;
    if (!ctkEventCache.has(key)) ctkEventCache.set(key, callBridge('ctkEvents', [variant, fn || '', kind]));
    return ctkEventCache.get(key);
  }
  function ctkSites(variant, fn) {
    const key = variant + '|' + fn;
    if (!ctkSiteCache.has(key)) ctkSiteCache.set(key, callBridge('ctkSites', [variant, fn]));
    return ctkSiteCache.get(key);
  }

  // ───────────────────────── docs ─────────────────────────
  function ctkDocs(h, what) {
    const variant = what === 'variant' ? h.name : h.variant, d = ctkDescribe(variant);
    const out = { title: (what === 'function' ? h.name + ' · ' : '') + 'ctk · ' + variant,
      summary: d.program + ' compiled whole by compiler-toolkit apps/js (bytecode of V8 ' + d.v8 + ') · tracks ign, tjs, mid and optional native · ' +
        d.compiled + ' of ' + d.functions + ' functions compiled' + (d.events.refused ? ', ' + d.events.refused + ' refused' : '') };
    if (what === 'function') {
      const f = ctkFunctions(h.variant).filter(x => x.name === h.name)[0];
      out.summary = (f.compiled ? 'compiled: ' + f.tracks.join(', ') : 'refused (fn.events("refused"))') + ' · ' + out.summary;
    }
    return out;
  }

  const CTK_DOMAIN = core.domain({
    name: 'ctk',
    tracks: ['ign', 'tjs', 'mid', 'native'],
    kinds: ['refused'],
    nodeUnit: 'ops',
    fields: {
      stage: ['variant', 'function'],
      node: ['ref', 'block', 'args'],
      event: { refused: ['reason'] },
    },
    runLocal: {},
    variant: name => new CtkVariant(name),
    describeVariant: v => { const d = ctkDescribe(v); return { variant: v, domain: 'ctk', program: d.program, functions: d.functions, compiled: d.compiled }; },
    tracksOf: () => ['ign', 'tjs', 'mid', 'native'],
    stages: ctkStages,
    snapshot: ctkSnapshot,
    text: ctkStageText,
    events: ctkEvents,
    sites: ctkSites,
    docs: { 'function': h => ctkDocs(h, 'function'), variant: h => ctkDocs(h, 'variant') },
  });

  // ───────────────────────── ctk.v1: shorthands ─────────────────────────
  const CTK_V1 = fragment('ctk.v1')
    .on('ctk.function', {
      refusals: fn => fn.events('refused'),
      // the ops of mid after its last pass: what the backends compile
      native: (fn, spec) => fn.stages('native').last().nodes(spec),
      final: (fn, spec) => fn.stages('mid').last().nodes(spec),
      describe: fn => copyRecord(ctkFunctions(fn.variant).filter(f => f.name === fn.name)[0]),
    })
    .on('ctk.variant', {
      describe: v => copyRecord(ctkDescribe(v.name)),
    })
    .doc({ title: 'ctk.v1', summary: 'shorthands of the ctk domain: each is one grammar expression or an eager listing',
      members: {
        refusals: { signature: 'refusals()', summary: 'why apps/js did not compile the function', core: 'events("refused")' },
        native: { signature: 'native(spec?)', summary: 'x64 direct calls by bytecode site with attrs.pc, caller, target, calls and inclusiveIr. Nested costs overlap.', core: 'stages("native").last().nodes(spec)' },
        final: { signature: 'final(spec?)', summary: 'the ops of mid after its last pass', core: 'stages("mid").last().nodes(spec)' },
        describe: { signature: 'describe()', summary: 'a function: key, apps/js id, compiled, tracks; a variant: program, producer, counts (eager)' },
      } });
  CTK_DOMAIN.fragments.push(CTK_V1);
