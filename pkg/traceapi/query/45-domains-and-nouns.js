  // query/45: compiler domains and the four nouns — stages, nodes, sites, events — with q.nodes, q.count and q.metric
  // (TRACE-002 design-doc 02 §2, §4.1, §4.2). A domain registers its tracks, event kinds, fields and readers with
  // core.domain; every domain then has the same verbs. One scope with the other files here and every domain's.

  // ───────────────────────── specs: data that selects rows ─────────────────────────
  // A spec is an object of field matchers: a value (equal), a RegExp, an array (any of), a parameter (bound when the
  // plan runs) or a nested spec for an object field. For the field site, a number is the offset and a string the key.
  function isPlainObject(x) {
    if (x === null || typeof x !== 'object' || Array.isArray(x)) return false;
    const p = Object.getPrototypeOf(x);
    return p === Object.prototype || p === null;
  }
  function isSpec(x) { return isPlainObject(x) && !(x instanceof Plan); }
  function matcherLabel(m) {
    if (m instanceof RegExp) return String(m);
    if (m instanceof Param) return m.name;
    if (Array.isArray(m)) return '[' + m.map(matcherLabel).join(', ') + ']';
    if (isPlainObject(m)) return specLabel(m);
    return JSON.stringify(m);
  }
  function specLabel(spec) { return '{ ' + Object.keys(spec).map(k => k + ': ' + matcherLabel(spec[k])).join(', ') + ' }'; }
  // The parameters a spec names, at any depth.
  function specParams(spec, into) {
    const out = into || [];
    (function walk(m) {
      if (m instanceof Param) { if (out.indexOf(m) < 0) out.push(m); }
      else if (Array.isArray(m)) m.forEach(walk);
      else if (isPlainObject(m)) Object.keys(m).forEach(k => walk(m[k]));
    })(spec);
    return out;
  }
  // Binds a spec for one run: parameters take their values, and a regex parameter is compiled.
  function bindMatcher(m, ctx) {
    if (m instanceof Param) { const v = readParam(ctx, m); return m.kind === 'regex' ? new RegExp(v) : v; }
    if (Array.isArray(m)) return m.map(x => bindMatcher(x, ctx));
    if (isPlainObject(m)) { const o = {}; Object.keys(m).forEach(k => { o[k] = bindMatcher(m[k], ctx); }); return o; }
    return m;
  }
  // The spec with its parameters replaced by their bindings, as text: a cache key part.
  function boundSpecKey(spec, ctx) { return matcherLabel(bindMatcher(spec, ctx)); }
  function specMatch(actual, m, key) {
    if (m instanceof RegExp) {
      m.lastIndex = 0;
      return (typeof actual === 'string' || typeof actual === 'number') && m.test(String(actual));
    }
    if (Array.isArray(m)) return m.some(x => specMatch(actual, x, key));
    if (key === 'site' && (typeof m === 'number' || typeof m === 'string'))
      return !!actual && typeof actual === 'object' && (typeof m === 'number' ? actual.offset === m : actual.key === m);
    if (isPlainObject(m))
      return actual !== null && typeof actual === 'object' && Object.keys(m).every(k => specMatch(actual[k], m[k], k));
    return actual === m;
  }
  function matchRow(rec, bound, ctx, info, what) {
    const keys = Object.keys(bound);
    for (let i = 0; i < keys.length; i++) if (!specMatch(rowField(rec, keys[i], ctx, info, what), bound[keys[i]], keys[i])) return false;
    return true;
  }
  // An unknown field in a spec is an error when the plan is built, not when a row reaches it.
  function checkSpec(spec, info, what) {
    if (!isSpec(spec)) throw QueryError('badArgument', what + ' takes a spec (an object of field matchers)', { fix: '.' + what + '({ op: "phi" })' });
    if (!info || info.open) return spec;
    const known = info.fields.concat(Object.keys(rowFieldFns(info)));
    Object.keys(spec).forEach(k => { if (known.indexOf(k) < 0) throw unknownName('unknownField', info.noun + ' field', k, known); });
    return spec;
  }

  // ───────────────────────── fields and views of the nouns ─────────────────────────
  // Core fields every domain fills (null when it cannot); a domain adds its own (design-doc 02 §2.2).
  const NOUN_FIELDS = {
    stage: ['track', 'compile', 'ordinal', 'name', 'changed', 'measures', 'delta', 'ref'],
    node: ['id', 'op', 'label', 'inputs', 'site', 'attrs'],
    site: ['key', 'variant', 'function', 'offset', 'position', 'file', 'line', 'column', 'text'],
    event: ['kind', 'type', 'variant', 'function', 'site', 'time', 'ref'],
  };
  function nounInfo(noun, domainName, kind) {
    const d = domainName ? DOMAINS.get(domainName) : null;
    let extra = [];
    if (d && d.fields) {
      if (noun === 'event') extra = (d.fields.event && d.fields.event[kind]) || [];
      else extra = d.fields[noun] || [];
    }
    const fields = (NOUN_FIELDS[noun] || []).concat(extra.filter(f => (NOUN_FIELDS[noun] || []).indexOf(f) < 0));
    return { noun, domain: domainName || null, kind: kind || null, fields, open: noun === 'event' && kind === 'note' };
  }
  // dotted paths: "site.offset"; the head may be a fragment field (computed at most once per row per run).
  function rowField(rec, path, ctx, info, what) {
    const parts = String(path).split('.');
    let v = headField(rec, parts[0], ctx, info, what);
    for (let i = 1; i < parts.length; i++) {
      if (v === null || v === undefined) return null;
      if (typeof v !== 'object' || !(parts[i] in v))
        throw unknownName('unknownField', parts.slice(0, i).join('.') + ' field', parts[i], typeof v === 'object' ? Object.keys(v) : []);
      v = v[parts[i]];
    }
    return v;
  }
  function headField(rec, k, ctx, info, what) {
    if (k in rec) return rec[k];
    const f = info ? rowFieldFns(info)[k] : null;
    if (f) return computedField(rec, k, f, ctx, info);
    throw unknownName('unknownField', (info ? info.noun : what || 'row') + ' field', k, fieldNames(rec, info));
  }
  function fieldNames(rec, info) {
    const out = Object.keys(rec);
    if (info) Object.keys(rowFieldFns(info)).forEach(k => { if (out.indexOf(k) < 0) out.push(k); });
    return out;
  }
  function computedField(rec, k, fn, ctx, info) {
    const memo = ctx ? (ctx.fields || (ctx.fields = new WeakMap())) : null;
    let m = memo ? memo.get(rec) : null;
    if (m && m.has(k)) return m.get(k);
    const v = fn(nounView(rec, info, ctx));
    if (memo) { if (!m) { m = new Map(); memo.set(rec, m); } m.set(k, v); }
    return v;
  }
  // Plan methods that a value inside a run-time lambda does not have, with what to write instead (§4.1).
  const PLAN_ONLY = {
    stage: { nodes: '.where(s => s.measures.nodes > 60), or measure a metric: .measure(q.count(q.nodes({ … })))',
      node: 'pick the stage outside the lambda: stages.at(name).node(id)', text: 'stages.at(name).text() outside the lambda',
      before: 'compare the delta field: .where(s => s.delta["op:phi"] < 0)', measure: 'stages.measure(metric) outside the lambda' },
    node: { trace: 'stage.node(id).trace() outside the lambda' },
    event: { join: 'join outside the lambda: rows.join(other, { on, as })' },
    site: { events: 'fn.events(kind).where({ site: key }) outside the lambda' },
  };
  // The view a run-time lambda receives: reading a field that does not exist throws, fragment fields are computed,
  // and calling a plan method names the plan to build outside instead (valueInLambda).
  function nounView(rec, info, ctx) {
    if (typeof Proxy !== 'function') return rec;
    return new Proxy(rec, {
      set(t, k) { throw QueryError('readOnly', 'a ' + info.noun + ' is evidence and cannot be changed (field ' + String(k) + ')', { fix: 'build a new object in select(r => ({ … }))' }); },
      get(t, k) {
        if (typeof k === 'symbol' || k in t) return t[k];
        const f = rowFieldFns(info)[k];
        if (f) return computedField(t, k, f, ctx, info);
        if (k === 'toJSON' || k === 'then' || k === 'inspect') return undefined;
        const instead = PLAN_ONLY[info.noun] && PLAN_ONLY[info.noun][k];
        if (instead)
          throw QueryError('valueInLambda', 'inside a run-time lambda a ' + info.noun + ' is a value, without ' + k + '()', { fix: instead });
        throw unknownName('unknownField', info.noun + ' field', k, fieldNames(t, info));
      },
    });
  }
  // Rows hand out copies: a caller that edits a result row cannot change a later answer.
  function copyRecord(r) { return JSON.parse(JSON.stringify(r)); }

  // ───────────────────────── domains ─────────────────────────
  const DOMAINS = new Map();
  const DOMAIN_READERS = ['variant', 'tracksOf', 'stages', 'snapshot', 'events', 'sites'];
  // core.domain({ name, tracks, kinds, nodeUnit, fields, runLocal, docs, fragments, variant(name), tracksOf(variant),
  //   normalizeTrack?(variant, track), stages(handle, track, options), snapshot(stage, level, source), nodesOf?(snapshot),
  //   text?(stage, source), measure?(stages, metric), events(variant, fn, kind), sites(variant, fn), describeVariant?(v) })
  const core = {
    domain(spec) { return registerDomain(spec); },
    domains() { return Array.from(DOMAINS.keys()).sort(); },
  };
  function registerDomain(spec) {
    if (!spec || typeof spec !== 'object') throw QueryError('badArgument', 'core.domain(spec) takes an object');
    requireString(spec.name, 'core.domain name');
    if (DOMAINS.has(spec.name)) throw QueryError('badArgument', 'domain ' + spec.name + ' is registered twice');
    if (!Array.isArray(spec.tracks) || !Array.isArray(spec.kinds))
      throw QueryError('badArgument', 'domain ' + spec.name + ' needs tracks and kinds (arrays of names)');
    DOMAIN_READERS.forEach(h => { if (typeof spec[h] !== 'function') throw QueryError('badArgument', 'domain ' + spec.name + ' needs the reader ' + h + '()'); });
    // events(x) means dumps when x names a track and events at sites when x names a kind, so the two never overlap
    // in one domain, or between domains (a.events(x) asks every domain).
    const tracks = new Set(), kinds = new Set(['note']);
    DOMAINS.forEach(d => { d.tracks.forEach(t => tracks.add(t)); d.kinds.forEach(k => kinds.add(k)); });
    spec.tracks.forEach(t => { if (kinds.has(t) || spec.kinds.indexOf(t) >= 0) throw QueryError('badArgument', 'domain ' + spec.name + ': track ' + t + ' is also an event kind'); });
    spec.kinds.forEach(k => { if (tracks.has(k) || k === 'note') throw QueryError('badArgument', 'domain ' + spec.name + ': event kind ' + k + ' is also a track, or the core kind note'); });
    const d = Object.assign({ fields: {}, runLocal: {}, nodeUnit: 'nodes', docs: {}, fragments: [],
      nodesOf: snap => snap.nodes || [], text: null, measure: null, describeVariant: null, normalizeTrack: null }, spec);
    DOMAINS.set(d.name, d);
    return d;
  }
  function domainNamed(name) {
    const d = DOMAINS.get(name);
    if (!d) throw unknownName('unknownDomain', 'domain', name, Array.from(DOMAINS.keys()));
    return d;
  }
  // The compiler of every variant (VariantManifest.Compiler; "llvm" for the ticket layout), from the host.
  let variantDomainMap = null;
  function variantDomains() {
    if (!variantDomainMap) {
      const m = hasBridge('domains') ? callBridge('domains', []) : null;
      if (m && typeof m === 'object') variantDomainMap = m;
      else { variantDomainMap = {}; index().variants.forEach(v => { variantDomainMap[v] = 'llvm'; }); }
    }
    return variantDomainMap;
  }
  function allVariants() { return Object.keys(variantDomains()).sort(); }
  function domainOfVariant(variant) {
    const name = variantDomains()[variant];
    if (name === undefined) throw unknownName('unknownVariant', 'variant', variant, allVariants());
    return domainNamed(name);
  }
  function tracksOf(d, variant) { return d.tracksOf(variant); }
  function kindsOf(d) { return d.kinds.concat(['note']); }
  function isKind(d, what) { return typeof what === 'string' && kindsOf(d).indexOf(what) >= 0; }
  function requireTrack(d, variant, track) {
    requireString(track, 'stages(track)', 'fn.stages("' + (tracksOf(d, variant)[0] || 'middle') + '")');
    if (d.normalizeTrack) return d.normalizeTrack(variant, track);
    const valid = tracksOf(d, variant);
    if (valid.indexOf(track) < 0) throw unknownName('unknownTrack', 'track', track, valid);
    return track;
  }

  // ───────────────────────── stages ─────────────────────────
  // A domain's stages(handle, track, options) returns new StageRows(source, label). The source is
  // { dom, variant, fn, track, compile, label, list(ctx) → every stage record of the track, in order }.
  function stageKey(st) { return st.track + '|' + (st.compile === null || st.compile === undefined ? '' : st.compile) + '|' + st.ordinal; }
  function stageList(src, ctx) {
    if (!ctx.aux.has(src)) ctx.aux.set(src, src.list(ctx));
    return ctx.aux.get(src);
  }
  class StageRows extends Rows {
    constructor(src, label, each, base) {
      super('stages', label, each || ((ctx, visit) => {
        const l = stageList(src, ctx);
        for (let i = 0; i < l.length; i++) if (visit(l[i])) return;
      }), { unit: 'stages', what: 'stage', info: nounInfo('stage', src.dom.name), plain: copyRecord, variants: [src.variant] });
      this._src = src; this._base = base || this;
    }
    _derive(kind, label, each, extra) {
      const r = new StageRows(this._src, label, each, this._base);
      Object.assign(r._opts, extra || {}, { parent: this });
      return r;
    }
    at(which) {
      if (!(which instanceof Param) && typeof which !== 'string' && !(typeof which === 'number' && which % 1 === 0))
        throw QueryError('badArgument', 'at(stage) takes a stage name, an ordinal or a parameter; got ' + describeValue(which), { fix: '.at("SROAPass") or .at(6)' });
      return new StagePick(this, 'at', which);
    }
    first() { return new StagePick(this, 'first'); }
    last() { return new StagePick(this, 'last'); }
    one() { return new StagePick(this, 'one'); }
    // The distinct stage names of the track, in order (eager: choices for a parameter).
    names() {
      const out = [];
      this._collect(newContext()).forEach(st => { if (out.indexOf(st.name) < 0) out.push(st.name); });
      return out;
    }
    measure(metric) {
      if (!(metric instanceof Metric))
        throw QueryError('badArgument', 'measure(metric) takes a metric such as q.count(q.nodes({ op: "phi" })); got ' + describeValue(metric));
      return this._src.dom.measure ? this._src.dom.measure(this, metric) : new StageMeasureRows(this, metric);
    }
    nodes() { throw needStage(this, 'nodes'); }
    node() { throw needStage(this, 'node'); }
    text() { throw needStage(this, 'text'); }
  }
  function needStage(rows, what) {
    return QueryError('needStage', what + '() selects inside one stage; ' + rows._label + ' is a list of stages',
      { fix: '.at("<stage>").' + what + '(…), .last().' + what + '(…), or .measure(q.count(q.nodes({ … })))' });
  }
  // One stage of a track: at(name | ordinal | param), first(), last(), or before (the previous stage of the track).
  class StagePick extends Plan {
    constructor(rows, mode, at) {
      const label = mode === 'at' ? rows._label + '.at(' + (at instanceof Param ? at.name : JSON.stringify(at)) + ')'
        : mode === 'before' ? at._label + '.before' : mode === 'key' ? rows._label + '.at(' + JSON.stringify(at) + ')' : rows._label + '.' + mode + '()';
      super('stage', label);
      this._rows = rows; this._mode = mode; this._at = at;
    }
    _inputs() { return this._mode === 'before' ? [this._at] : [this._rows]; }
    _paramRefs() { return this._at instanceof Param ? [this._at] : []; }
    // The stage record, or null when the pick finds none.
    _record(ctx) {
      if (this._mode === 'before') {
        const cur = this._at._record(ctx);
        if (!cur) return null;
        const base = stageList(this._rows._src, ctx), k = stageKey(cur);
        for (let i = 0; i < base.length; i++) if (stageKey(base[i]) === k) return i > 0 ? base[i - 1] : null;
        return null;
      }
      if (this._mode === 'key') {
        const base = stageList(this._rows._src, ctx);
        for (let i = 0; i < base.length; i++) if (stageKey(base[i]) === this._at) return base[i];
        return null;
      }
      const all = this._rows._collect(ctx);
      if (this._mode === 'first') return all[0] || null;
      if (this._mode === 'last') return all[all.length - 1] || null;
      if (this._mode === 'one') {
        if (all.length > 1) throw QueryError('ambiguous', this._label + ' matched ' + all.length + ' stages', { fix: 'choose one with .at(name) or .first()' });
        return all[0] || null;
      }
      const which = this._at instanceof Param ? readParam(ctx, this._at) : this._at;
      const found = all.filter(st => (typeof which === 'number' ? st.ordinal === which : st.name === which));
      if (!found.length) {
        const names = [];
        all.forEach(st => { if (names.indexOf(st.name) < 0) names.push(st.name); });
        if (typeof which === 'number') throw QueryError('unknownStage', 'no stage with ordinal ' + which + ' in ' + this._rows._label, { valid: all.map(st => st.ordinal) });
        throw unknownName('unknownStage', 'stage', which, names);
      }
      return found[0];       // a name that repeats picks its first stage; .where({ name }) lists them all
    }
    _required(ctx) {
      const st = this._record(ctx);
      if (!st) throw Unavailable('none', this._mode === 'before' ? 'noEarlierStage' : 'noStage', this._label + ' found no stage');
      return st;
    }
    _eval(ctx) {
      const st = this._record(ctx);
      return st ? copyRecord(st) : { kind: 'stage', status: 'none', of: this._label };
    }
    get before() { return new StagePick(this._rows._base, 'before', this); }
    nodes(spec) {
      if (spec !== undefined) checkSpec(spec, nounInfo('node', this._rows._src.dom.name), 'nodes');
      return new NodeRows(this, spec || null);
    }
    node(id) {
      if (id === undefined) throw QueryError('badArgument', 'node(id) needs a node id', { fix: '.node(77)' });
      return new NodeRows(this, null, id).one();
    }
    text(options) {
      const self = this, src = this._rows._src;
      return new FnPlan('text', this._label + '.text()', ctx => {
        if (!src.dom.text) throw Unavailable('unsupported', 'noStageText', 'the ' + src.dom.name + ' domain has no text for its stages');
        return src.dom.text(self._required(ctx), src, options || {});
      });
    }
  }
  // The snapshot of one stage: a domain's parsed contents of that stage, with status available | absent |
  // unavailable | unsupported. Domains cache their snapshots (cacheSnapshot).
  function snapshotOf(src, st, level) { return src.dom.snapshot(st, level || 'ir', src); }
  function nodesOfSnapshot(dom, snap) { return dom.nodesOf(snap); }
  class NodeRows extends Rows {
    constructor(pick, spec, id) {
      const dom = pick._rows._src.dom, info = nounInfo('node', dom.name);
      const label = pick._label + (id !== undefined ? '.node(' + JSON.stringify(id) + ')' : '.nodes(' + (spec ? specLabel(spec) : '') + ')');
      super('nodes', label, (ctx, visit) => {
        const st = pick._required(ctx), snap = snapshotOf(pick._rows._src, st, 'ir');
        if (snap.status !== 'available') throw Unavailable(snap.status, snap.reason, snap.why || snap.reason, { stage: st.name });
        const bound = spec ? bindMatcher(spec, ctx) : null, nodes = nodesOfSnapshot(dom, snap);
        for (let i = 0; i < nodes.length; i++) {
          if (id !== undefined && String(nodes[i].id) !== String(id)) continue;
          if (bound && !matchRow(nodes[i], bound, ctx, info)) continue;
          if (visit(nodes[i])) return;
        }
      }, { unit: dom.nodeUnit, what: 'node', info, plain: copyRecord, variants: [pick._rows._src.variant] });
      this._stagePick = pick; this._spec = spec;      // not _pick: Rows._pick(mode) builds first()/last()
    }
    _inputs() { return [this._stagePick]; }
    _paramRefs() { return this._spec ? specParams(this._spec) : []; }
  }

  // ───────────────────────── measuring stages (domains without their own measure) ─────────────────────────
  class StageMeasureRows extends Rows {
    constructor(stages, metric) {
      const src = stages._src;
      super('measurements', stages._label + '.measure(' + metric._spec.label + ')',
        (ctx, visit) => stages._each(ctx, st => visit(measureStage(src, st, metric, ctx))),
        { unit: metricUnit(metric, src.dom.name), what: 'measurement' });
      this._stages = stages; this._metric = metric;
    }
    _inputs() { return [this._stages]; }
    _paramRefs() { return this._metric._spec.params || []; }
    changes() { return new StageChangeRows(this); }
  }
  function measureStage(src, st, metric, ctx) {
    const snap = snapshotOf(src, st, metric._spec.level);
    const v = snap.status === 'available' ? computeMetric(metric, snap, ctx) : { status: snap.status, value: null, reason: snap.reason };
    return { track: st.track, compile: st.compile === undefined ? null : st.compile, stage: st.name, ordinal: st.ordinal,
      status: v.status, value: v.value === undefined ? null : v.value, reason: v.reason || null, coverage: snap.coverage || null,
      unit: metricUnit(metric, src.dom.name), ref: st.ref || null };
  }
  // A change is known between stages that are adjacent in the whole track; rows a where() separated are a gap.
  class StageChangeRows extends Rows {
    constructor(measure) {
      const src = measure._stages._src, valueType = measure._metric._spec.valueType;
      super('changes', measure._label + '.changes()', (ctx, visit) => {
        const pos = new Map();
        stageList(src, ctx).forEach((st, i) => pos.set(stageKey(st), i));
        let prev = null;
        measure._each(ctx, row => {
          const c = stageChange(prev, row, pos, valueType, stageList(src, ctx));
          prev = row;
          return visit(c);
        });
      }, { unit: metricUnit(measure._metric, src.dom.name), what: 'change' });
      this._measure = measure;
    }
    _inputs() { return [this._measure]; }
  }
  function stageChange(prev, cur, pos, valueType, base) {
    const out = { track: cur.track, compile: cur.compile, stage: cur.stage, ordinal: cur.ordinal,
      from: prev ? prev.ordinal : null, fromStage: prev ? prev.stage : null, before: prev ? prev.value : null, after: cur.value,
      delta: null, changed: null, transition: null, status: null, reason: null, skipped: null, endpointDelta: null, unit: cur.unit, ref: cur.ref };
    if (cur.status !== 'available') { out.status = cur.status; out.reason = cur.reason || cur.status; return out; }
    if (!prev) { out.status = 'first'; out.reason = 'no earlier row in this selection'; return out; }
    if (prev.status !== 'available') { out.status = 'unknown'; out.reason = 'previous row ' + prev.stage + ' is ' + prev.status + ' (' + prev.reason + ')'; out.before = null; return out; }
    const pp = pos.get(stageKey({ track: prev.track, compile: prev.compile, ordinal: prev.ordinal }));
    const cp = pos.get(stageKey({ track: cur.track, compile: cur.compile, ordinal: cur.ordinal }));
    if (pp === undefined || cp === undefined || cp - pp !== 1) {
      out.status = 'gap';
      out.skipped = pp !== undefined && cp !== undefined ? base.slice(pp + 1, cp).map(st => st.name) : null;
      out.reason = 'the rows are not adjacent stages of the track; the stages between them may have changed the value';
      if (valueType === 'count') out.endpointDelta = cur.value - prev.value;
      return out;
    }
    out.status = 'known';
    if (valueType === 'count') { out.delta = cur.value - prev.value; out.changed = out.delta !== 0; }
    else { out.changed = JSON.stringify(prev.value) !== JSON.stringify(cur.value); if (valueType === 'boolean') out.transition = prev.value + '→' + cur.value; }
    return out;
  }
  // metric.at(stage): one value at one picked stage.
  class MetricAtStage extends Plan {
    constructor(metric, pick) {
      super('measurement', metric._spec.label + '.at(' + pick._label + ')');
      this._metric = metric; this._pick = pick;
    }
    _inputs() { return [this._pick]; }
    _paramRefs() { return this._metric._spec.params || []; }
    _eval(ctx) {
      const m = this._metric._spec, src = this._pick._rows._src, st = this._pick._required(ctx);
      const snap = snapshotOf(src, st, m.level);
      const out = { kind: 'measurement', metric: m.label, definition: m.key, unit: metricUnit(this._metric, src.dom.name), valueType: m.valueType,
        stage: { track: st.track, compile: st.compile === undefined ? null : st.compile, ordinal: st.ordinal, name: st.name, ref: st.ref || null } };
      if (snap.status !== 'available') return Object.assign(out, { status: snap.status, value: null, reason: snap.reason, why: snap.why || null });
      return Object.assign(out, computeMetric(this._metric, snap, ctx));
    }
  }
  const metricAtState = Metric.prototype.at;
  Metric.prototype.at = function (state) {
    if (state instanceof StagePick) return new MetricAtStage(this, state);
    return metricAtState.call(this, state);
  };

  // ───────────────────────── q.nodes, q.count, q.metric ─────────────────────────
  // A node selector is a value (a spec); q.count turns it into a metric that any domain's snapshots answer.
  class NodeSelector {
    constructor(spec) { this._spec = spec; }
    describe() { return 'q.nodes(' + specLabel(this._spec) + ')'; }
    toJSON() { return { nodes: specLabel(this._spec), use: 'q.count(selector), stage.nodes(spec)' }; }
  }
  function nodesSelector(spec) {
    if (spec !== undefined && !isSpec(spec)) throw QueryError('badArgument', 'q.nodes(spec) takes a spec such as { op: "phi" }', { fix: 'q.nodes({ op: /^Float64/ })' });
    return new NodeSelector(spec || {});
  }
  function graphNodes(snap) { return nodesOfSnapshot(domainNamed(snap.domain || 'llvm'), snap); }
  function countMetric(selector) {
    if (!(selector instanceof NodeSelector))
      throw QueryError('badArgument', 'q.count(selector) counts the nodes a q.nodes(spec) selects; got ' + describeValue(selector), { fix: 'q.count(q.nodes({ op: "alloca" }))' });
    const spec = selector._spec, params = specParams(spec), label = 'q.count(' + selector.describe() + ')';
    return new Metric({ key: 'nodes(' + specLabel(spec) + ').count', label, unit: null, valueType: 'count', level: 'ir', fn: null, params,
      keyAt: params.length ? ctx => 'nodes(' + boundSpecKey(spec, ctx) + ').count' : null,
      compute: (snap, ctx) => {
        const bound = bindMatcher(spec, ctx), info = nounInfo('node', snap.domain || 'llvm');
        let n = 0;
        graphNodes(snap).forEach(node => { if (matchRow(node, bound, ctx, info)) n++; });
        return { status: 'available', value: n };
      } });
  }
  // q.metric(name, g => number): a run-time lambda over one snapshot. g.nodes(spec) is an array of node views.
  let lambdaMetrics = 0;
  function lambdaMetric(name, fn, options) {
    requireString(name, 'q.metric(name, fn)', 'q.metric("calls", g => g.nodes({ op: "call" }).length)');
    if (typeof fn !== 'function') throw QueryError('badArgument', 'q.metric(name, fn) needs a function of a snapshot', { fix: 'q.metric("' + name + '", g => g.nodes({ op: "call" }).length)' });
    const valueType = (options && options.valueType) || 'count';
    if (['count', 'boolean'].indexOf(valueType) < 0) throw unknownName('badArgument', 'q.metric valueType', valueType, ['count', 'boolean']);
    lambdaMetrics++;
    return new Metric({ key: 'metric(' + JSON.stringify(name) + ')#' + lambdaMetrics, label: 'q.metric(' + JSON.stringify(name) + ')', unit: (options && options.unit) || null,
      valueType, level: 'ir', fn: null, cache: false, params: [],
      compute: (snap, ctx) => {
        const v = fn(snapshotView(snap, ctx));
        if (valueType === 'count' ? typeof v !== 'number' : typeof v !== 'boolean')
          throw QueryError('typeError', 'q.metric("' + name + '") returned ' + describeValue(v) + '; it must return a ' + (valueType === 'count' ? 'number' : 'boolean'));
        return { status: 'available', value: v };
      } });
  }
  function snapshotView(snap, ctx) {
    const dom = domainNamed(snap.domain || 'llvm'), info = nounInfo('node', dom.name);
    const views = () => graphNodes(snap).map(n => nounView(n, info, ctx));
    return {
      stage: snap.stage ? copyRecord(snap.stage) : null,
      nodes(spec) {
        if (spec === undefined) return views();
        checkSpec(spec, info, 'nodes');
        const bound = bindMatcher(spec, ctx);
        return graphNodes(snap).filter(n => matchRow(n, bound, ctx, info)).map(n => nounView(n, info, ctx));
      },
      node(id) { const n = graphNodes(snap).filter(x => String(x.id) === String(id))[0]; return n ? nounView(n, info, ctx) : null; },
      text() { return typeof snap.functionText === 'string' ? snap.functionText : typeof snap.text === 'string' ? snap.text : null; },
    };
  }

  // ───────────────────────── events at sites, and sites ─────────────────────────
  // scope = { variants: [names], fn: function key or null, site: site key or null }
  function eventInfoOf(variants, kind) {
    const ds = [];
    variants.forEach(v => { const d = domainOfVariant(v); if (ds.indexOf(d.name) < 0 && isKind(d, kind)) ds.push(d.name); });
    if (ds.length === 1) return nounInfo('event', ds[0], kind);
    const info = nounInfo('event', null, kind);
    ds.forEach(d => nounInfo('event', d, kind).fields.forEach(f => { if (info.fields.indexOf(f) < 0) info.fields.push(f); }));
    return info;
  }
  class EventRows extends Rows {
    constructor(scope, kind, spec, label) {
      const info = eventInfoOf(scope.variants, kind);
      if (spec) checkSpec(spec, info, 'events');
      super('events', label + (spec ? '.where(' + specLabel(spec) + ')' : ''), (ctx, visit) => {
        const bound = spec ? bindMatcher(spec, ctx) : null;
        const lists = [];
        let firstMissing = null;
        if (kind === 'note' && scope.all) lists.push(NOTES.slice());
        else scope.variants.forEach(v => {
          const d = domainOfVariant(v);
          if (!isKind(d, kind)) return;
          try { lists.push(kind === 'note' ? notesOf(v, scope.fn) : d.events(v, scope.fn, kind, ctx)); }
          catch (err) { if (!isUnavailable(err)) throw err; if (!firstMissing) firstMissing = err; }
        });
        if (!lists.length && firstMissing) throw firstMissing;
        for (let i = 0; i < lists.length; i++)
          for (let j = 0; j < lists[i].length; j++) {
            const e = lists[i][j];
            if (scope.site && !(e.site && e.site.key === scope.site)) continue;
            if (bound && !matchRow(e, bound, ctx, info)) continue;
            if (visit(e)) return;
          }
      }, { unit: 'events', what: 'event', info, plain: copyRecord, variants: scope.variants });
      this._scope = scope; this._eventKind = kind; this._spec = spec;
    }
    _paramRefs() { return this._spec ? specParams(this._spec) : []; }
  }
  function eventRows(scope, kind, spec, label) {
    if (spec !== undefined && spec !== null && !isSpec(spec)) throw QueryError('badArgument', 'events(kind, spec) takes a spec as its second argument', { fix: '.events("' + kind + '", { type: "missed" })' });
    return new EventRows(scope, kind, spec || null, label);
  }
  class SiteRows extends Rows {
    constructor(h, spec) {
      const d = domainOfVariant(h.variant), info = nounInfo('site', d.name);
      if (spec) checkSpec(spec, info, 'sites');
      super('sites', functionLabel(h) + '.sites(' + (spec ? specLabel(spec) : '') + ')', (ctx, visit) => {
        const bound = spec ? bindMatcher(spec, ctx) : null, sites = d.sites(h.variant, h.name, ctx);
        for (let i = 0; i < sites.length; i++) {
          if (bound && !matchRow(sites[i], bound, ctx, info)) continue;
          if (visit(sites[i])) return;
        }
      }, { unit: 'sites', what: 'site', info, plain: copyRecord, variants: [h.variant] });
      this._spec = spec;
    }
    _paramRefs() { return this._spec ? specParams(this._spec) : []; }
  }
  // An eager site: its fields, and the members a site handle has (events at it, docs, fragments).
  class SiteHandle {
    constructor(value, domainName) {
      Object.assign(this, value);
      Object.defineProperty(this, '_domainName', { value: domainName, enumerable: false });
    }
    value() { const out = {}; Object.keys(this).forEach(k => { out[k] = this[k]; }); return copyRecord(out); }
    events(kind, spec) {
      const d = domainNamed(this._domainName);
      if (!isKind(d, kind)) throw unknownName('unknownKind', 'event kind', kind, kindsOf(d));
      return eventRows({ variants: [this.variant], fn: this.function, site: this.key }, kind, spec, 'site(' + JSON.stringify(this.key) + ').events("' + kind + '")');
    }
    toJSON() { return this.value(); }
  }

  // ───────────────────────── the core members of handles ─────────────────────────
  function functionLabel(h) { return 'a.variant("' + h.variant + '").function("' + h.name + '")'; }
  // Installed on every domain's function handle class: { variant, name } where name is the function key.
  function installFunctionCore(proto) {
    const legacyEvents = Object.prototype.hasOwnProperty.call(proto, 'events') ? proto.events : null;
    proto.tracks = function () {
      const d = domainOfVariant(this.variant);
      return { stages: tracksOf(d, this.variant), events: kindsOf(d) };
    };
    proto.stages = function (track, options) {
      const d = domainOfVariant(this.variant);
      if (options !== undefined && !isPlainObject(options)) throw QueryError('badArgument', 'stages(track, options) takes an options object', { fix: 'fn.stages("' + (tracksOf(d, this.variant)[0] || 'middle') + '")' });
      return d.stages(this, requireTrack(d, this.variant, track), options || {});
    };
    // events(kind, spec) selects events at sites; events(track), as before the grammar, the dumps of a track.
    proto.events = function (what, spec) {
      const d = domainOfVariant(this.variant);
      if (isKind(d, what)) return eventRows({ variants: [this.variant], fn: this.name, site: null }, what, spec, functionLabel(this) + '.events("' + what + '")');
      if (legacyEvents) return legacyEvents.call(this, what);
      throw unknownName('unknownKind', 'event kind of a ' + d.name + ' function', what, kindsOf(d), functionLabel(this) + '.events("' + d.kinds[0] + '")');
    };
    proto.sites = function (spec) { return new SiteRows(this, spec || null); };
    proto.site = function (at) {
      const d = domainOfVariant(this.variant);
      if (typeof at !== 'number' && typeof at !== 'string') throw QueryError('badArgument', 'site(at) takes a bytecode offset (number) or a site key (string)', { fix: functionLabel(this) + '.site(0)' });
      let sites;
      try { sites = d.sites(this.variant, this.name, newContext()); }
      catch (err) { if (isUnavailable(err)) throw QueryError(err.unavailable.status, err.unavailable.why, { reason: err.unavailable.reason }); throw err; }
      const s = sites.filter(x => (typeof at === 'number' ? x.offset === at : x.key === at))[0];
      if (!s) throw unknownName('unknownSite', 'site of ' + this.name, at, sites.map(x => (typeof at === 'number' ? x.offset : x.key)).filter(x => x !== null).slice(0, 40));
      return new SiteHandle(copyRecord(s), d.name);
    };
  }
  installFunctionCore(FunctionHandle.prototype);
  function installVariantCore(proto) {
    const legacyEvents = Object.prototype.hasOwnProperty.call(proto, 'events') ? proto.events : null;
    proto.tracks = function () {
      const d = domainOfVariant(this.name);
      return { stages: tracksOf(d, this.name), events: kindsOf(d) };
    };
    proto.events = function (what, spec) {
      const d = domainOfVariant(this.name);
      if (isKind(d, what)) return eventRows({ variants: [this.name], fn: null, site: null }, what, spec, 'a.variant("' + this.name + '").events("' + what + '")');
      if (legacyEvents) return legacyEvents.call(this, what);
      throw unknownName('unknownKind', 'event kind of a ' + d.name + ' variant', what, kindsOf(d));
    };
  }
  installVariantCore(Run.prototype);
  // The archive: variants of every domain, a variant by name (its domain's handle), events of one kind everywhere.
  const legacyArchiveEvents = archive.events;
  archive.variants = function (filter) {
    if (filter !== undefined && !isPlainObject(filter)) throw QueryError('badArgument', 'variants(filter) takes { domain }', { fix: 'a.variants({ domain: "llvm" })' });
    Object.keys(filter || {}).forEach(k => { if (k !== 'domain') throw unknownName('unknownOption', 'variants filter', k, ['domain']); });
    return allVariants().filter(v => !filter || !filter.domain || variantDomains()[v] === filter.domain).map(v => {
      const d = domainOfVariant(v);
      return d.describeVariant ? d.describeVariant(v) : { variant: v, domain: d.name };
    });
  };
  archive.variant = function (name) {
    if (name === undefined) throw QueryError('badArgument', 'variant(name) needs a name; variants: ' + allVariants().join(', '), { fix: 'a.variant("' + allVariants()[0] + '")' });
    if (name instanceof Param) throw QueryError('badArgument', 'a.variant(param) is refused: handles are eager, so a parameter cannot choose one',
      { fix: 'build one plan per variant and choose with q.choose(param, { name: plan, … })' });
    return domainOfVariant(name).variant(name);
  };
  archive.events = function (what, spec) {
    if (typeof what === 'string') {
      const withKind = allVariants().filter(v => isKind(domainOfVariant(v), what));
      if (withKind.length) return eventRows({ variants: withKind, fn: null, site: null }, what, spec, 'a.events("' + what + '")');
    }
    return legacyArchiveEvents.call(this, what);
  };
