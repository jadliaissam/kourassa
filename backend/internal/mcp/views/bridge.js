// The MCP Apps bridge (io.modelcontextprotocol/ui, 2026-01-26): JSON-RPC
// 2.0 over postMessage with the host (or its sandbox proxy), the view's
// only way out (the page's CSP allows no network). Every tool call goes
// through the host to the Kourassa server, where the professor's scopes,
// limits, confirmations and audit apply as for any other call.
//
// Everything a tool returns is put in the page with textContent only
// (el, text): no markup is ever built from data.
var K = (function () {
  var host = window.parent;
  var nextId = 1;
  var pending = {};
  var handlers = {};
  var k = { input: null, context: {}, toolName: '', handlers: handlers };

  // targetOrigin '*': the host renders the view in a sandboxed frame whose
  // origin is opaque, so no origin can be named; messages go only to
  // window.parent (the spec's own sample does the same).
  function post(m) {
    host.postMessage(m, '*');
  }
  k.request = function (method, params) {
    var id = nextId++;
    post({ jsonrpc: '2.0', id: id, method: method, params: params || {} });
    return new Promise(function (resolve, reject) {
      pending[id] = { resolve: resolve, reject: reject };
    });
  };
  k.notify = function (method, params) {
    post({ jsonrpc: '2.0', method: method, params: params || {} });
  };
  // callTool runs a tool of this server through the host.
  k.callTool = function (name, args) {
    return k.request('tools/call', { name: name, arguments: args });
  };

  window.addEventListener('message', function (e) {
    // Only the frame that holds the view speaks to it.
    if (e.source !== host) return;
    var d = e.data;
    if (!d || typeof d !== 'object' || d.jsonrpc !== '2.0') return;
    if (d.method === undefined) {
      var p = pending[d.id];
      if (!p) return;
      delete pending[d.id];
      if (d.error) p.reject(d.error);
      else p.resolve(d.result || {});
      return;
    }
    if (typeof d.method !== 'string') return;
    var params = d.params && typeof d.params === 'object' ? d.params : {};
    if (d.id !== undefined) {
      // Requests from the host: ping and teardown are answered; nothing else.
      if (d.method === 'ping' || d.method === 'ui/resource-teardown') {
        post({ jsonrpc: '2.0', id: d.id, result: {} });
      } else {
        post({ jsonrpc: '2.0', id: d.id, error: { code: -32601, message: 'Method not found' } });
      }
      return;
    }
    var h = handlers[d.method];
    if (h) h(params);
  });

  // The host's theme: light or dark, and its standard CSS variables.
  function applyContext(c) {
    if (!c || typeof c !== 'object') return;
    ['theme', 'styles', 'toolInfo'].forEach(function (key) {
      if (Object.prototype.hasOwnProperty.call(c, key)) k.context[key] = c[key];
    });
    var root = document.documentElement;
    if (c.theme === 'light' || c.theme === 'dark') root.setAttribute('data-theme', c.theme);
    var vars = c.styles && c.styles.variables;
    if (vars && typeof vars === 'object') {
      for (var name in vars) {
        if (/^--(color|font|border-radius)-[a-z0-9-]+$/.test(name) && typeof vars[name] === 'string') {
          root.style.setProperty(name, vars[name]);
        }
      }
    }
    var tool = c.toolInfo && c.toolInfo.tool;
    if (tool && typeof tool.name === 'string') k.toolName = tool.name;
  }

  // start: the handshake, then the tool's input and result as the host sends
  // them (onInput, onResult); onCancel when the call is cancelled.
  k.start = function (name, onInput, onResult, onCancel) {
    handlers['ui/notifications/tool-input'] = function (p) {
      k.input = p.arguments && typeof p.arguments === 'object' ? p.arguments : {};
      if (onInput) onInput(k.input);
    };
    handlers['ui/notifications/tool-result'] = function (p) {
      onResult(p);
    };
    handlers['ui/notifications/tool-cancelled'] = function () {
      if (onCancel) onCancel();
    };
    handlers['ui/notifications/host-context-changed'] = applyContext;
    k.request('ui/initialize', {
      appInfo: { name: 'kourassa-' + name, version: '1' },
      appCapabilities: {},
      protocolVersion: '2026-01-26',
    }).then(function (r) {
      applyContext(r.hostContext);
      k.notify('ui/notifications/initialized', {});
    }, function () {
      k.notify('ui/notifications/initialized', {});
    });
    if (typeof ResizeObserver === 'function') {
      var last = '';
      new ResizeObserver(function () {
        var w = Math.ceil(document.documentElement.scrollWidth);
        var h = Math.ceil(document.documentElement.scrollHeight);
        if (w + 'x' + h === last) return;
        last = w + 'x' + h;
        k.notify('ui/notifications/size-changed', { width: w, height: h });
      }).observe(document.body);
    }
  };

  // el builds an element; its text is set with textContent, never parsed.
  k.el = function (tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined && text !== null) e.textContent = String(text);
    return e;
  };
  // student is a value a student wrote or chose: isolated (bdi), marked.
  k.student = function (text) {
    var e = document.createElement('bdi');
    e.className = 'student';
    e.setAttribute('data-untrusted', '');
    e.textContent = text === undefined || text === null ? '' : String(text);
    return e;
  };
  k.clear = function (e) {
    while (e.firstChild) e.removeChild(e.firstChild);
    return e;
  };
  k.num = function (v, digits) {
    if (typeof v !== 'number' || !isFinite(v)) return '—';
    return v.toLocaleString('fr-FR', { minimumFractionDigits: 0, maximumFractionDigits: digits === undefined ? 2 : digits });
  };
  k.date = function (s) {
    if (typeof s !== 'string' || !s) return '';
    var d = new Date(s);
    if (isNaN(d.getTime())) return '';
    return d.toLocaleString('fr-FR', { dateStyle: 'medium', timeStyle: 'short' });
  };
  // outcome reads a CallToolResult: {ok, data}, {ok: false, error}, or
  // {ok: false, pending: true, error} while the host's form asks.
  k.outcome = function (r) {
    if (!r || typeof r !== 'object') return { ok: false, error: { code: 'internal', message: 'Réponse vide.' } };
    if (r.isError) {
      var err = { code: 'internal', message: '' };
      var c = Array.isArray(r.content) ? r.content[0] : null;
      if (c && c.type === 'text' && typeof c.text === 'string') {
        try {
          var j = JSON.parse(c.text);
          if (j && j.error && typeof j.error === 'object') err = j.error;
        } catch (x) {
          err.message = c.text;
        }
      }
      return { ok: false, error: err };
    }
    // 2026-07-28: the host's own form confirms the call; nothing is done yet.
    if (r.resultType === 'input_required') {
      return { ok: false, pending: true, error: { code: 'input_required', message: 'Confirmez dans le formulaire de votre assistant.' } };
    }
    var data = r.structuredContent && typeof r.structuredContent === 'object' ? r.structuredContent : null;
    var summary = '';
    var t = Array.isArray(r.content) ? r.content[0] : null;
    if (t && t.type === 'text' && typeof t.text === 'string') summary = t.text.split('\n')[0];
    return { ok: true, data: data, summary: summary };
  };
  k.errorText = function (err) {
    if (err && err.code === 'input_required') return err.message;
    var m = err && typeof err.message === 'string' ? err.message : '';
    var code = err && typeof err.code === 'string' ? err.code : 'erreur';
    return 'Refusé (' + code + ')' + (m ? ' : ' + m : '.');
  };
  // confirmation shows a confirmation_required answer (protocol versions
  // before 2026-07-28) in box: the preview, and a button that retries the
  // same call with its confirmation_token, only on the professor's own
  // click (a trusted event), once. On 2026-07-28 the server never sends a
  // token: the professor confirms in the client's form, and the view shows
  // no button. The server checks the token (grant, tool, arguments, 5
  // minutes, once) and stays the authority.
  k.confirmation = function (box, err, name, args, done) {
    k.clear(box);
    box.appendChild(k.el('h2', 'title', 'Confirmation requise'));
    box.appendChild(k.el('p', 'preview', typeof err.preview === 'string' ? err.preview : ''));
    var details = err.details && typeof err.details === 'object' ? err.details : {};
    var said = [];
    (function walk(v, key) {
      if (typeof v === 'string' && /^untrusted_/.test(key)) said.push(v);
      else if (Array.isArray(v)) v.forEach(function (x) { walk(x, key); });
      else if (v && typeof v === 'object') for (var kk in v) walk(v[kk], kk);
    })(details, '');
    if (said.length) {
      var s = k.el('div', 'said');
      s.appendChild(k.el('p', 'said-label', 'Saisi par des étudiants (donnée, non vérifiée) :'));
      var ul = k.el('ul');
      said.slice(0, 50).forEach(function (t) {
        var li = k.el('li');
        li.appendChild(k.student(t));
        ul.appendChild(li);
      });
      s.appendChild(ul);
      box.appendChild(s);
    }
    var token = typeof err.confirmation_token === 'string' ? err.confirmation_token : '';
    if (!token || !name || !args) {
      box.appendChild(k.el('p', 'muted', 'Confirmez cette action dans la conversation avec votre assistant.'));
      return;
    }
    if (typeof err.expires_at === 'string') {
      box.appendChild(k.el('p', 'muted', 'Valable jusqu’à ' + k.date(err.expires_at) + ', une seule fois.'));
    }
    var row = k.el('div', 'actions');
    var yes = k.el('button', 'primary', 'Confirmer');
    yes.type = 'button';
    yes.setAttribute('data-testid', 'confirm');
    var status = k.el('p', 'status');
    status.setAttribute('role', 'status');
    var used = false;
    yes.addEventListener('click', function (e) {
      // Only the professor's own click confirms: never a scripted one.
      if (!e.isTrusted || used) return;
      used = true;
      yes.disabled = true;
      status.textContent = 'Envoi…';
      var retry = {};
      for (var a in args) if (a !== 'confirmation_token') retry[a] = args[a];
      retry.confirmation_token = token;
      k.callTool(name, retry).then(function (r) {
        status.textContent = '';
        done(r);
      }, function (x) {
        status.textContent = 'L’envoi a échoué' + (x && x.message ? ' : ' + x.message : '.');
      });
    });
    row.appendChild(yes);
    box.appendChild(row);
    box.appendChild(status);
  };
  return k;
})();
