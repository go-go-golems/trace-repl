  // query/72: installed fragments, docs and their registry, completion, and the diagnostics every public object
  // answers through one Proxy factory (design-doc 02 §4.6–4.8). One scope with the other files here.

  // ───────────────────────── installed fragments ─────────────────────────
  // q.use(fragment) installs a fragment for the session; handle.use(fragment) returns a copy of one handle with it.
  // A domain's fragments are installed on that domain's handles when the session starts.
  const SESSION_FRAGMENTS = [];
  function domainFragments() { const out = []; DOMAINS.forEach(d => (d.fragments || []).forEach(f => out.push(f))); return out; }
  function allFragments(t) { return ((t && t._fragments) || []).concat(SESSION_FRAGMENTS, domainFragments()); }
  function targetMatches(m, noun, domain, kind) {
    return m.noun === noun && (m.domain === null || m.domain === domain) && (m.kind === null || m.kind === kind);
  }
  // The run-time fields fragments add to rows of one noun (and domain, and event kind).
  function rowFieldFns(info) {
    const out = {};
    SESSION_FRAGMENTS.concat(domainFragments()).forEach(f => f._fields.forEach(s => {
      if (targetMatches(s, info.noun, info.domain, info.kind)) Object.keys(s.fields).forEach(k => { out[k] = s.fields[k]; });
    }));
    return out;
  }
  // What a handle is, for fragments, docs and diagnostics: { noun, domain, label }.
  function handleKind(t) {
    if (isArchive(t)) return { noun: 'archive', domain: null, label: 'a' };
    if (t instanceof Run) return { noun: 'variant', domain: variantDomains()[t.name] || 'llvm', label: 'a.variant("' + t.name + '")' };
    if (t instanceof FunctionHandle) return { noun: 'function', domain: variantDomains()[t.variant] || 'llvm', label: functionLabel(t) };
    if (t instanceof SiteHandle) return { noun: 'site', domain: t._domainName, label: 'site(' + JSON.stringify(t.key) + ')' };
    if (typeof t._handleKind === 'function') return t._handleKind();
    if (t instanceof StagePick) return { noun: 'stage', domain: t._rows._src.dom.name, label: t._label };
    if (t instanceof StageRows) return { noun: 'stages', domain: t._src.dom.name, label: t._label };
    if (t instanceof Rows) return { noun: 'rows', domain: t._opts.info ? t._opts.info.domain : null, label: t._label };
    if (t instanceof Plan) return { noun: 'plan', domain: null, label: t._label };
    if (t instanceof Metric) return { noun: 'metric', domain: null, label: t._spec.label };
    if (t instanceof Param) return { noun: 'param', domain: null, label: 'q.param.' + t.kind + '("' + t.name + '")' };
    if (t instanceof Fragment) return { noun: 'fragment', domain: null, label: 'q.fragment("' + t.name + '")' };
    if (t instanceof NodeSelector) return { noun: 'selector', domain: null, label: t.describe() };
    if (t instanceof StageCursor) return { noun: 'cursor', domain: t._rows._src.dom.name, label: t._rows._label + '.cursor()' };
    if (t instanceof RowCursor) return { noun: 'cursor', domain: null, label: t._rows._label + '.cursor()' };
    for (let i = 0; i < NAMESPACES.length; i++) if (t === NAMESPACES[i][0]) return { noun: NAMESPACES[i][1], domain: null, label: NAMESPACES[i][1] };
    const proto = Object.getPrototypeOf(t);
    return { noun: proto && proto.constructor ? proto.constructor.name : 'object', domain: null, label: 'this object' };
  }
  function fragmentMembersFor(t, kind) {
    const out = {};
    allFragments(t).forEach(f => f._methods.forEach(m => {
      if (targetMatches(m, kind.noun, kind.domain, null)) Object.keys(m.members).forEach(k => { if (!out[k]) out[k] = { fragment: f, fn: m.members[k] }; });
    }));
    return out;
  }
  function fragmentMember(t, k) {
    const kind = handleKind(t);
    if (HANDLE_NOUNS.indexOf(kind.noun) < 0) return null;
    const m = fragmentMembersFor(t, kind)[k];
    if (!m) return null;
    const self = expose(t);
    return function () { return expose(m.fn.apply(null, [self].concat(Array.prototype.slice.call(arguments)))); };
  }
  // The members a fragment may not take: what the handles of that noun already have.
  function coreMemberNames(noun) {
    const protos = NOUN_PROTOS[noun] || [];
    const out = [];
    protos.forEach(p => {
      for (let o = p; o && o !== Object.prototype; o = Object.getPrototypeOf(o))
        Object.getOwnPropertyNames(o).forEach(k => { if (k !== 'constructor' && k[0] !== '_' && out.indexOf(k) < 0) out.push(k); });
    });
    return out;
  }
  function checkInstall(f, installed, where) {
    if (!(f instanceof Fragment)) throw QueryError('badArgument', where + ' takes a fragment, q.fragment(name).on(…) or .fields(…); got ' + describeValue(f));
    f._methods.forEach(m => Object.keys(m.members).forEach(k => {
      if (coreMemberNames(m.noun).indexOf(k) >= 0)
        throw QueryError('fragmentShadowsCore', 'fragment ' + f.name + ' defines ' + k + ' on ' + m.target + ', which every ' + m.noun + ' already has', { fix: 'rename the member, e.g. ' + k + '2' });
      installed.forEach(g => g._methods.forEach(n => {
        if (g !== f && n.noun === m.noun && (n.domain === null || m.domain === null || n.domain === m.domain) && Object.prototype.hasOwnProperty.call(n.members, k))
          throw QueryError('fragmentCollision', 'fragments ' + g.name + ' (on ' + n.target + ') and ' + f.name + ' (on ' + m.target + ') both define ' + k, { fix: 'rename one member, or use only one of the fragments' });
      }));
    }));
    f._fields.forEach(s => Object.keys(s.fields).forEach(k => {
      const core = NOUN_FIELDS[s.noun] || [];
      if (core.indexOf(k) >= 0) throw QueryError('fragmentShadowsCore', 'fragment ' + f.name + ' defines the field ' + k + ', which every ' + s.noun + ' has', { fix: 'rename the field' });
      installed.forEach(g => g._fields.forEach(n => {
        if (g !== f && n.noun === s.noun && (n.domain === null || s.domain === null || n.domain === s.domain) && Object.prototype.hasOwnProperty.call(n.fields, k))
          throw QueryError('fragmentCollision', 'fragments ' + g.name + ' and ' + f.name + ' both define the ' + s.noun + ' field ' + k, { fix: 'rename one field' });
      }));
    }));
  }
  function useFragment(f) {
    if (SESSION_FRAGMENTS.indexOf(f) >= 0) return { using: f.name };
    checkInstall(f, SESSION_FRAGMENTS.concat(domainFragments()), 'q.use');
    SESSION_FRAGMENTS.push(f);
    return { using: f.name, methods: f._methods.map(m => ({ on: m.target, members: Object.keys(m.members) })), fields: f._fields.map(s => ({ on: s.target, fields: Object.keys(s.fields) })) };
  }
  // handle.use(fragment): a copy of the handle with the fragment's methods (its fields need q.use: they belong to rows).
  function useOnHandle(f) {
    checkInstall(f, allFragments(this), 'use');
    return cloneWith(this, { _fragments: (this._fragments || []).concat([f]) });
  }
  // The archive is one object, not a class: its copies (a.use(f), a.doc(spec)) are marked as archives.
  function isArchive(t) { return t === archive || (t !== null && typeof t === 'object' && t._archiveCopy === true); }
  function cloneWith(obj, props) {
    if (isArchive(obj)) props = Object.assign({ _archiveCopy: true }, props);
    const c = Object.create(Object.getPrototypeOf(obj));
    Object.getOwnPropertyNames(obj).forEach(k => Object.defineProperty(c, k, Object.getOwnPropertyDescriptor(obj, k)));
    Object.keys(props).forEach(k => Object.defineProperty(c, k, { value: props[k], enumerable: false, writable: true, configurable: true }));
    return c;
  }

  // ───────────────────────── docs ─────────────────────────
  // x.doc(spec) and x.doc((x, env) => spec) return a documented copy; x.doc() reads the resolved entry. A computed doc
  // runs on every read with env = { bindings, result } (result only when a result's doc is read) and never throws.
  const DOC_FIELDS = ['title', 'summary', 'signature', 'unit', 'label', 'widget', 'hint', 'choices', 'members', 'highlights', 'see', 'examples', 'x'];
  const TONES = ['info', 'good', 'warn', 'error'];
  function checkDocSpec(spec) {
    if (typeof spec === 'function') return spec;
    if (!isPlainObject(spec)) throw QueryError('badArgument', 'doc(spec) takes an object of doc fields or a function (x, env) => spec', { fix: '.doc({ title: "…", summary: "…" })' });
    Object.keys(spec).forEach(k => { if (DOC_FIELDS.indexOf(k) < 0) throw unknownName('unknownDocField', 'doc field', k, DOC_FIELDS, 'put anything else under x: .doc({ x: { ' + k + ': … } })'); });
    return spec;
  }
  function docMethod(spec) {
    if (spec === undefined) return resolveDoc(this, {});
    return cloneWith(this, { _doc: checkDocSpec(spec) });
  }
  function resolveHighlights(hs) {
    if (!Array.isArray(hs)) return hs;
    return hs.map(h => {
      const s = h && h.site && typeof h.site === 'object' ? h.site : null;
      const tone = h && TONES.indexOf(h.tone) >= 0 ? h.tone : 'info';
      return { site: s ? { key: s.key || null, function: s.function || null, position: s.position === undefined ? null : s.position,
        line: s.line === undefined ? null : s.line, column: s.column === undefined ? null : s.column, text: s.text === undefined ? null : s.text } : null,
        tone, note: h && h.note !== undefined ? String(h.note) : null };
    });
  }
  // The entry of an object: its registry entry, what its domain says about it, the user's doc, and its members.
  function resolveDoc(obj, env) {
    const t = TARGET.get(obj) || obj, kind = handleKind(t);
    const out = { title: kind.label };
    const d = kind.domain ? DOMAINS.get(kind.domain) : null;
    if (d && d.docs && typeof d.docs[kind.noun] === 'function') {
      try { Object.assign(out, d.docs[kind.noun](expose(t))); } catch (err) { out.docError = err.message; }
    }
    if (t._doc) {
      let spec = t._doc;
      if (typeof spec === 'function') {
        try { spec = checkDocSpec(spec(expose(t), { bindings: env.bindings || {}, result: env.result || null })); }
        catch (err) { return Object.assign(out, { docError: err && err.message ? err.message : String(err) }); }
      }
      Object.assign(out, spec);
    }
    if (out.highlights) out.highlights = resolveHighlights(out.highlights);
    if (out.members === undefined && memberEntries(t).length) out.members = memberEntries(t);
    return out;
  }
  // Results carry the doc of the plan that made them: q.run(plan).doc() reads it with env.result set.
  function attachResultDoc(result, plan, options) {
    if (result === null || typeof result !== 'object' || Object.prototype.hasOwnProperty.call(result, 'doc')) return result;
    Object.defineProperty(result, 'doc', { enumerable: false, configurable: true,
      value: () => resolveDoc(plan, { bindings: (options && options.bindings) || {}, result }) });
    return result;
  }
  const runPlanCore = runPlan;
  function runDocumented(plan, options) {
    const r = runPlanCore.apply(null, arguments);
    return plan instanceof Plan ? attachResultDoc(r, plan, options) : r;
  }
  [Plan.prototype, Metric.prototype, Param.prototype, NodeSelector.prototype, FunctionHandle.prototype, Run.prototype, SiteHandle.prototype]
    .forEach(p => { p.doc = docMethod; });
  archive.doc = docMethod;
  [FunctionHandle.prototype, Run.prototype, SiteHandle.prototype, StagePick.prototype].forEach(p => { p.use = useOnHandle; });
  archive.use = useOnHandle;

  // ───────────────────────── the registry ─────────────────────────
  // Every core member: signature, summary and one example that runs on an LLVM capture after this prelude.
  const DOC_PRELUDE = 'const v = a.variant(a.variants({ domain: "llvm" })[0].variant), fn = v.function(v.functions()[0]), track = fn.tracks().stages[0], st = fn.stages(track).first();';
  const CORE_DOCS = {
    archive: {
      variants: ['variants({ domain }?)', 'every variant of the capture with its domain; { domain } keeps one domain\'s', 'a.variants({ domain: "llvm" })'],
      variant: ['variant(name)', 'one variant, as its domain\'s handle', 'a.variant(v.name)'],
      events: ['events(kind, spec?)', 'events of one kind in every variant that has it (events(track) are dumps, as before)', 'q.run(a.events("note").count())'],
      doc: ['doc(spec?)', 'the doc of the archive, or a documented copy', 'a.doc()'],
      use: ['use(fragment)', 'a copy of the archive handle with a fragment\'s methods', 'a.use(q.fragment("x.v1").on("archive", { count: h => h.variants().length })).count()'],
    },
    variant: {
      tracks: ['tracks()', 'the variant\'s tracks of stages and its event kinds', 'v.tracks()'],
      functions: ['functions()', 'the functions the variant\'s records name', 'v.functions()'],
      'function': ['function(name)', 'one function, as its domain\'s handle', 'v.function(fn.name)'],
      events: ['events(kind, spec?)', 'the variant\'s events of one kind', 'q.run(v.events("note").count())'],
      doc: ['doc(spec?)', 'the doc of the variant, or a documented copy', 'v.doc().title'],
      use: ['use(fragment)', 'a copy of the handle with a fragment\'s methods', 'v.use(q.fragment("x.v1").on("variant", { first: h => h.functions()[0] })).first()'],
    },
    'function': {
      tracks: ['tracks()', 'the function\'s tracks of stages and its event kinds', 'fn.tracks()'],
      stages: ['stages(track, options?)', 'the function\'s stages in one track, in order', 'q.run(fn.stages(track).count())'],
      events: ['events(kind, spec?)', 'the function\'s events of one kind (events(track) are dumps, as before)', 'q.run(fn.events("note").count())'],
      sites: ['sites(spec?)', 'the function\'s sites: source locations (LLVM), bytecode instructions (V8)', 'q.run(fn.sites().count())'],
      site: ['site(at)', 'one site, by offset or key (eager)', 'typeof fn.site'],
      doc: ['doc(spec?)', 'the doc of the function, or a documented copy', 'fn.doc().title'],
      use: ['use(fragment)', 'a copy of the handle with a fragment\'s methods', 'fn.use(q.fragment("x.v1").on("function", { last: h => h.stages(track).last() })).last()'],
    },
    stages: {
      at: ['at(name | ordinal | param)', 'one stage: the first with that name, or the one with that ordinal', 'q.run(fn.stages(track).at(st.run().name))'],
      first: ['first()', 'the first stage', 'q.run(fn.stages(track).first())'],
      last: ['last()', 'the last stage', 'q.run(fn.stages(track).last())'],
      names: ['names()', 'the distinct stage names, in order (eager)', 'fn.stages(track).names()'],
      measure: ['measure(metric)', 'one measurement per stage', 'q.run(fn.stages(track).measure(q.count(q.nodes())).count())'],
      cursor: ['cursor()', 'an eager cursor over the stages (direct mode)', 'fn.stages(track).cursor().length'],
    },
    stage: {
      nodes: ['nodes(spec?)', 'the nodes of this stage that match the spec', 'q.run(st.nodes().count())'],
      node: ['node(id)', 'one node by id', 'q.run(st.nodes().first())'],
      before: ['before', 'the previous stage of the track', 'q.run(fn.stages(track).last().before)'],
      text: ['text()', 'the stage\'s text', 'q.run(st.text()).kind'],
      doc: ['doc(spec?)', 'the doc of the plan, or a documented copy', 'st.doc().title'],
      use: ['use(fragment)', 'a copy of the stage with a fragment\'s methods', 'st.use(q.fragment("x.v1").on("stage", { n: s => s.nodes().count() })).n()'],
    },
    rows: {
      where: ['where(spec | row => bool, { dependsOn }?)', 'the rows that match a spec, or a run-time predicate', 'q.run(fn.stages(track).where({ changed: true }).count())'],
      select: ['select(field | path, … | row => object)', 'a projection: fields, dotted paths, or a run-time lambda', 'q.run(fn.stages(track).select("ordinal", "name"))'],
      limit: ['limit(n | param)', 'at most n rows', 'q.run(fn.stages(track).limit(2))'],
      join: ['join(rows, { on, as })', 'each row with the array of right rows whose key equals its own (nests)', 'q.run(fn.stages(track).join(fn.stages(track), { on: "name", as: "runs" }).count())'],
      count: ['count()', 'the number of rows', 'q.run(fn.stages(track).count())'],
      first: ['first()', 'the first row', 'q.run(fn.stages(track).first())'],
      last: ['last()', 'the last row', 'q.run(fn.stages(track).last())'],
      one: ['one()', 'the one row, or ambiguous', 'q.run(fn.stages(track).limit(1).one())'],
      list: ['list(options?)', 'the rows, evaluated now', 'fn.stages(track).limit(1).list().length'],
      cursor: ['cursor()', 'an eager cursor over the rows', 'fn.stages(track).cursor().index'],
      params: ['params()', 'the parameters of the plan, for controls', 'fn.stages(track).where({ name: q.param.text("stage", { default: "x" }) }).params()'],
      doc: ['doc(spec?)', 'the doc of the plan, or a documented copy', 'fn.stages(track).doc({ title: "stages" }).doc().title'],
    },
    measurements: {
      changes: ['changes()', 'the change between adjacent measured stages', 'q.run(fn.stages(track).measure(q.count(q.nodes())).changes().count())'],
    },
    q: {
      run: ['run(plan | { name: plan }, { bindings, maxRows }?)', 'evaluate a plan', 'q.run(fn.stages(track).count()).value'],
      nodes: ['nodes(spec?)', 'a node selector (a value) for q.count', 'q.nodes({ op: "phi" }).describe()'],
      count: ['count(selector)', 'a metric: how many nodes a selector matches in one stage', 'q.run(q.count(q.nodes()).at(st)).status'],
      metric: ['metric(name, g => number, { valueType }?)', 'a metric from a run-time lambda over one snapshot', 'q.run(q.metric("nodes", g => g.nodes().length).at(st)).status'],
      choose: ['choose(param, { value: plan, … })', 'run the plan a parameter chooses', 'q.run(q.choose(q.param.choice("which", ["all", "two"]), { all: fn.stages(track).count(), two: fn.stages(track).limit(2).count() }), { bindings: { which: "two" } }).value'],
      compare: ['compare(left, right)', 'compare two values, or two row lists by .matchOn(field)', 'q.run(q.compare(fn.stages(track), fn.stages(track)).matchOn("name").count())'],
      fragment: ['fragment(name)', 'a fragment: methods on handles (.on) and fields on rows (.fields)', 'q.fragment("x.v1").on("function", { m: h => h.tracks() }).toJSON().fragment'],
      use: ['use(fragment)', 'install a fragment for the session', 'q.use(q.fragment("doc.example.v1").fields("node", { opLength: n => n.op.length })).using'],
      complete: ['complete(x, prefix)', 'the members of x that start with prefix, each with its entry', 'q.complete(fn, "st")'],
      explain: ['explain(plan)', 'the plan\'s DAG: nodes, inputs, shared nodes, params', 'q.explain(fn.stages(track).count()).nodes.length'],
      bundle: ['bundle({ name: plan })', 'several plans evaluated together', 'q.run(q.bundle({ n: fn.stages(track).count() })).kind'],
      help: ['help(topic | x)', 'a help topic, or the entry of an object', 'typeof q.help(fn)'],
      docs: ['docs()', 'the doc registry: every core member\'s signature, summary and example', 'Object.keys(q.docs().nouns).length > 0'],
    },
    param: {
      'int': ['int(name, { min, max, default })', 'an integer parameter (slider)', 'q.param.int("n", { min: 1, max: 9, default: 3 }).default'],
      choice: ['choice(name, values, { default })', 'one of several values (select)', 'q.param.choice("t", ["a", "b"]).kind'],
      regex: ['regex(name, { default })', 'a regular expression, bound as a string', 'q.param.regex("ops", { default: "^phi$" }).kind'],
      text: ['text(name, { default })', 'any string', 'q.param.text("s", { default: "" }).kind'],
      bool: ['bool(name, { default })', 'true or false (checkbox)', 'q.param.bool("b", { default: true }).kind'],
    },
    session: {
      note: ['note(site | node, text, attrs?)', 'record a note at a site; notes are events of kind note', 'typeof q.session.note'],
      notes: ['notes(spec?)', 'every note of the session, as event rows', 'q.run(q.session.notes().count()).value'],
      pin: ['pin(result, note?)', 'keep a result in the session', 'typeof q.session.pin'],
      pins: ['pins()', 'the pinned results', 'q.session.pins().length >= 0'],
    },
    cursor: {
      next: ['next()', 'move to the next value (null at the end)', 'fn.stages(track).cursor().next() !== undefined'],
      prev: ['prev()', 'move to the previous value', 'fn.stages(track).cursor().prev()'],
      first: ['first()', 'move to the first value', 'fn.stages(track).cursor().first() !== undefined'],
      last: ['last()', 'move to the last value', 'fn.stages(track).cursor().last() !== undefined'],
      at: ['at(name | ordinal)', 'move to a stage', 'fn.stages(track).cursor().at(st.run().name) !== null'],
      seek: ['seek(value => bool)', 'move forward to the next value that matches', 'fn.stages(track).cursor().seek(s => s.changed === true) !== undefined'],
      nodes: ['nodes(spec?)', 'the current stage\'s nodes (an array)', 'Array.isArray(fn.stages(track).cursor().nodes())'],
      diff: ['diff(spec?)', 'node counts by op: this stage minus the previous one', 'typeof fn.stages(track).cursor().diff()'],
    },
    fragment: {
      on: ['on(target, { member: (handle, …args) => … })', 'methods on handles: archive, variant, function, stage, site, optionally <domain>.', 'q.fragment("x.v1").on("function", { m: h => 1 }).target'],
      fields: ['fields(target, { field: row => value })', 'run-time fields on rows: stage, node, site, event, optionally <domain>. and .<kind>', 'q.fragment("x.v1").fields("node", { f: n => 1 }).toJSON().fields.length'],
      doc: ['doc(spec?)', 'the fragment\'s doc; members: { name: text } documents each member', 'q.fragment("x.v1").doc({ summary: "x" }).doc().summary'],
    },
    metric: {
      at: ['at(stage | state)', 'the metric\'s value at one stage', 'q.run(q.count(q.nodes()).at(st)).kind'],
      doc: ['doc(spec?)', 'the doc of the metric, or a documented copy', 'q.count(q.nodes()).doc({ unit: "nodes" }).doc().unit'],
    },
  };
  // q.docs(): the registry itself, for UIs and for the test that runs every example after DOC_PRELUDE.
  function registry() {
    const out = { prelude: DOC_PRELUDE, nouns: {} };
    Object.keys(CORE_DOCS).forEach(n => { out.nouns[n] = {}; Object.keys(CORE_DOCS[n]).forEach(k => { out.nouns[n][k] = entry(n, k); }); });
    LEGACY_DOCS.forEach((nouns, d) => Object.keys(nouns).forEach(n => Object.keys(nouns[n]).forEach(k => {
      const key = d + '.' + n;
      (out.nouns[key] = out.nouns[key] || {})[k] = Object.assign({ name: k, legacy: true }, nouns[n][k]);
    })));
    return out;
  }
  function entry(noun, name) {
    const e = CORE_DOCS[noun] && CORE_DOCS[noun][name];
    return e ? { name, signature: e[0], summary: e[1], example: e[2] } : null;
  }
  function registryNouns(t, kind) {
    if (kind.noun === 'stages') return ['stages', 'rows'];
    if (kind.noun === 'rows') return t._kind === 'measurements' ? ['measurements', 'rows'] : ['rows'];
    if (kind.noun === 'stage') return ['stage'];
    if (kind.noun === 'plan') return [];
    return [kind.noun];
  }
  // A domain's legacy names (llvm.v1): members of its handle classes, documented with their grammar form.
  const LEGACY_DOCS = new Map();      // domain → { noun → { name → { signature, summary, grammar } } }
  function legacyEntries(domain, noun) { const d = LEGACY_DOCS.get(domain); return (d && d[noun]) || {}; }
  function memberEntries(t) {
    const kind = handleKind(t), out = [], seen = new Set();
    const add = e => { if (!seen.has(e.name)) { seen.add(e.name); out.push(e); } };
    registryNouns(t, kind).forEach(n => Object.keys(CORE_DOCS[n] || {}).forEach(k => add(Object.assign(entry(n, k), { from: 'core' }))));
    const legacy = legacyEntries(kind.domain, kind.noun);
    Object.keys(legacy).forEach(k => add(Object.assign({ name: k, from: kind.domain + '.v1', legacy: true }, legacy[k])));
    if (HANDLE_NOUNS.indexOf(kind.noun) >= 0) {
      const fm = fragmentMembersFor(t, kind);
      Object.keys(fm).forEach(k => {
        const f = fm[k].fragment, d = f._doc && typeof f._doc === 'object' && f._doc.members ? f._doc.members[k] : null;
        add({ name: k, from: f.name, signature: d && d.signature ? d.signature : k + '(…)', summary: typeof d === 'string' ? d : d && d.summary ? d.summary : null });
      });
    }
    return out;
  }
  function memberChoices(t, kind, name) {
    try {
      if (kind.noun === 'function' && name === 'stages') return t.tracks().stages;
      if ((kind.noun === 'function' || kind.noun === 'variant') && name === 'events') return t.tracks().events;
      if (kind.noun === 'archive' && name === 'variant') return allVariants();
    } catch (err) { return undefined; }
    return undefined;
  }
  // q.complete(x, prefix): no parser, an object and a prefix.
  function complete(x, prefix) {
    const t = TARGET.get(x) || x;
    if (t === null || typeof t !== 'object') throw QueryError('badArgument', 'q.complete(x, prefix) takes an object of the API; got ' + describeValue(t), { fix: 'q.complete(fn, "st")' });
    const p = prefix === undefined ? '' : String(prefix), kind = handleKind(t);
    return memberEntries(t).filter(e => e.name.lastIndexOf(p, 0) === 0).map(e => {
      const out = { insert: e.name === 'before' ? e.name : e.name + '(', signature: e.signature, summary: e.summary, from: e.from };
      if (e.legacy) { out.legacy = true; if (e.grammar) out.grammar = e.grammar; }
      const ch = memberChoices(t, kind, e.name);
      if (ch) out.choices = ch;
      return out;
    });
  }
  function helpOf(x) {
    const d = resolveDoc(x, {});
    const lines = [d.title + (d.summary ? ' — ' + d.summary : '')];
    (d.members || []).forEach(m => lines.push('  ' + (m.signature || m.name) + (m.summary ? '  ' + m.summary : '') + (m.legacy ? '  [' + m.from + '; in the grammar: ' + (m.grammar || '…') + ']' : m.from && m.from !== 'core' ? '  [' + m.from + ']' : '')));
    return lines.join('\n');
  }

  // ───────────────────────── diagnostics: one Proxy factory ─────────────────────────
  // Every public object (handles, plans, selectors, metrics, parameters, fragments, cursors, namespaces) reaches the
  // user through expose(). A known member is returned (methods run on the object itself, with their arguments
  // unwrapped and their results exposed); a fragment member is bound; anything else throws a QueryError whose fix is
  // the call to make instead (§4.8).
  const EXPOSED = new WeakMap(), TARGET = new WeakMap();
  const PROBES = new Set(['then', 'toJSON', 'inspect', 'asymmetricMatch', '$$typeof', 'nodeType', 'length']);
  const EXPOSABLE = [];        // classes; domains add their handle classes with exposable(C)
  const NAMESPACES = [];       // [object, name]
  const NOUN_PROTOS = {};      // noun → prototypes whose members a fragment may not shadow
  function exposable(C, noun) {
    EXPOSABLE.push(C);
    if (noun) (NOUN_PROTOS[noun] = NOUN_PROTOS[noun] || []).push(C.prototype);
  }
  function isExposable(v) {
    if (v === null || typeof v !== 'object' || TARGET.has(v)) return false;
    for (let i = 0; i < EXPOSABLE.length; i++) if (v instanceof EXPOSABLE[i]) return true;
    for (let i = 0; i < NAMESPACES.length; i++) if (v === NAMESPACES[i][0]) return true;
    return isArchive(v) || v === profilesApi;
  }
  function expose(v) {
    if (typeof Proxy !== 'function' || !isExposable(v)) return v;
    let p = EXPOSED.get(v);
    if (!p) { p = new Proxy(v, EXPOSE_TRAP); EXPOSED.set(v, p); TARGET.set(p, v); }
    return p;
  }
  // Arguments arrive as proxies; the library works on the objects themselves (identity matters for memos).
  function unwrap(v, depth) {
    if (v === null || typeof v !== 'object') return v;
    const t = TARGET.get(v);
    if (t) return t;
    const n = depth || 0;
    if (n > 4 || materializedInfo(v)) return v;
    if (Array.isArray(v)) {
      const out = v.map(x => unwrap(x, n + 1));
      return out.some((x, i) => x !== v[i]) ? out : v;
    }
    if (isPlainObject(v)) {
      let changed = false;
      const out = {};
      Object.keys(v).forEach(k => { out[k] = unwrap(v[k], n + 1); if (out[k] !== v[k]) changed = true; });
      return changed ? out : v;
    }
    return v;
  }
  function exposedMethod(t, fn) {
    return function () {
      const args = new Array(arguments.length);
      for (let i = 0; i < arguments.length; i++) args[i] = unwrap(arguments[i]);
      return expose(fn.apply(t, args));
    };
  }
  const EXPOSE_TRAP = {
    get(t, k) {
      if (typeof k === 'symbol') return t[k];
      if (k in t) {
        const v = t[k];
        return typeof v === 'function' && k !== 'constructor' ? exposedMethod(t, v) : expose(v);
      }
      if (PROBES.has(k)) return undefined;
      const m = fragmentMember(t, k);
      if (m) return m;
      throw memberError(t, k);
    },
  };
  // A member that another domain's fragment defines, with that fragment.
  function fragmentOwning(noun, k) {
    let found = null;
    DOMAINS.forEach(d => {
      if (found) return;
      const legacy = legacyEntries(d.name, noun);
      if (Object.prototype.hasOwnProperty.call(legacy, k)) found = { fragment: d.name + '.v1', domain: d.name, doc: legacy[k] };
      (d.fragments || []).forEach(f => f._methods.forEach(m => {
        if (!found && m.noun === noun && Object.prototype.hasOwnProperty.call(m.members, k)) {
          const md = f._doc && typeof f._doc === 'object' && f._doc.members ? f._doc.members[k] : null;
          found = { fragment: f.name, domain: m.domain || d.name, doc: md && typeof md === 'object' ? md : { summary: md } };
        }
      }));
    });
    return found;
  }
  function memberError(t, k) {
    const kind = handleKind(t);
    if (t instanceof StageRows && ['before', 'after'].indexOf(k) >= 0) return needStage(t, k);
    const other = HANDLE_NOUNS.indexOf(kind.noun) >= 0 ? fragmentOwning(kind.noun, k) : null;
    if (other && other.domain !== kind.domain) {
      const d = kind.domain ? DOMAINS.get(kind.domain) : null;
      const variant = kind.noun === 'variant' ? t.name : t.variant || null;
      const tracks = d && variant ? tracksOf(d, variant) : [];
      const has = d ? (tracks.length ? 'its tracks are ' + tracks.join(', ') + ' and ' : '') + 'its event kinds are ' + kindsOf(d).join(', ') : '';
      const fix = other.doc && other.doc.core ? 'the grammar form is ' + other.doc.core + '; here: ' + coreFix(kind, d, tracks, other.doc.core)
        : d ? kind.label + '.events("' + kindsOf(d)[0] + '")' + (tracks.length ? ' or ' + kind.label + '.stages("' + tracks[0] + '")' : '') : undefined;
      return QueryError('notInDomain', k + '() belongs to fragment ' + other.fragment + ', and ' + kind.label + ' is ' + (kind.domain ? 'a ' + kind.domain + ' ' : 'the ') + kind.noun + (has ? '; ' + has : ''), { fix });
    }
    const names = memberEntries(t).map(e => e.name);
    for (let o = t; o && o !== Object.prototype; o = Object.getPrototypeOf(o))
      Object.getOwnPropertyNames(o).forEach(n => { if (n[0] !== '_' && n !== 'constructor' && names.indexOf(n) < 0) names.push(n); });
    const s = closest(k, names);
    const sig = s ? (memberEntries(t).filter(e => e.name === s)[0] || { signature: s + '(…)' }).signature : null;
    return QueryError('unknownMethod', (kind.domain ? 'a ' + kind.domain + ' ' : 'a ') + kind.noun + ' has no member ' + k + (s ? '; did you mean ' + sig + '?' : ''),
      { fix: s ? kind.label + '.' + s + (s === 'before' ? '' : '(…)') : 'q.complete(x, "") lists the members', valid: names });
  }
  function coreFix(kind, d, tracks, coreExpr) {
    const m = /^(events|stages)\(/.exec(coreExpr);
    if (!m || !d) return kind.label + '.' + coreExpr;
    const first = m[1] === 'events' ? kindsOf(d)[0] : tracks[0];
    return kind.label + '.' + m[1] + '("' + first + '")';
  }
