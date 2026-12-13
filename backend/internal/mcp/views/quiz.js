// Quiz preview (quiz_get): settings, window and the questions as the
// builder lists them. The tool's answer holds no choices and no key, so
// no correct answer is shown.
var app = document.getElementById('app');

var kinds = {
  single: 'Choix unique', multiple: 'Choix multiples', true_false: 'Vrai ou faux', numeric: 'Numérique',
  short_text: 'Réponse courte', word_bag: 'Mots à placer', essay: 'Rédaction', code: 'Code',
  matching: 'Association', ordering: 'Remise en ordre', cloze: 'Texte à trous',
};
var states = { draft: 'Brouillon', published: 'Publié', scheduled: 'Programmé', open: 'Ouvert', closed: 'Fermé' };

function item(q, pts) {
  var li = K.el('li');
  var head = K.el('p');
  head.appendChild(K.el('span', 'tag', kinds[q.kind] || String(q.kind || '')));
  head.appendChild(K.el('span', 'muted', K.num(typeof pts === 'number' ? pts : q.points) + ' pt'));
  li.appendChild(head);
  li.appendChild(K.el('p', '', q.excerpt));
  if (Array.isArray(q.tags) && q.tags.length) {
    var t = K.el('p');
    q.tags.forEach(function (x) {
      t.appendChild(K.el('span', 'tag', x));
    });
    li.appendChild(t);
  }
  return li;
}

function render(data) {
  K.clear(app);
  var q = data && data.quiz && typeof data.quiz === 'object' ? data.quiz : null;
  if (!q) {
    app.appendChild(K.el('p', 'muted', 'Aucune donnée.'));
    return;
  }
  app.appendChild(K.el('h1', '', q.title));
  var facts = [states[q.state] || String(q.state || '')];
  if (typeof q.questions === 'number') facts.push(q.questions + ' question(s)');
  if (typeof q.max_points === 'number') facts.push(K.num(q.max_points) + ' points');
  if (typeof q.time_limit_minutes === 'number') facts.push(q.time_limit_minutes + ' min');
  if (typeof q.max_attempts === 'number') facts.push(q.max_attempts + ' tentative(s)');
  app.appendChild(K.el('p', 'muted', facts.join(' · ')));
  if (q.opens_at || q.closes_at) {
    app.appendChild(K.el('p', 'muted', 'Ouverture : ' + (K.date(q.opens_at) || '—') + ' · Fermeture : ' + (K.date(q.closes_at) || '—')));
  }
  app.appendChild(K.el('p', 'legend', 'Aperçu sans les réponses attendues.'));

  var entries = [];
  (Array.isArray(q.items) ? q.items : []).forEach(function (it) {
    if (it && typeof it === 'object') entries.push({ pos: it.position || 0, item: it });
  });
  (Array.isArray(q.pools) ? q.pools : []).forEach(function (p) {
    if (p && typeof p === 'object') entries.push({ pos: p.position || 0, pool: p });
  });
  entries.sort(function (a, b) {
    return a.pos - b.pos;
  });
  var ol = K.el('ol', 'items');
  entries.forEach(function (e) {
    if (e.item) {
      ol.appendChild(item(e.item));
      return;
    }
    var p = e.pool;
    var li = K.el('li');
    li.appendChild(K.el('p', '', 'Tirage « ' + String(p.title || '') + ' » : ' + (p.pick_count || 0) + ' question(s) tirée(s), ' + K.num(p.points) + ' pt chacune'));
    var sub = K.el('ul');
    (Array.isArray(p.questions) ? p.questions : []).forEach(function (x) {
      if (x && typeof x === 'object') sub.appendChild(item(x, p.points));
    });
    li.appendChild(sub);
    ol.appendChild(li);
  });
  if (!entries.length) app.appendChild(K.el('p', 'muted', 'Aucune question.'));
  app.appendChild(ol);

  var ext = Array.isArray(q.extensions) ? q.extensions : [];
  if (ext.length) {
    app.appendChild(K.el('h2', '', 'Temps supplémentaire'));
    var ul = K.el('ul');
    ext.forEach(function (x) {
      if (!x || typeof x !== 'object') return;
      var li = K.el('li');
      li.appendChild(K.student(x.untrusted_name));
      li.appendChild(document.createTextNode(' : +' + (typeof x.minutes === 'number' ? x.minutes : 0) + ' min'));
      ul.appendChild(li);
    });
    app.appendChild(ul);
  }
}

K.start('quiz', null, function (r) {
  var o = K.outcome(r);
  if (!o.ok) {
    K.clear(app);
    app.appendChild(K.el('h1', '', 'Quiz'));
    app.appendChild(K.el('p', 'error', K.errorText(o.error)));
    return;
  }
  render(o.data);
}, function () {
  K.clear(app).appendChild(K.el('p', 'muted', 'Appel annulé.'));
});
