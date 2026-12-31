(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  $$('[data-toggle]').forEach(b => b.onclick = () => document.getElementById(b.dataset.toggle).classList.toggle('open'));
  $$('[data-submit]').forEach(s => s.onchange = () => s.form.submit());
  $$('[data-print]').forEach(b => b.onclick = () => print());
  const sent = new WeakMap();
  document.addEventListener('submit', e => {
    const b = e.submitter, f = e.target; if (b && b.dataset.confirm && !confirm(b.dataset.confirm)) return e.preventDefault();
    if (e.defaultPrevented || f.getAttribute('method') !== 'post') return;
    const what = [b?.getAttribute('formaction') || f.getAttribute('action'), ...[...new FormData(f)].map(([k, v]) => k + '=' + (v.name ?? v)), b?.name, b?.value].join('\n');
    if (sent.get(f) === what) return e.preventDefault(); // a double click sends the same form only once
    setTimeout(() => { if (!e.defaultPrevented) { sent.set(f, what); setTimeout(() => sent.delete(f), 10000); } });
  });
  const links = $$('aside nav a').filter(a => location.pathname === a.pathname || (!['/app', '/admin'].includes(a.pathname) && location.pathname.startsWith(a.pathname + '/')));
  if (links.length) links.at(-1).classList.add('on');
  if (document.body.classList.contains('app')) {
    const es = new EventSource('/app/live'); window.live = es;
    addEventListener('pagehide', () => es.close()); addEventListener('pageshow', e => { if (e.persisted) location.reload(); });
    es.addEventListener('notification', e => {
      const d = JSON.parse(e.data), u = $('#unread'); u.hidden = false; u.textContent = +(u.textContent || 0) + 1;
      const t = document.createElement('a'); t.className = 'toast'; t.textContent = d.title; t.href = d.href || '/app/notifications'; document.body.append(t); setTimeout(() => t.remove(), 6000);
    });
  }
})();
(() => {
  const code = document.getElementById('code'), nums = document.getElementById('nums'); if (!code) return;
  const bad = new Set([...document.querySelectorAll('.prob.stop[data-line]')].map(b => +b.dataset.line));
  const draw = () => { nums.replaceChildren(...code.value.split('\n').flatMap((_, i) => { const s = document.createElement('span'); s.textContent = i + 1; if (bad.has(i + 1)) s.className = 'err'; return [s, '\n']; })); nums.scrollTop = code.scrollTop; };
  code.addEventListener('input', () => { bad.clear(); draw(); }); code.addEventListener('scroll', () => { nums.scrollTop = code.scrollTop; }); draw();
  document.querySelectorAll('.prob[data-line]').forEach(b => b.onclick = () => { const l = code.value.split('\n'), n = +b.dataset.line, a = l.slice(0, n - 1).join('\n').length + (n > 1 ? 1 : 0); code.focus(); code.setSelectionRange(a, a + (l[n - 1] || '').length); code.scrollTop = Math.max(0, (n - 6) * 26); });
  let dirty = false; code.addEventListener('input', () => { dirty = true; }); code.form.addEventListener('submit', () => { dirty = false; }); addEventListener('beforeunload', e => { if (dirty) e.preventDefault(); });
})();
(() => {
  const form = document.getElementById('ask'); if (!form) return;
  const $ = id => document.getElementById(id), box = form.elements.text, mic = $('mic'), gram = $('gram');
  const el = (t, c, x) => { const e = document.createElement(t); if (c) e.className = c; e.textContent = x; return e; };
  const chip = (k, v) => { const s = el('span', 'slot', ''); s.append(el('small', '', k), v); return s; };
  const show = d => {
    $('reading').hidden = false; $('words').replaceChildren(...(d.tokens || (d.text || '').split(/\s+/).map(w => ({ word: w }))).map(t => { const s = el('span', t.note === 'extra' ? 'extra' : t.slot ? 's' : '', ''); s.append(el('b', '', t.word), el('small', '', t.note === 'extra' ? 'ignored' : (t.slot || '') + (t.note ? (t.slot ? ', ' : '') + 'read as ' + t.note : ''))); return s; }));
    $('intent').textContent = d.error && !d.status ? d.error : d.intent ? `${d.intent}, ${Math.round(d.confidence * 100)}%` : 'Not recognised'; $('speech').textContent = d.speech || (d.status === 'failed' ? d.error : ''); $('slots').replaceChildren(...Object.entries(d.slots || {}).map(([k, v]) => chip(k, v)));
    const { tokens, ...rest } = d; $('json').textContent = JSON.stringify(rest, null, 2);
  };
  const send = async (t, aloud) => { if (!(t = t.trim())) return; box.value = t; try { const d = await (await fetch('/app/hear', { method: 'POST', headers: { accept: 'application/json' }, body: new URLSearchParams({ text: t, grammar: gram.value }) })).json(); show(d); if (aloud && d.speech && window.speechSynthesis) { const u = new SpeechSynthesisUtterance(d.speech); u.lang = gram.selectedOptions[0].dataset.lang; speechSynthesis.speak(u); } } catch { show({ error: 'The server cannot be reached.' }); } };
  form.addEventListener('submit', e => { e.preventDefault(); send(box.value); box.select(); });
  document.querySelectorAll('.try').forEach(b => b.onclick = () => send(b.textContent));
  window.live?.addEventListener('command', e => { const d = JSON.parse(e.data), r = document.createElement('tr'), c = () => r.insertCell(); let x = c(); x.append(d.text, document.createElement('br'), el('small', '', (d.site ? d.site + ', ' : '') + 'just now')); x = c(); if (d.intent) x.append(el('b', '', d.intent), ' ', el('small', '', Math.round(d.confidence * 100) + '%')); else x.textContent = '–'; x = c(); Object.entries(d.slots).forEach(([k, v]) => x.append(chip(k, v))); c().textContent = d.speech || ''; c().append(el('span', 'tag t-' + d.status, d.status[0].toUpperCase() + d.status.slice(1))); const t = $('recent').tBodies[0]; t.querySelector('.empty')?.parentNode.remove(); t.rows[0].after(r); while (t.rows.length > 9) t.deleteRow(-1); });
  const Rec = window.SpeechRecognition || window.webkitSpeechRecognition; if (!Rec) { mic.disabled = true; mic.title = 'This browser has no speech recognition'; return; }
  let rec = null; mic.onclick = () => { if (rec) { rec.stop(); return; } rec = new Rec(); rec.lang = gram.selectedOptions[0].dataset.lang; rec.interimResults = true; rec.onresult = e => { const x = e.results[e.results.length - 1]; box.value = x[0].transcript; if (x.isFinal) send(x[0].transcript, true); }; rec.onerror = e => { if (e.error === 'not-allowed') show({ error: 'The microphone is blocked in this browser.' }); }; rec.onend = () => { rec = null; mic.classList.remove('on'); }; mic.classList.add('on'); rec.start(); };
})();
