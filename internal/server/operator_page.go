package server

import "net/http"

// operatorConsolePage is the whole interface a desktop coordinator gets.
//
// Served as one self-contained document rather than as a route in the admin
// SPA, because the point is that this person never loads the console: shipping
// them the same bundle would put the administrator's screens one URL guess
// away, and the bundle would fail its own API calls anyway since an operator
// token does not authorise them.
//
// It polls rather than streams. The list is small, the data changes on a human
// timescale, and a page that reconnects a WebSocket is a page with more failure
// modes than the one problem it is here to solve.
const operatorConsolePage = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>桌面管理</title>
<style>
 :root { color-scheme: light dark }
 * { box-sizing: border-box }
 body { margin:0; padding:1.5rem;
        font:15px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;
        background:#f6f7f9; color:#1f2328 }
 header { display:flex; align-items:baseline; gap:1rem; flex-wrap:wrap; margin-bottom:1rem }
 h1 { margin:0; font-size:1.35rem }
 .meta { color:#57606a; font-size:.9rem }
 table { width:100%; border-collapse:collapse; background:#fff; border-radius:8px; overflow:hidden }
 th,td { padding:.6rem .8rem; text-align:left; border-bottom:1px solid #eaeef2; white-space:nowrap }
 th { background:#f6f8fa; font-weight:600; font-size:.85rem; color:#57606a }
 tr:last-child td { border-bottom:none }
 .badge { display:inline-block; border-radius:999px; padding:2px 9px; font-size:.8rem; font-weight:600 }
 .in-use { background:#dbeafe; color:#1d4ed8 }
 .idle { color:#8c959f }
 .running { background:#dcfce7; color:#15803d }
 .other { background:#fef3c7; color:#b45309 }
 button { padding:.35rem .9rem; border-radius:6px; border:1px solid #d0d7de;
          background:#fff; color:#1f2328; cursor:pointer; font-size:.85rem }
 button:hover:not(:disabled) { background:#f3f4f6 }
 button:disabled { opacity:.5; cursor:default }
 #msg { margin:.75rem 0; min-height:1.4em; color:#1d4ed8; font-size:.9rem }
 .filters { display:flex; gap:.5rem; margin:.5rem 0 1rem }
 .filters button { font-size:.85rem }
 .filters button[aria-pressed="true"] { background:#1d4ed8; border-color:#1d4ed8; color:#fff }
 .ip { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:.85rem; color:#57606a }
 @media (prefers-color-scheme: dark) {
   body { background:#0d1117; color:#e6edf3 }
   table { background:#161b22 } th { background:#161b22; color:#9198a1 }
   th,td { border-color:#30363d }
   .meta { color:#9198a1 }
   button { background:#21262d; border-color:#30363d; color:#e6edf3 }
   button:hover:not(:disabled) { background:#30363d }
   .filters button[aria-pressed="true"] { background:#1d4ed8; border-color:#1d4ed8; color:#fff }
   .ip { color:#9198a1 }
 }
</style>
</head>
<body>
<header>
  <h1>桌面管理</h1>
  <span class="meta" id="summary">加载中…</span>
</header>
<div class="filters" role="group" aria-label="筛选">
  <button data-filter="all" aria-pressed="true" type="button">全部</button>
  <button data-filter="inuse" aria-pressed="false" type="button">仅使用中</button>
  <button data-filter="idle" aria-pressed="false" type="button">仅空闲</button>
</div>
<div id="msg"></div>
<table>
  <thead><tr><th>桌面</th><th>状态</th><th>使用情况</th><th>已连接</th><th>来源</th><th>操作</th></tr></thead>
  <tbody id="rows"></tbody>
</table>
<script>
(function () {
  var rows = document.getElementById('rows');
  var summary = document.getElementById('summary');
  var msg = document.getElementById('msg');
  var busy = {};
  var filter = 'all';
  var latest = [];

  function minutesSince(iso) {
    if (!iso) return '';
    var m = Math.max(0, Math.round((Date.now() - Date.parse(iso)) / 60000));
    if (m < 1) return '刚刚';
    if (m < 60) return m + ' 分钟';
    return Math.floor(m / 60) + ' 小时 ' + (m % 60) + ' 分';
  }

  function render(list) {
    latest = list;
    var inUse = list.filter(function (d) { return d.inUse; }).length;
    // The counts always describe everything, not the current filter: an
    // operator narrowing to one group still needs to know the whole picture.
    summary.textContent = list.length + ' 台 · 使用中 ' + inUse + ' · 空闲 ' + (list.length - inUse);
    var shown = list.filter(function (d) {
      return filter === 'all' || (filter === 'inuse' ? d.inUse : !d.inUse);
    });
    rows.innerHTML = '';
    shown.forEach(function (d) {
      var tr = document.createElement('tr');

      var name = document.createElement('td');
      name.textContent = d.name;
      tr.appendChild(name);

      var phase = document.createElement('td');
      var pb = document.createElement('span');
      pb.className = 'badge ' + (d.phase === 'Running' ? 'running' : 'other');
      pb.textContent = d.phase || '未知';
      phase.appendChild(pb);
      tr.appendChild(phase);

      var use = document.createElement('td');
      var ub = document.createElement('span');
      ub.className = d.inUse ? 'badge in-use' : 'idle';
      ub.textContent = d.inUse ? '使用中' : '空闲';
      use.appendChild(ub);
      tr.appendChild(use);

      var since = document.createElement('td');
      since.textContent = d.inUse ? minutesSince(d.startedAt) : '—';
      tr.appendChild(since);

      var from = document.createElement('td');
      from.className = 'ip';
      from.textContent = d.inUse ? (d.clientIp || '未知') : '—';
      tr.appendChild(from);

      var act = document.createElement('td');
      var btn = document.createElement('button');
      btn.textContent = busy[d.name] ? '重启中…' : '重启';
      btn.disabled = !!busy[d.name];
      btn.onclick = function () { restart(d.name, d.inUse); };
      act.appendChild(btn);
      tr.appendChild(act);

      rows.appendChild(tr);
    });
  }

  function restart(name, inUse) {
    // Restarting drops whoever is on it, so an occupied desktop asks first.
    if (inUse && !confirm(name + ' 正在被使用，重启会断开对方。确定吗？')) return;
    busy[name] = true;
    msg.textContent = '正在重启 ' + name + '…';
    fetch('desktops/' + encodeURIComponent(name) + '/restart', {
      method: 'POST',
      headers: { 'X-Requested-With': 'operator-console' }
    }).then(function (r) {
      if (!r.ok) throw new Error(String(r.status));
      msg.textContent = name + ' 已重启，约十几秒后恢复。';
    }).catch(function () {
      msg.textContent = name + ' 重启失败，请稍后重试。';
    }).then(function () {
      delete busy[name];
      load();
    });
  }

  function load() {
    fetch('desktops', { headers: { 'X-Requested-With': 'operator-console' } })
      .then(function (r) {
        if (r.status === 401 || r.status === 403) {
          document.body.innerHTML =
            '<h1>管理链接已失效</h1><p>请向管理员索取新的管理链接。</p>';
          throw new Error('unauthorised');
        }
        return r.json();
      })
      .then(function (body) { render((body && body.data) || []); })
      .catch(function () {});
  }

  Array.prototype.forEach.call(document.querySelectorAll('.filters button'), function (btn) {
    btn.onclick = function () {
      filter = btn.getAttribute('data-filter');
      Array.prototype.forEach.call(document.querySelectorAll('.filters button'), function (other) {
        other.setAttribute('aria-pressed', String(other === btn));
      });
      // Re-render from what is already held so the view changes immediately
      // rather than waiting out the poll.
      render(latest);
    };
  });

  load();
  setInterval(load, 5000);
})();
</script>
</body>
</html>
`

func writeOperatorConsolePage(writer http.ResponseWriter) {
	setNoStore(writer)
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write([]byte(operatorConsolePage))
}

// operatorLinkRequiredPage is what someone sees when they open the coordinator
// console's bare path without having redeemed a link in that browser.
//
// Distinct from the expiry page on purpose. The overwhelmingly common cause is
// bookmarking the address after being sent the signed link, and telling that
// person their access expired sends them to ask for a replacement they do not
// need.
const operatorLinkRequiredPage = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>需要管理链接</title>
<style>
 :root { color-scheme: light dark }
 body { margin:0; min-height:100vh; display:flex; align-items:center; justify-content:center;
        font:16px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;
        background:#f6f7f9; color:#1f2328 }
 main { max-width:34rem; padding:2.5rem; text-align:center }
 h1 { margin:0 0 .75rem; font-size:1.5rem; font-weight:600 }
 p { margin:.5rem 0; color:#57606a }
 code { background:#eaeef2; padding:.1rem .35rem; border-radius:4px; font-size:.9em }
 .hint { margin-top:1.5rem; font-size:.875rem; color:#8c959f }
 @media (prefers-color-scheme: dark) {
   body { background:#0d1117; color:#e6edf3 }
   p { color:#9198a1 } .hint { color:#6e7681 } code { background:#21262d }
 }
</style>
</head>
<body>
<main>
  <h1>需要用管理链接打开</h1>
  <p>这个地址要先通过管理员发给你的完整链接进入一次。</p>
  <p>完整链接形如 <code>/ops/&lt;名称&gt;?t=...</code>，打开一次之后这个地址才能直接访问。</p>
  <p class="hint">Open the signed management link first.</p>
</main>
</body>
</html>
`

func writeOperatorLinkRequiredPage(writer http.ResponseWriter) {
	setNoStore(writer)
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(http.StatusForbidden)
	_, _ = writer.Write([]byte(operatorLinkRequiredPage))
}
