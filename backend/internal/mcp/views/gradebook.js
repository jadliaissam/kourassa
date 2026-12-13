// Gradebook grid (gradebook_get): one row per student, one column per grade
// column, grades on 20; the names are what students set (marked).
var app = document.getElementById('app');
var book = null;
var filter = '';

var cellText = { excused: 'Exc.', pending: '—' };

function render() {
  K.clear(app);
  app.appendChild(K.el('h1', '', 'Carnet de notes'));
  if (!book) {
    app.appendChild(K.el('p', 'muted', 'Aucune donnée.'));
    return;
  }
  var cols = Array.isArray(book.columns) ? book.columns : [];
  var students = Array.isArray(book.students) ? book.students : [];
  app.appendChild(K.el('p', 'muted', students.length + ' étudiant(s), ' + cols.length + ' colonne(s). Notes sur 20.'));
  app.appendChild(K.el('p', 'legend', 'Les noms surlignés sont saisis par les étudiants.'));

  var bar = K.el('div', 'actions');
  var lab = K.el('label', 'visually-hidden', 'Filtrer par nom');
  lab.htmlFor = 'q';
  var q = K.el('input');
  q.type = 'search';
  q.id = 'q';
  q.placeholder = 'Filtrer par nom';
  q.value = filter;
  q.addEventListener('input', function () {
    filter = q.value;
    fill(tbody, cols, students);
  });
  bar.appendChild(lab);
  bar.appendChild(q);
  app.appendChild(bar);

  var wrap = K.el('div', 'scroll');
  var table = K.el('table');
  table.appendChild(K.el('caption', 'visually-hidden', 'Notes de la classe, sur 20'));
  var thead = K.el('thead');
  var hr = K.el('tr');
  var h0 = K.el('th', '', 'Étudiant');
  h0.scope = 'col';
  hr.appendChild(h0);
  cols.forEach(function (c) {
    var th = K.el('th', '', c && c.title);
    th.scope = 'col';
    if (c && c.state === 'draft') th.appendChild(K.el('span', 'tag', 'brouillon'));
    hr.appendChild(th);
  });
  var hf = K.el('th', '', 'Moyenne');
  hf.scope = 'col';
  hr.appendChild(hf);
  thead.appendChild(hr);
  table.appendChild(thead);
  var tbody = K.el('tbody');
  table.appendChild(tbody);
  wrap.appendChild(table);
  app.appendChild(wrap);
  fill(tbody, cols, students);
}

function fill(tbody, cols, students) {
  K.clear(tbody);
  var f = filter.trim().toLocaleLowerCase('fr');
  students.forEach(function (s) {
    if (!s || typeof s !== 'object') return;
    var name = typeof s.untrusted_name === 'string' ? s.untrusted_name : '';
    if (f && name.toLocaleLowerCase('fr').indexOf(f) < 0) return;
    var tr = K.el('tr');
    var th = K.el('th');
    th.scope = 'row';
    th.appendChild(K.student(name));
    tr.appendChild(th);
    var cells = Array.isArray(s.cells) ? s.cells : [];
    cols.forEach(function (c, i) {
      var cell = cells[i] || {};
      var td = K.el('td', 'num');
      if (cell.status === 'graded' && typeof cell.value === 'number') td.textContent = K.num(cell.value);
      else if (cell.status === 'missing') {
        td.textContent = '0';
        td.title = 'Manquant';
      } else td.textContent = cellText[cell.status] || '—';
      if (cell.to_grade) td.appendChild(K.el('span', 'tag', 'à corriger'));
      tr.appendChild(td);
    });
    var fin = K.el('td', 'num', typeof s.final_rounded === 'number' ? K.num(s.final_rounded) : typeof s.final === 'number' ? K.num(s.final) : '—');
    tr.appendChild(fin);
    tbody.appendChild(tr);
  });
}

function show(r) {
  var o = K.outcome(r);
  if (!o.ok) {
    K.clear(app);
    app.appendChild(K.el('h1', '', 'Carnet de notes'));
    app.appendChild(K.el('p', 'error', K.errorText(o.error)));
    return;
  }
  book = o.data;
  render();
}

K.start('gradebook', null, show, function () {
  K.clear(app).appendChild(K.el('p', 'muted', 'Appel annulé.'));
});
