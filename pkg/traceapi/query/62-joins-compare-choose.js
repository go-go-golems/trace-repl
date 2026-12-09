  // query/62: joins that nest, comparisons of rows, and q.choose (design-doc 02 §4.3–4.5). One scope with the other files here.

  // ───────────────────────── joins ─────────────────────────
  // left.join(right, { on, as }): every left row comes out once, in order, with the array of the right rows whose key
  // equals its own (in the right side's order; [] when none). on: "site" (site keys), a field path on both sides, or
  // { left, right }, each a path or a run-time key lambda. The right side is evaluated once per q.run and indexed.
  const JOIN_OPTIONS = ['on', 'as'];
  function joinKeyFn(on, side, rows) {
    const info = rows._opts.info || null, what = rows._what();
    if (typeof on === 'function') return (r, ctx) => on(rows._view(r, ctx));
    requireString(on, 'join on', '.join(other, { on: "site" })');
    if (on === 'site') return r => (info && info.noun === 'site' ? r.key : r.site && typeof r.site === 'object' ? r.site.key : null);
    return (r, ctx) => rowField(r, on, ctx, info, what);
  }
  function keyText(k) { return k === null || k === undefined ? null : typeof k === 'object' ? JSON.stringify(k) : String(k); }
  function sideVariants(rows) { return rows._opts.variants || null; }
  // Addresses and run ids mean something only inside one run (doc 01 §5.4): a domain lists such fields as runLocal.
  function runLocalField(rows, path) {
    if (typeof path !== 'string' || path === 'site') return null;
    const info = rows._opts.info;
    if (!info || !info.domain) return null;
    const d = DOMAINS.get(info.domain), head = path.split('.')[0];
    const local = (d.runLocal && (info.noun === 'event' ? (d.runLocal.event || {})[info.kind] : d.runLocal[info.noun])) || [];
    return local.indexOf(head) >= 0 ? head : null;
  }
  function checkRunLocal(left, right, onLeft, onRight) {
    const lv = sideVariants(left), rv = sideVariants(right);
    if (!lv || !rv || (lv.length === 1 && rv.length === 1 && lv[0] === rv[0])) return;
    const f = runLocalField(left, onLeft) || runLocalField(right, onRight);
    if (f) throw QueryError('runLocalKey', 'join on ' + f + ', which is meaningful only inside one run, across the variants ' +
      lv.join(', ') + ' and ' + rv.join(', '), { fix: 'join on a key valid across runs: { on: "site" } (site keys hold the bytecode or input digest)' });
  }
  Rows.prototype.join = function (right, options) {
    if (!(right instanceof Rows)) throw QueryError('badArgument', 'join(rows, { on, as }) takes rows to match; got ' + describeValue(right), { fix: '.join(fn.events("remark"), { on: "site", as: "remarks" })' });
    const o = options || {};
    if (!isPlainObject(o)) throw QueryError('badArgument', 'join(rows, options) takes { on, as }');
    Object.keys(o).forEach(k => { if (JOIN_OPTIONS.indexOf(k) < 0) throw unknownName('unknownOption', 'join option', k, JOIN_OPTIONS); });
    const as = o.as === undefined ? 'matches' : requireString(o.as, 'join as', '{ as: "matches" }');
    const on = o.on === undefined ? 'site' : o.on;
    const onLeft = isPlainObject(on) ? on.left : on, onRight = isPlainObject(on) ? on.right : on;
    if (onLeft === undefined || onRight === undefined) throw QueryError('badArgument', 'join on { left, right } needs both sides', { fix: '{ on: { left: "map", right: "to" } }' });
    const left = this, info = this._opts.info || null;
    if (info && info.fields.indexOf(as) >= 0) throw QueryError('badArgument', 'join as: ' + as + ' is already a field of the left rows', { fix: '{ as: "' + as + 'Matches" }' });
    checkRunLocal(left, right, onLeft, onRight);
    const keyL = joinKeyFn(onLeft, 'left', left), keyR = joinKeyFn(onRight, 'right', right), memo = {};
    const label = this._label + '.join(' + right._label + ', { on: ' + (typeof on === 'string' ? on : isPlainObject(on) ? '{ left, right }' : shortFn(on)) + ', as: ' + as + ' })';
    const joined = new Rows('join', label, (ctx, visit) => {
      if (!ctx.aux.has(memo)) {
        const idx = new Map();
        right._each(ctx, r => {
          const k = keyText(keyR(r, ctx));
          if (k !== null) { if (!idx.has(k)) idx.set(k, []); idx.get(k).push(r); }
          return false;
        });
        ctx.aux.set(memo, idx);
      }
      const idx = ctx.aux.get(memo);
      return left._each(ctx, r => {
        const k = keyText(keyL(r, ctx)), out = left._plain(r);
        const rec = out === r ? Object.assign({}, r) : out;
        rec[as] = (k === null ? [] : idx.get(k) || []).map(x => right._plain(x));
        return visit(rec);
      });
    }, { unit: this._unit(), what: this._what(), parent: this, variants: sideVariants(left),
      info: info ? Object.assign({}, info, { fields: info.fields.concat([as]) }) : null, plain: x => x });
    joined._right = right;
    return joined;
  };

  // ───────────────────────── comparing rows ─────────────────────────
  // q.compare(leftRows, rightRows).matchOn(field, …): one row per key, { <key>, only, left: [rows], right: [rows] },
  // in the left side's order, then the keys found only on the right. Matches nest, as in a join.
  class RowComparePlan extends Rows {
    constructor(left, right, keys) {
      const label = 'q.compare(' + left._label + ', ' + right._label + ')' + (keys ? '.matchOn(' + keys.map(k => JSON.stringify(k)).join(', ') + ')' : '');
      super('comparison', label, (ctx, visit) => {
        const by = keys || defaultCompareKeys(left);
        if (!by) throw QueryError('badArgument', 'compare these rows by a field: .matchOn(field, …)', { fix: label + '.matchOn("name")' });
        const groups = new Map(), order = [];
        const add = (side, rows) => rows._each(ctx, r => {
          const vals = by.map(k => rowField(r, k, ctx, rows._opts.info || null, rows._what()));
          const k = JSON.stringify(vals);
          if (!groups.has(k)) { groups.set(k, { vals, left: [], right: [] }); order.push(k); }
          groups.get(k)[side].push(rows._plain(r));
          return false;
        });
        add('left', left);
        add('right', right);
        for (let i = 0; i < order.length; i++) {
          const g = groups.get(order[i]), out = {};
          by.forEach((k, j) => { out[k] = g.vals[j]; });
          out.only = g.left.length && g.right.length ? 'both' : g.left.length ? 'left' : 'right';
          out.left = g.left; out.right = g.right;
          if (visit(out)) return;
        }
      }, { unit: 'keys', what: 'comparison' });
      this._left = left; this._right = right; this._keys = keys || null;
    }
    _inputs() { return [this._left, this._right]; }
    matchOn() {
      const keys = Array.prototype.slice.call(arguments);
      if (!keys.length) throw QueryError('badArgument', 'matchOn(field, …) needs at least one field', { fix: '.matchOn("name")' });
      keys.forEach(k => requireString(k, 'matchOn field', '.matchOn("name")'));
      return new RowComparePlan(this._left, this._right, keys);
    }
  }
  function defaultCompareKeys(rows) {
    if (rows instanceof StageRows) return ['name'];
    if (rows._kind === 'measurements' || rows._kind === 'changes') return ['stage'];
    return null;
  }
  function compare(left, right) {
    if (left instanceof Rows && right instanceof Rows) return new RowComparePlan(left, right, null);
    return new ComparePlan(left, right, {});
  }

  // ───────────────────────── choosing between plans ─────────────────────────
  // Handles are eager, so a parameter cannot stand where a handle is chosen: build one plan per value and let
  // q.choose(param, { value: plan, … }) run only the chosen one.
  class ChoosePlan extends Plan {
    constructor(p, cases) {
      super('choice', 'q.choose(' + (p && p.name) + ', { ' + Object.keys(cases || {}).join(', ') + ' })');
      if (!(p instanceof Param)) throw QueryError('badArgument', 'q.choose(param, cases) takes a parameter first; got ' + describeValue(p), { fix: 'q.choose(q.param.choice("fn", ["a", "b"]), { a: planA, b: planB })' });
      if (!isPlainObject(cases) || !Object.keys(cases).length) throw QueryError('badArgument', 'q.choose needs an object of cases, { value: plan, … }');
      Object.keys(cases).forEach(k => { if (!isPlan(cases[k])) throw QueryError('notAPlan', 'q.choose case ' + JSON.stringify(k) + ' is ' + describeValue(cases[k]) + ', not a plan'); });
      if (p.kind === 'choice') {
        const missing = p.choices.filter(c => !Object.prototype.hasOwnProperty.call(cases, String(c)));
        if (missing.length) throw QueryError('badArgument', 'q.choose(' + p.name + ') has no case for ' + missing.join(', '), { fix: 'give a plan for every choice' });
      }
      this._param = p; this._cases = cases;
    }
    _inputs() { return Object.keys(this._cases).map(k => this._cases[k]); }
    _paramRefs() { return [this._param]; }
    _eval(ctx) {
      const v = readParam(ctx, this._param), k = String(v);
      if (!Object.prototype.hasOwnProperty.call(this._cases, k)) throw unknownName('badBinding', 'case of ' + this._param.name, k, Object.keys(this._cases));
      return this._cases[k]._evaluate(ctx);
    }
  }
  function choose(p, cases) { return new ChoosePlan(p, cases); }

  // ───────────────────────── the parameters of a plan ─────────────────────────
  // plan.params(): every parameter reachable in the plan's DAG (specs, picks, options, dependsOn, every case of
  // q.choose), with its doc, for a UI to render as controls; q.run(plan, { bindings }) binds them.
  function paramRefsOf(p) {
    const out = [];
    if (typeof p._paramRefs === 'function') p._paramRefs().forEach(x => out.push(x));
    if (p._opts && p._opts.refs) p._opts.refs.forEach(x => out.push(x));
    if (p._metric && p._metric._spec && p._metric._spec.params) p._metric._spec.params.forEach(x => out.push(x));
    if (p._armSpec instanceof Param) out.push(p._armSpec);
    return out;
  }
  function describeParam(p) {
    const d = p._doc && typeof p._doc === 'object' ? p._doc : {};
    const out = { name: p.name, kind: p.kind };
    if (p.min !== undefined) out.min = p.min;
    if (p.max !== undefined) out.max = p.max;
    if (p.choices) out.choices = p.choices.slice();
    if (p.hasDefault) out.default = p.default;
    ['label', 'widget', 'hint'].forEach(k => { if (d[k] !== undefined) out[k] = d[k]; });
    return out;
  }
  function planParams(plan) {
    const seen = new Set(), found = [];
    (function visit(p) {
      if (seen.has(p)) return;
      seen.add(p);
      paramRefsOf(p).forEach(x => { if (found.every(y => y.name !== x.name)) found.push(x); });
      planChildren(p).forEach(visit);
    })(plan);
    return found.map(describeParam);
  }
  Plan.prototype.params = function () { return planParams(this); };
