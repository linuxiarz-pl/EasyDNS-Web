/* EasyDNS UI progressive enhancements. No secrets, auth state or API tokens in JS. */
(() => {
  'use strict';
  document.querySelectorAll('.notice-dismiss').forEach(el => el.addEventListener('click', () => el.closest('.notice')?.remove()));
  // Strict CSP disallows inline onchange handlers. The server selector
  // submits the CSRF-protected form immediately on selection change.
  document.querySelectorAll('select[data-switch-server]').forEach(select => {
    select.addEventListener('change', () => {
      if (!select.form || !select.value) return;
      if (typeof select.form.requestSubmit === 'function') select.form.requestSubmit();
      else select.form.submit();
    });
  });
  // DNSSEC exclusion is applied server-side, before pagination. Submit the
  // current record filters without resetting name/type choices.
  document.querySelectorAll('input[data-record-filter-toggle]').forEach(input => {
    input.addEventListener('change', () => {
      if (!input.form) return;
      if (typeof input.form.requestSubmit === 'function') input.form.requestSubmit();
      else input.form.submit();
    });
  });
  // Toggle API-owned feeds with the existing CSRF-protected POST endpoint.
  document.querySelectorAll('input[data-source-toggle]').forEach(input => {
    input.addEventListener('change', () => {
      if (!input.form) return;
      input.disabled = true;
      if (typeof input.form.requestSubmit === 'function') input.form.requestSubmit();
      else input.form.submit();
    });
  });
  const drawBars = root => root.querySelectorAll('.bar-fill[data-count]').forEach(bar => {
    const count = Number(bar.dataset.count), total = Number(bar.dataset.total);
    const ratio = Number.isFinite(count) && Number.isFinite(total) && total > 0 ? 100 * count / total : 0;
    bar.style.width = Math.max(0, Math.min(100, ratio)) + '%';
    bar.title = ratio.toFixed(1) + '% of total';
  });
  drawBars(document);
  // Parts that refresh by themselves: load the same page again and take that
  // part from it. Not while the tab is hidden or someone is using the part.
  document.querySelectorAll('[data-live]').forEach(part => {
    let busy = false;
    const timer = setInterval(async () => {
      if (busy || document.hidden || part.contains(document.activeElement)) return;
      busy = true;
      try {
        const r = await fetch(location.pathname + location.search.replace(/([?&])notice=[^&]*/, '$1'), {credentials: 'same-origin'});
        if (r.redirected) { clearInterval(timer); location.reload(); return; } // signed out
        if (!r.ok) return;
        const fresh = new DOMParser().parseFromString(await r.text(), 'text/html').querySelector('[data-live]');
        if (fresh && !part.contains(document.activeElement)) { part.replaceChildren(...fresh.childNodes); drawBars(part); }
      } catch { /* the next round tries again */ } finally { busy = false; }
    }, Number(part.dataset.live) * 1000);
  });
  // Zone editor: changes collect on the page and are sent together. Without
  // JavaScript the same links open the full-page forms.
  // Switching the theme keeps the page, so unsaved record changes survive.
  const themeForm = document.querySelector('[data-theme-switch]');
  themeForm?.addEventListener('submit', e => {
    e.preventDefault();
    const next = themeForm.elements.theme, value = next.value;
    fetch(themeForm.action, {method: 'POST', body: new URLSearchParams(new FormData(themeForm)), redirect: 'manual'}).catch(() => {});
    document.documentElement.dataset.bsTheme = value;
    document.querySelector('meta[name=color-scheme]').content = value;
    document.querySelector('meta[name=theme-color]').content = getComputedStyle(document.documentElement).getPropertyValue('--ground').trim();
    next.value = value === 'dark' ? 'light' : 'dark';
    themeForm.querySelector('button').textContent = value === 'dark' ? 'Light theme' : 'Dark theme';
    document.dispatchEvent(new Event('themechange'));
  });
  const pending = document.querySelector('[data-zone-edit]');
  if (pending) {
    const FIELDS = ['name', 'ttl', 'type', 'data'];
    const types = [...document.getElementById('record-types').content.querySelectorAll('option')].map(o => o.textContent);
    const body = document.querySelector('.records tbody');
    const form = pending.querySelector('form');
    const rows = [];
    let sending = false;
    const el = (tag, props, ...kids) => { const e = Object.assign(document.createElement(tag), props); e.append(...kids); return e; };
    const same = (a, b) => FIELDS.every(k => String(a[k]) === String(b[k]));
    const line = r => `${r.name} ${r.ttl} ${r.type} ${r.data}`;
    const change = s => {
      if (s.deleted) return {op: 'delete', id: s.id, ...s.before, ttl: Number(s.before.ttl)};
      if (!s.after) return null;
      return {op: s.id ? 'update' : 'add', ...(s.id ? {id: s.id} : {}), ...s.after, ttl: Number(s.after.ttl)};
    };
    const link = (text, label, run) => { const b = el('button', {type: 'button', className: 'link-button', textContent: text}); b.setAttribute('aria-label', label); b.addEventListener('click', run); return b; };
    const summary = () => {
      const list = rows.map(change).filter(Boolean);
      pending.hidden = !list.length;
      pending.querySelector('[data-pending-title]').textContent = list.length === 1 ? '1 unsaved change' : `${list.length} unsaved changes`;
      pending.querySelector('[data-pending-save]').textContent = list.length === 1 ? 'Save change' : `Save ${list.length} changes`;
      pending.querySelector('[data-pending-diff]').replaceChildren(...rows.filter(change).flatMap(s => {
        const out = [];
        if (s.before) out.push(el('del', {textContent: `- ${line(s.before)}\n`}));
        if (s.after && !s.deleted) out.push(el('ins', {textContent: `+ ${line(s.after)}\n`}));
        return out;
      }));
      const ttl = Math.max(0, ...rows.filter(s => s.before && change(s)).map(s => Number(s.before.ttl)));
      pending.querySelector('[data-pending-note]').textContent = ttl ? `Resolvers may keep the old answer for up to ${ttl >= 3600 ? +(ttl / 3600).toFixed(1) + ' h' : ttl >= 60 ? Math.round(ttl / 60) + ' min' : ttl + ' s'}.` : '';
      form.elements.changes.value = JSON.stringify(list);
      return list;
    };
    const paint = s => {
      const now = s.after || s.before, label = `${now.name} ${now.type}`;
      s.row.className = s.deleted ? 'is-changed is-deleted' : change(s) ? 'is-changed' : '';
      const cells = FIELDS.map(k => {
        const cell = el(k === 'name' ? 'th' : 'td', {});
        if (k === 'name') cell.scope = 'row';
        if (s.before && s.after && !s.deleted && String(s.before[k]) !== String(s.after[k])) cell.append(el('s', {textContent: s.before[k]}), ' ');
        cell.append(now[k]);
        return cell;
      });
      const acts = el('td', {className: 'record-actions'});
      if (!s.deleted) acts.append(link('Edit', `Edit ${label}`, () => edit(s)), ' ');
      if (change(s)) acts.append(link('Undo', `Undo change to ${label}`, () => { if (s.id) { s.after = null; s.deleted = false; paint(s); } else drop(s); summary(); }));
      else acts.append(link('Delete', `Delete ${label}`, () => { s.deleted = true; paint(s); summary(); s.row.querySelector('button').focus(); }));
      s.row.replaceChildren(...cells, acts);
    };
    const drop = s => { rows.splice(rows.indexOf(s), 1); s.row.remove(); };
    const edit = s => {
      const now = s.after || s.before || {name: '', ttl: '3600', type: 'A', data: ''};
      const inputs = {};
      s.row.className = 'is-changed is-open';
      const cells = FIELDS.map(k => {
        const input = k === 'type' ? el('select', {className: 'field'}, ...types.map(t => el('option', {textContent: t}))) : el('input', {className: 'field', required: true});
        if (k === 'ttl') { input.type = 'number'; input.min = 0; input.max = 4294967295; }
        if (k === 'name') input.placeholder = '@ or www';
        input.value = now[k];
        input.setAttribute('aria-label', {name: 'Name', ttl: 'TTL in seconds', type: 'Type', data: 'Value'}[k]);
        inputs[k] = input;
        return el('td', {}, input);
      });
      s.close = keep => {
        if (keep) {
          for (const k of FIELDS) if (!inputs[k].reportValidity()) return false;
          const next = Object.fromEntries(FIELDS.map(k => [k, inputs[k].value.trim()]));
          if (!next.name || !next.data) { inputs[next.name ? 'data' : 'name'].focus(); return false; }
          s.after = s.before && same(s.before, next) ? null : next;
        }
        s.close = null;
        if (!s.before && !s.after) drop(s); else paint(s);
        summary();
        return true;
      };
      const done = keep => { if (s.close(keep)) (s.row.isConnected ? s.row.querySelector('button') : document.querySelector('[data-add]'))?.focus(); };
      s.row.replaceChildren(...cells, el('td', {className: 'record-actions'}, link('Done', 'Keep this change', () => done(true)), ' ', link('Cancel', 'Cancel editing', () => done(false))));
      s.row.onkeydown = e => { if (!s.close) return; if (e.key === 'Enter' && e.target.matches('.field')) { e.preventDefault(); done(true); } if (e.key === 'Escape') done(false); };
      inputs[s.before ? 'data' : 'name'].focus();
    };
    const add = () => {
      const s = {id: '', before: null, after: null, deleted: false, row: el('tr', {})};
      rows.push(s);
      body.append(s.row);
      return s;
    };
    body.querySelectorAll('tr[data-id]').forEach(row => {
      const d = row.dataset, s = {id: d.id, row, after: null, deleted: false, before: {name: d.name, ttl: d.ttl, type: d.type, data: row.querySelector('.rdata [data-value]').textContent}};
      if (!row.querySelector('[data-edit]') || !types.includes(d.type)) return;
      rows.push(s);
      const plain = e => !(e.ctrlKey || e.metaKey || e.shiftKey);
      row.querySelector('[data-edit]').addEventListener('click', e => { if (plain(e)) { e.preventDefault(); edit(s); } });
      row.querySelector('[data-remove]').addEventListener('click', e => { if (plain(e)) { e.preventDefault(); s.deleted = true; paint(s); summary(); s.row.querySelector('button').focus(); } });
    });
    document.querySelector('[data-add]')?.addEventListener('click', e => { if (e.ctrlKey || e.metaKey || e.shiftKey) return; e.preventDefault(); edit(add()); });
    // Changes the server did not accept come back here.
    let lost = 0;
    try {
      for (const c of JSON.parse(pending.dataset.pending || '[]')) {
        const s = c.op === 'add' ? add() : rows.find(x => x.id === c.id);
        if (!s) { lost++; continue; }
        if (c.op === 'delete') s.deleted = true;
        else s.after = {name: String(c.name), ttl: String(c.ttl), type: String(c.type), data: String(c.data)};
        paint(s);
      }
    } catch (_) { /* nothing usable to restore */ }
    summary();
    if (lost) document.querySelector('.notice span')?.append(` ${lost} of them refer to records that are not on this page any more.`);
    pending.querySelector('[data-pending-discard]').addEventListener('click', () => {
      for (const s of [...rows]) { s.close = null; if (!s.id) drop(s); else if (change(s) || s.row.classList.contains('is-open')) { s.after = null; s.deleted = false; paint(s); } }
      summary();
    });
    form.addEventListener('submit', e => {
      for (const s of [...rows]) if (s.close && !s.close(true)) { e.preventDefault(); return; }
      if (!summary().length) { e.preventDefault(); return; }
      sending = true;
    });
    addEventListener('beforeunload', e => { if (!sending && rows.some(s => change(s) || s.close)) e.preventDefault(); });
  }
})();
