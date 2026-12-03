package apply

const uiHTMLTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>reta apply</title>
<style>
:root {
  --bg: #0d1117; --panel: #161b22; --border: #30363d;
  --text: #c9d1d9; --dim: #8b949e; --green: #238636;
  --green-bg: rgba(46,160,67,0.12); --green-border: #2ea043;
  --yellow: #d29922; --yellow-bg: rgba(187,128,9,0.12); --yellow-border: #bb8009;
  --red: #f85149; --red-bg: rgba(248,81,73,0.12); --red-border: #da3633;
  --font-mono: ui-monospace, SFMono-Regular, Consolas, monospace;
}
* { box-sizing: border-box; margin: 0; padding: 0; }
body { background: var(--bg); color: var(--text); font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; line-height: 1.5; padding: 24px; }
.header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 20px; border-bottom: 1px solid var(--border); padding-bottom: 16px; }
.title { font-size: 20px; font-weight: 700; color: #fff; }
.title span { color: #d2a8ff; }
.actions { display: flex; gap: 8px; }
button { background: #21262d; color: #c9d1d9; border: 1px solid var(--border); padding: 6px 14px; border-radius: 6px; font-size: 13px; font-weight: 500; cursor: pointer; transition: all 0.15s; }
button:hover { background: #30363d; border-color: #8b949e; }
button.primary { background: var(--green); border-color: var(--green-border); color: #fff; }
button.primary:hover { background: #2ea043; }
.stats { display: flex; gap: 12px; margin-bottom: 20px; }
.badge { padding: 4px 10px; border-radius: 20px; font-size: 12px; font-weight: 600; display: inline-flex; align-items: center; gap: 6px; }
.badge-green { background: var(--green-bg); color: #3fb950; border: 1px solid var(--green-border); }
.badge-yellow { background: var(--yellow-bg); color: #d29922; border: 1px solid var(--yellow-border); }
.badge-red { background: var(--red-bg); color: #f85149; border: 1px solid var(--red-border); }
.paste-box { width: 100%; height: 110px; background: var(--panel); border: 1px solid var(--border); border-radius: 6px; color: #fff; font-family: var(--font-mono); font-size: 13px; padding: 12px; margin-bottom: 20px; resize: vertical; }
.card { background: var(--panel); border: 1px solid var(--border); border-radius: 6px; margin-bottom: 16px; overflow: hidden; }
.card.green { border-color: var(--green-border); }
.card.yellow { border-color: var(--yellow-border); }
.card.red { border-color: var(--red-border); }
.card-head { padding: 10px 14px; display: flex; justify-content: space-between; align-items: center; background: rgba(0,0,0,0.15); border-bottom: 1px solid var(--border); font-size: 13px; }
.card-left { display: flex; align-items: center; gap: 10px; }
.card-path a { color: #58a6ff; text-decoration: none; font-weight: 600; font-family: var(--font-mono); }
.card-path a:hover { text-decoration: underline; }
.card-reason { font-size: 12px; color: var(--dim); }
.diff-view { font-family: var(--font-mono); font-size: 12px; background: #0b0e14; overflow-x: auto; padding: 8px 0; }
.diff-line { display: flex; padding: 1px 12px; white-space: pre-wrap; word-break: break-all; }
.diff-line.del { background: rgba(248,81,73,0.15); color: #ffa198; }
.diff-line.add { background: rgba(46,160,67,0.18); color: #7ee787; }
.diff-line.equal { color: #6e7681; }
.diff-no { width: 44px; flex-shrink: 0; text-align: right; margin-right: 12px; user-select: none; color: #484f58; }
</style>
</head>
<body>
<div class="header">
  <div class="title">reta <span>apply</span></div>
  <div class="actions">
    <button onclick="loadClipboard()">Load from Clipboard</button>
    <button onclick="reanalyze()">Re-Analyze</button>
    <button onclick="applyAllGreen()" class="primary">Apply All Green</button>
    <button onclick="applySelected()" class="primary">Apply Selected</button>
    <button onclick="undo()">Undo</button>
  </div>
</div>

<textarea id="markdownInput" class="paste-box" placeholder="Paste AI response containing Find/Replace blocks here..." oninput="reanalyze()"></textarea>

<div class="stats">
  <div class="badge badge-green" id="badgeGreen">0 Exact (100%)</div>
  <div class="badge badge-yellow" id="badgeYellow">0 Near (90-99%)</div>
  <div class="badge badge-red" id="badgeRed">0 Failed / Blocked</div>
</div>

<div id="cardsList"></div>

<script>
var token = new URLSearchParams(window.location.search).get('token');
var analysisData = null;

function fetchJSON(url, opts) {
  opts = opts || {};
  opts.headers = opts.headers || {};
  opts.headers['X-Reta-Token'] = token;
  var sep = url.indexOf('?') >= 0 ? '&' : '?';
  return fetch(url + sep + 'token=' + token, opts).then(function(res) {
    return res.json();
  });
}

function loadClipboard() {
  fetchJSON('/api/clipboard').then(function(data) {
    if (data.markdown) {
      document.getElementById('markdownInput').value = data.markdown;
      reanalyze();
    }
  });
}

function reanalyze() {
  var md = document.getElementById('markdownInput').value;
  fetchJSON('/api/analyze', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ markdown: md })
  }).then(function(data) {
    analysisData = data.analysis;
    render();
  });
}

function render() {
  if (!analysisData) return;
  document.getElementById('badgeGreen').textContent = analysisData.summary.green + ' Exact (100%)';
  document.getElementById('badgeYellow').textContent = analysisData.summary.yellow + ' Near (90-99%)';
  document.getElementById('badgeRed').textContent = analysisData.summary.red + ' Failed / Blocked';

  var container = document.getElementById('cardsList');
  container.innerHTML = '';

  analysisData.operations.forEach(function(op) {
    var card = document.createElement('div');
    card.className = 'card ' + op.tier;
    
    var editor = analysisData.editor || 'code';
    var cand = op.candidates && op.candidates[0];
    var line = cand ? cand.start_line : 1;
    var link = editor + '://file/' + op.abs_path + ':' + line;

    var isChecked = op.tier === 'green';
    var isDisabled = op.blocked || !op.can_apply;

    var diffHtml = '';
    if (cand && cand.diff) {
      diffHtml = '<div class="diff-view">' + cand.diff.map(function(d) {
        var prefix = d.type === 'del' ? '- ' : (d.type === 'add' ? '+ ' : '  ');
        var ln = d.type === 'del' ? d.old_line : (d.new_line || '');
        return '<div class="diff-line ' + d.type + '"><span class="diff-no">' + ln + '</span><span>' + prefix + escapeHtml(d.text) + '</span></div>';
      }).join('') + '</div>';
    }

    card.innerHTML = 
      '<div class="card-head">' +
        '<div class="card-left">' +
          '<input type="checkbox" id="check-' + op.id + '" data-id="' + op.id + '" ' + (isChecked ? 'checked' : '') + ' ' + (isDisabled ? 'disabled' : '') + '>' +
          '<span class="card-path"><a href="' + link + '">' + escapeHtml(op.file_path) + ':' + line + '</a></span>' +
          '<span class="card-reason">' + escapeHtml(op.reason) + '</span>' +
        '</div>' +
        '<div><strong>' + (op.score > 0 ? op.score + '%' : '') + '</strong></div>' +
      '</div>' +
      diffHtml;
    container.appendChild(card);
  });
}

function escapeHtml(str) {
  return (str || '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

function applyAllGreen() {
  var selected = {};
  analysisData.operations.forEach(function(op) {
    if (op.tier === 'green' && op.can_apply) {
      selected[op.id] = 0;
    }
  });
  sendApply(selected);
}

function applySelected() {
  var selected = {};
  document.querySelectorAll('input[type="checkbox"]:checked').forEach(function(cb) {
    selected[cb.dataset.id] = 0;
  });
  sendApply(selected);
}

function sendApply(selected) {
  fetchJSON('/api/apply', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ selected: selected })
  }).then(function(res) {
    analysisData = res.analysis;
    render();
    alert('Successfully applied ' + res.applied_count + ' change(s).');
  });
}

function undo() {
  fetchJSON('/api/undo', { method: 'POST' }).then(function(res) {
    analysisData = res.analysis;
    render();
    alert('Undone ' + res.restored_count + ' file(s).');
  });
}

window.addEventListener('DOMContentLoaded', function() {
  reanalyze();
});
</script>
</body>
</html>`
