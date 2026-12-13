// Attendance sheet (attendance_session_get): tick each student's status and
// save. Saving calls attendance_mark through the host, so the server's
// rules (the professor's class, an open or closed session, the writes
// limit, the confirmation over 20 records, the audit) all apply.
var app = document.getElementById('app');
var MAX = 200;
var statuses = [
  { v: 'present', short: 'P', label: 'Présent' },
  { v: 'late', short: 'R', label: 'En retard' },
  { v: 'absent', short: 'A', label: 'Absent' },
  { v: 'excused', short: 'E', label: 'Excusé' },
];
var state = { session: null, rows: [], base: {}, now: {}, flags: 0 };
var ids = { cls: '', session: '' };

function load(data) {
  state.session = data && data.session && typeof data.session === 'object' ? data.session : null;
  state.rows = data && Array.isArray(data.records) ? data.records.filter(function (r) {
    return r && typeof r.member_id === 'string';
  }) : [];
  state.flags = data && Array.isArray(data.flags) ? data.flags.length : 0;
  state.base = {};
  state.now = {};
  state.rows.forEach(function (r) {
    state.base[r.member_id] = typeof r.status === 'string' ? r.status : 'not_marked';
    state.now[r.member_id] = state.base[r.member_id];
  });
}

function changes() {
  var out = [];
  state.rows.forEach(function (r) {
    var id = r.member_id;
    if (state.now[id] !== state.base[id] && state.now[id] !== 'not_marked') out.push({ member_id: id, status: state.now[id] });
  });
  return out;
}

var saveBtn, status, box;

function refreshBar() {
  var n = changes().length;
  saveBtn.textContent = n ? 'Enregistrer (' + n + ')' : 'Enregistrer';
  saveBtn.disabled = n === 0 || n > MAX || !ids.cls || !ids.session;
  if (n > MAX) status.textContent = 'Au plus ' + MAX + ' modifications à la fois.';
}

function render() {
  K.clear(app);
  app.appendChild(K.el('h1', '', 'Feuille d’appel'));
  var s = state.session;
  if (!s) {
    app.appendChild(K.el('p', 'muted', 'Les présences de cette séance ne sont pas disponibles (au-delà des 60 dernières séances).'));
    return;
  }
  var head = [];
  if (s.group_name) head.push(String(s.group_name));
  if (s.opened_at) head.push(K.date(s.opened_at));
  if (s.status) head.push(s.status === 'open' ? 'ouverte' : s.status === 'closed' ? 'fermée' : String(s.status));
  app.appendChild(K.el('p', 'muted', head.join(' · ')));
  if (state.flags) app.appendChild(K.el('p', 'muted', state.flags + ' anomalie(s) de pointage signalée(s).'));
  app.appendChild(K.el('p', 'legend', 'P présent, R en retard, A absent, E excusé. Les noms surlignés sont saisis par les étudiants.'));

  var bar = K.el('div', 'actions');
  var all = K.el('button', '', 'Non pointés : présents');
  all.type = 'button';
  all.addEventListener('click', function () {
    state.rows.forEach(function (r) {
      if (state.now[r.member_id] === 'not_marked') state.now[r.member_id] = 'present';
    });
    render();
  });
  bar.appendChild(all);
  app.appendChild(bar);

  var wrap = K.el('div', 'scroll');
  var table = K.el('table');
  table.appendChild(K.el('caption', 'visually-hidden', 'Présences de la séance'));
  var thead = K.el('thead');
  var hr = K.el('tr');
  ['Étudiant', 'Statut'].forEach(function (t) {
    var th = K.el('th', '', t);
    th.scope = 'col';
    hr.appendChild(th);
  });
  thead.appendChild(hr);
  table.appendChild(thead);
  var tbody = K.el('tbody');
  state.rows.forEach(function (r, i) {
    var id = r.member_id;
    var tr = K.el('tr', state.now[id] !== state.base[id] ? 'changed' : '');
    var th = K.el('th');
    th.scope = 'row';
    th.id = 'n' + i;
    th.appendChild(K.student(r.untrusted_name));
    tr.appendChild(th);
    var td = K.el('td');
    var seg = K.el('div', 'seg');
    seg.setAttribute('role', 'radiogroup');
    seg.setAttribute('aria-labelledby', 'n' + i);
    statuses.forEach(function (st) {
      var lab = K.el('label');
      lab.title = st.label;
      var inp = K.el('input');
      inp.type = 'radio';
      inp.name = 'r' + i;
      inp.value = st.v;
      inp.checked = state.now[id] === st.v;
      inp.setAttribute('aria-label', st.label);
      inp.addEventListener('change', function () {
        state.now[id] = st.v;
        tr.className = state.now[id] !== state.base[id] ? 'changed' : '';
        refreshBar();
      });
      lab.appendChild(inp);
      lab.appendChild(K.el('span', '', st.short));
      seg.appendChild(lab);
    });
    td.appendChild(seg);
    tr.appendChild(td);
    tbody.appendChild(tr);
  });
  table.appendChild(tbody);
  wrap.appendChild(table);
  app.appendChild(wrap);

  var foot = K.el('div', 'actions');
  var rl = K.el('label', 'visually-hidden', 'Motif');
  rl.htmlFor = 'reason';
  var reason = K.el('input');
  reason.type = 'text';
  reason.id = 'reason';
  reason.maxLength = 500;
  reason.placeholder = 'Motif (facultatif)';
  saveBtn = K.el('button', 'primary', 'Enregistrer');
  saveBtn.type = 'button';
  saveBtn.setAttribute('data-testid', 'save');
  saveBtn.addEventListener('click', function () {
    save(reason.value.trim());
  });
  foot.appendChild(rl);
  foot.appendChild(reason);
  foot.appendChild(saveBtn);
  app.appendChild(foot);
  status = K.el('p', 'status');
  status.setAttribute('role', 'status');
  app.appendChild(status);
  box = K.el('div');
  app.appendChild(box);
  refreshBar();
}

function save(reason) {
  var recs = changes();
  if (!recs.length || recs.length > MAX) return;
  var args = { class_id: ids.cls, session_id: ids.session, records: recs };
  if (reason) args.reason = reason;
  saveBtn.disabled = true;
  status.textContent = 'Enregistrement…';
  K.callTool('attendance_mark', args).then(function (r) {
    saved(r, args);
  }, function (x) {
    status.textContent = 'L’envoi a échoué' + (x && x.message ? ' : ' + x.message : '.');
    refreshBar();
  });
}

function saved(r, args) {
  var o = K.outcome(r);
  K.clear(box);
  if (!o.ok && o.error.code === 'confirmation_required') {
    status.textContent = '';
    K.confirmation(box, o.error, 'attendance_mark', args, function (r2) {
      saved(r2, args);
    });
    return;
  }
  if (o.pending) {
    status.textContent = K.errorText(o.error);
    status.className = 'status';
    refreshBar();
    return;
  }
  if (!o.ok) {
    status.textContent = K.errorText(o.error);
    refreshBar();
    return;
  }
  if (!o.data) {
    // A success without structured content: the outcome is unknown.
    status.textContent = 'Enregistrement envoyé.';
    status.className = 'status';
    refreshBar();
    return;
  }
  var d = o.data;
  (Array.isArray(d.records) ? d.records : []).forEach(function (rec) {
    if (rec && typeof rec.member_id === 'string' && typeof rec.status === 'string') state.base[rec.member_id] = rec.status;
  });
  var errs = Array.isArray(d.errors) ? d.errors.length : 0;
  var n = typeof d.updated === 'number' ? d.updated : 0;
  render();
  status.textContent = n + ' présence(s) enregistrée(s)' + (errs ? ', ' + errs + ' refusée(s).' : '.');
  status.className = errs ? 'status error' : 'status done';
}

K.start('attendance', function (input) {
  ids.cls = typeof input.class_id === 'string' ? input.class_id : '';
  ids.session = typeof input.session_id === 'string' ? input.session_id : '';
}, function (r) {
  var o = K.outcome(r);
  if (!o.ok) {
    K.clear(app);
    app.appendChild(K.el('h1', '', 'Feuille d’appel'));
    app.appendChild(K.el('p', 'error', K.errorText(o.error)));
    return;
  }
  load(o.data);
  // The tool's input may never have arrived: take the ids from the result.
  var d = o.data || {};
  if (!ids.session && state.session && typeof state.session.id === 'string') ids.session = state.session.id;
  if (!ids.cls) {
    var c = (state.session && state.session.class_id) || d.class_id;
    if (typeof c === 'string') ids.cls = c;
  }
  render();
}, function () {
  K.clear(app).appendChild(K.el('p', 'muted', 'Appel annulé.'));
});
