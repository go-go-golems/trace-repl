  // query/76: direct mode — cursors that step through stages or rows, and notes an agent writes at sites
  // (design-doc 02 §4.9). Plans are pure; notes are the session's only writes, and they come back as events of
  // kind "note". One scope with the other files here.

  // ───────────────────────── cursors ─────────────────────────
  // An eager, stateful position in rows. A cursor evaluates the same plans q.run does, so its values, references
  // included, are the values the matching plan returns. A move returns the new value, or null at an end without moving.
  const ALL_ROWS = 1e9;
  class RowCursor {
    constructor(rows) {
      this._rows = rows;
      this._list = rows._collect(newContext({ maxRows: ALL_ROWS }));
      this.index = this._list.length ? 0 : -1;
    }
    get length() { return this._list.length; }
    get row() { return this.index < 0 ? null : this._rows._plain(this._list[this.index]); }
    get event() { return this.row; }
    _move(i) { if (i < 0 || i >= this._list.length) return null; this.index = i; return this.row; }
    next() { return this._move(this.index + 1); }
    prev() { return this._move(this.index - 1); }
    first() { return this._move(0); }
    last() { return this._move(this._list.length - 1); }
    seek(pred) {
      if (typeof pred !== 'function' && !isSpec(pred)) throw QueryError('badArgument', 'seek(pred) takes a function of a value or a spec', { fix: 'c.seek(s => s.changed)' });
      const ctx = newContext(), info = this._rows._opts.info || null, bound = isSpec(pred) ? bindMatcher(pred, ctx) : null;
      for (let i = this.index + 1; i < this._list.length; i++) {
        const v = this._list[i];
        if (bound ? matchRow(v, bound, ctx, info, this._rows._what()) : pred(this._rows._view(v, ctx))) return this._move(i);
      }
      return null;
    }
    toJSON() { return { cursor: this._rows._label, index: this.index, length: this._list.length }; }
  }
  class StageCursor extends RowCursor {
    get stage() { return this.row; }
    at(which) {
      for (let i = 0; i < this._list.length; i++) {
        const st = this._list[i];
        if (typeof which === 'number' ? st.ordinal === which : st.name === which) return this._move(i);
      }
      throw unknownName('unknownStage', 'stage', which, this._list.map(st => (typeof which === 'number' ? st.ordinal : st.name)));
    }
    _pick(i) { return new StagePick(this._rows._base, 'key', stageKey(this._list[i === undefined ? this.index : i])); }
    _current() { if (this.index < 0) throw QueryError('noStage', 'the cursor has no stage (the track is empty)'); return this.index; }
    _rowsOf(plan) {
      const r = runPlan(plan, { maxRows: ALL_ROWS });
      if (r.status && r.status !== 'available') throw QueryError(r.status, (r.why || r.reason) + ' (' + plan._label + ')', { reason: r.reason });
      return r.rows;
    }
    nodes(spec) { return this._rowsOf(this._pick(this._current()).nodes(spec)); }
    node(id) { const r = runPlan(this._pick(this._current()).node(id)); return r && r.kind === 'pick' ? null : r; }
    text() { return runPlan(this._pick(this._current()).text()); }
    // Node counts by op in this stage minus the previous stage of the cursor ({ "op:phi": -2, … }); zeros left out.
    diff(spec) {
      const cur = this._current(), count = i => {
        const out = {};
        if (i < 0) return out;
        this._rowsOf(this._pick(i).nodes(spec)).forEach(n => { const k = 'op:' + n.op; out[k] = (out[k] || 0) + 1; });
        return out;
      };
      const now = count(cur), before = count(cur - 1), out = {};
      Object.keys(now).concat(Object.keys(before)).forEach(k => {
        const d = (now[k] || 0) - (before[k] || 0);
        if (d !== 0) out[k] = d;
      });
      return out;
    }
  }
  Rows.prototype.cursor = function () { return new RowCursor(this); };
  StageRows.prototype.cursor = function () { return new StageCursor(this); };
  [StageCursor.prototype, RowCursor.prototype].forEach(p => { p.doc = docMethod; });

  // ───────────────────────── notes ─────────────────────────
  // q.session.note(site | node | site handle, text, attrs?) records a note at a site. Notes are events of kind "note"
  // on the site's function: fn.events("note"), v.events("note"), q.session.notes(spec). They belong to the session,
  // never to the capture, and cite the session rather than bytes.
  const NOTES = [];
  const SESSION_TAG = 'session-' + Date.now().toString(36) + '-' + Math.floor(Math.random() * 1e9).toString(36);
  const NOTE_FIELDS = NOUN_FIELDS.event.concat(['text', 'by']);
  function noteSite(x) {
    if (x instanceof SiteHandle) return x.value();
    if (x && typeof x === 'object' && typeof x.key === 'string' && 'function' in x) return copyRecord(x);
    if (x && typeof x === 'object' && 'site' in x && 'op' in x) {
      if (x.site && typeof x.site === 'object' && typeof x.site.key === 'string') return copyRecord(x.site);
      throw QueryError('noSite', 'this node (' + x.op + ') has no site, so a note cannot be placed on it',
        { fix: 'note a site instead: fn.site(offset), or a node whose site is not null' });
    }
    throw QueryError('badArgument', 'q.session.note(site, text, attrs) takes a site (fn.site(at), a site row) or a node with a site; got ' + describeValue(x),
      { fix: 'q.session.note(fn.site(0), "…", { tag: "x" })' });
  }
  function addNote(target, text, attrs) {
    const site = noteSite(target);
    requireString(text, 'note text', 'q.session.note(site, "what I saw")');
    if (attrs !== undefined && !isPlainObject(attrs)) throw QueryError('badArgument', 'note attrs must be an object of JSON values', { fix: '{ tag: "fmul" }' });
    Object.keys(attrs || {}).forEach(k => {
      if (NOTE_FIELDS.indexOf(k) >= 0) throw QueryError('badArgument', 'note attribute ' + k + ' is a field every note has', { fix: 'rename it, e.g. ' + k + 'Note' });
    });
    const time = new Date().toISOString(), id = NOTES.length + 1;
    const note = Object.assign({ kind: 'note', type: 'note', variant: site.variant === undefined ? null : site.variant, function: site.function,
      site, time, ref: { session: SESSION_TAG, note: id }, text, by: { session: SESSION_TAG, cell: null, time } }, copyRecord(attrs || {}));
    NOTES.push(note);
    return { note: id };
  }
  function notesOf(variant, fn) {
    return NOTES.filter(n => (n.variant === null || n.variant === variant) && (fn === null || n.function === fn));
  }
  session.note = addNote;
  // Every note of the session, once, whatever its variant.
  session.notes = function (spec) { return eventRows({ variants: allVariants(), fn: null, site: null, all: true }, 'note', spec, 'q.session.notes()'); };
