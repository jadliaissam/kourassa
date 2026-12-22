// Confirmation card (the write tools that may be confirmed): the preview of
// a confirmed write, then its outcome. With protocol versions before
// 2026-07-28 the server answers confirmation_required with a
// confirmation_token: the card's Confirmer button retries the same call
// with it, only on the professor's own click. With 2026-07-28 the
// professor confirms in the client's form (the confirmation of record):
// the server sends no token and the card shows no button. The card never
// makes up a confirmation; the server checks every one.
var app = document.getElementById('app');
var name = '';

function show(r) {
  var o = K.outcome(r);
  K.clear(app);
  if (!o.ok && o.error.code === 'confirmation_required') {
    var box = K.el('section');
    app.appendChild(box);
    K.confirmation(box, o.error, name || K.toolName, K.input, show);
    return;
  }
  if (o.pending) {
    app.appendChild(K.el('h1', '', 'Confirmation requise'));
    app.appendChild(K.el('p', 'muted', K.errorText(o.error)));
    return;
  }
  if (!o.ok) {
    app.appendChild(K.el('h1', '', o.error.code === 'confirmation_declined' ? 'Action annulée' : 'Action refusée'));
    app.appendChild(K.el('p', 'error', K.errorText(o.error)));
    return;
  }
  app.appendChild(K.el('h1', 'done', 'Action effectuée'));
  if (o.summary) app.appendChild(K.el('p', '', o.summary));
}

K.start('confirm', null, function (r) {
  var meta = r && r._meta && typeof r._meta === 'object' ? r._meta : {};
  if (typeof meta['kourassa/tool'] === 'string') name = meta['kourassa/tool'];
  show(r);
}, function () {
  K.clear(app).appendChild(K.el('p', 'muted', 'Appel annulé : rien n’a été modifié.'));
});
