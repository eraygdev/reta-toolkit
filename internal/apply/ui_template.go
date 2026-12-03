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
.header { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 12px; margin-bottom: 16px; border-bottom: 1px solid var(--border); padding-bottom: 16px; }
.title { font-size: 20px; font-weight: 700; color: #fff; }
.title span { color: #d2a8ff; }
.actions { display: flex; flex-wrap: wrap; gap: 8px; }
button { background: #21262d; color: #c9d1d9; border: 1px solid var(--border); padding: 6px 14px; border-radius: 6px; font-size: 13px; font-weight: 500; cursor: pointer; transition: all 0.15s; }
button:hover { background: #30363d; border-color: #8b949e; }
button.primary { background: var(--green); border-color: var(--green-border); color: #fff; }
button.primary:hover { background: #2ea043; }
button.danger { border-color: var(--red-border); color: #ffa198; }
button.danger:hover { background: var(--red-bg); }
.toast { display: none; padding: 10px 14px; border-radius: 6px; margin-bottom: 16px; font-size: 13px; border: 1px solid var(--border); background: var(--panel); }
.toast.ok { display: block; border-color: var(--green-border); background: var(--green-bg); color: #7ee787; }
.toast.err { display: block; border-color: var(--red-border); background: var(--red-bg); color: #ffa198; }
.stats { display: flex; flex-wrap: wrap; gap: 12px; margin-bottom: 20px; }
.badge { padding: 4px 10px; border-radius: 20px; font-size: 12px; font-weight: 600; display: inline-flex; align-items: center; gap: 6px; }
.badge-green { background: var(--green-bg); color: #3fb950; border: 1px solid var(--green-border); }
.badge-yellow { background: var(--yellow-bg); color: #d29922; border: 1px solid var(--yellow-border); }
.badge-red { background: var(--red-bg); color: #f85149; border: 1px solid var(--red-border); }
.paste-box { width: 100%; height: 110px; background: var(--panel); border: 1px solid var(--border); border-radius: 6px; color: #fff; font-family: var(--font-mono); font-size: 13px; padding: 12px; margin-bottom: 16px; resize: vertical; }
.card { background: var(--panel); border: 1px solid var(--border); border-radius: 6px; margin-bottom: 16px; overflow: hidden; }
.card.green { border-color: var(--green-border); }
.card.yellow { border-color: var(--yellow-border); }
.card.red { border-color: var(--red-border); }
.card.applied { border-color: var(--border); opacity: 0.72; }
.card-head { padding: 10px 14px; display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 8px; background: rgba(0,0,0,0.15); border-bottom: 1px solid var(--border); font-size: 13px; }
.card-left { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
.card-right { display: flex; align-items: center; gap: 8px; }
.card-path a { color: #58a6ff; text-decoration: none; font-weight: 600; font-family: var(--font-mono); }
.card-path a:hover { text-decoration: underline; }
.card-reason { font-size: 12px; color: var(--dim); }
.tag { font-size: 11px; font-weight: 600; padding: 2px 7px; border-radius: 4px; background: #21262d; color: #8b949e; border: 1px solid var(--border); text-transform: uppercase; }
.tag.applied { background: var(--green-bg); color: #3fb950; border-color: var(--green-border); }
.cand-select { background: #0d1117; color: var(--text); border: 1px solid var(--border); border-radius: 4px; padding: 3px 8px; font-size: 12px; font-family: var(--font-mono); }
.card-warn { padding: 6px 14px; font-size: 12px; color: #d29922; background: var(--yellow-bg); border-bottom: 1px solid var(--border); }
.hunk-head { padding: 4px 12px; font-size: 11px; color: var(--dim); background: #12171f; border-top: 1px solid var(--border); font-family: var(--font-mono); }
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
    <button onclick="reanalyze(true)">Re-Analyze</button>
    <button onclick="applyAllGreen()" class="primary">Apply All Green</button>
    <button onclick="applySelected()" class="primary">Apply Selected</button>
    <button onclick="undo()">Undo</button>
    <button onclick="closeSession()" class="danger">Close</button>
  </div>
</div>

<div id="toast" class="toast"></div>
<textarea id="markdownInput" class="paste-box" placeholder="Paste AI response containing Find/Replace blocks here..." oninput="scheduleReanalyze()"></textarea>

<div class="stats">
  <div class="badge badge-green" id="badgeGreen">0 Exact (100%)</div>
  <div class="badge badge-yellow" id="badgeYellow">0 Near (90-99%)</div>
  <div class="badge badge-red" id="badgeRed">0 Failed / Blocked</div>
</div>

<div id="cardsList"></div>

<script>
var token = new URLSearchParams(window.location.search).get('token');
var analysisData = null;
var selectedCand = {};
var appliedMap = {};
var debounceTimer = null;

function showToast(msg, isError) {
  var el = document.getElementById('toast');
  el.textContent = msg;
  el.className = 'toast ' + (isError ? 'err' : 'ok');
}

function fetchJSON(url, opts) {
  opts = opts || {};
  opts.headers = opts.headers || {};
  opts.headers['X-Reta-Token'] = token;
  var sep = url.indexOf('?') >= 0 ? '&' : '?';
  return fetch(url + sep + 'token=' + encodeURIComponent(token), opts).then(function(res) {
    if (!res.ok) {
      return res.text().then(function(txt) {
        throw new Error(txt || ('HTTP ' + res.status));
      });
    }
    return res.json();
  });
}

function loadClipboard() {
  fetchJSON('/api/clipboard').then(function(data) {
    if (data.markdown) {
      document.getElementById('markdownInput').value = data.markdown;
      reanalyze(true);
    } else {
      showToast('Clipboard is empty.', true);
    }
  }).catch(function(err) {
    showToast('Clipboard error: ' + err.message, true);
  });
}

function scheduleReanalyze() {
  clearTimeout(debounceTimer);
  debounceTimer = setTimeout(function() { reanalyze(true); }, 200);
}

function reanalyze(resetApplied) {
  var md = document.getElementById('markdownInput').value;
  fetchJSON('/api/analyze', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ markdown: md })
  }).then(function(data) {
    if (resetApplied) {
      appliedMap = {};
      selectedCand = {};
    }
    if (data.markdown && !document.getElementById('markdownInput').value) {
      document.getElementById('markdownInput').value = data.markdown;
    }
    analysisData = data.analysis;
    render();
  }).catch(function(err) {
    showToast('Analyze failed: ' + err.message, true);
  });
}

function renderDiffLines(diff) {
  return (diff || []).map(function(d) {
    var prefix = d.type === 'del' ? '- ' : (d.type === 'add' ? '+ ' : '  ');
    var ln = d.type === 'del' ? d.old_line : (d.new_line || '');
    return '<div class="diff-line ' + d.type + '"><span class="diff-no">' + ln + '</span><span>' + prefix + escapeHtml(d.text) + '</span></div>';
  }).join('');
}

function renderRawPreview(op) {
  var html = '';
  if (op.find) {
    op.find.split('\n').forEach(function(line) {
      html += '<div class="diff-line del"><span class="diff-no"></span><span>- ' + escapeHtml(line) + '</span></div>';
    });
  }
  if (op.replace) {
    op.replace.split('\n').forEach(function(line) {
      html += '<div class="diff-line add"><span class="diff-no"></span><span>+ ' + escapeHtml(line) + '</span></div>';
    });
  }
  return html ? '<div class="diff-view">' + html + '</div>' : '';
}

function onCandidateChange(sel) {
  selectedCand[sel.dataset.id] = parseInt(sel.value, 10) || 0;
  render();
}

function render() {
  if (!analysisData) return;
  document.getElementById('badgeGreen').textContent = analysisData.summary.green + ' Exact (100%)';
  document.getElementById('badgeYellow').textContent = analysisData.summary.yellow + ' Near (90-99%)';
  document.getElementById('badgeRed').textContent = analysisData.summary.red + ' Failed / Blocked';

  var container = document.getElementById('cardsList');
  container.innerHTML = '';

  analysisData.operations.forEach(function(op) {
    var isApplied = !!appliedMap[op.id];
    var card = document.createElement('div');
    card.className = 'card ' + (isApplied ? 'applied' : op.tier);

    var cands = op.candidates || [];
    var candIdx = selectedCand[op.id] || 0;
    if (candIdx >= cands.length) candIdx = 0;
    var cand = cands[candIdx];
    var line = cand ? cand.start_line : 1;

    var editor = analysisData.editor || 'code';
    var normalizedAbs = (op.abs_path || '').replace(/\\/g, '/');
    var link = editor + '://file/' + normalizedAbs + ':' + line;

    var isChecked = !isApplied && op.tier === 'green' && op.can_apply;
    var isDisabled = isApplied || op.blocked || !op.can_apply;

    var warnHtml = '';
    if (op.warnings && op.warnings.length > 0 && !isApplied) {
      warnHtml = '<div class="card-warn">' + op.warnings.map(escapeHtml).join(' | ') + '</div>';
    }

    var selectorHtml = '';
    if (!isApplied && cands.length > 1 && op.kind !== 'replace_all') {
      selectorHtml = '<select class="cand-select" data-id="' + op.id + '" onchange="onCandidateChange(this)">' +
        cands.map(function(c, idx) {
          var scope = c.scope_name ? (' [' + c.scope_name + ']') : '';
          return '<option value="' + idx + '"' + (idx === candIdx ? ' selected' : '') + '>#' + (idx + 1) + ' L' + c.start_line + '-' + c.end_line + escapeHtml(scope) + '</option>';
        }).join('') +
      '</select>';
    }

    var diffHtml = '';
    if (!isApplied) {
      if (op.kind === 'replace_all' && cands.length > 1) {
        diffHtml = cands.map(function(c, idx) {
          return '<div class="hunk-head">Match #' + (idx + 1) + ' (L' + c.start_line + '-' + c.end_line + ')</div>' +
            '<div class="diff-view">' + renderDiffLines(c.diff) + '</div>';
        }).join('');
      } else if (cand && cand.diff) {
        diffHtml = '<div class="diff-view">' + renderDiffLines(cand.diff) + '</div>';
      } else if (op.find || op.replace) {
        diffHtml = renderRawPreview(op);
      }
    }

    var scopeTag = (cand && cand.scope_name) ? '<span class="tag">' + escapeHtml(cand.scope_name) + '</span>' : '';
    var kindTag = '<span class="tag">' + escapeHtml(op.kind.replace('_', ' ')) + '</span>';
    var statusTag = isApplied ? '<span class="tag applied">applied</span>' : '';
    var reasonText = isApplied ? 'Applied successfully (click Undo to revert).' : op.reason;
    var pathHtml = op.abs_path
      ? '<a href="' + escapeHtml(link) + '">' + escapeHtml(op.file_path) + ':' + line + '</a>'
      : '<span>' + escapeHtml(op.file_path || '(unknown)') + '</span>';

    card.innerHTML =
      '<div class="card-head">' +
        '<div class="card-left">' +
          '<input type="checkbox" id="check-' + op.id + '" data-id="' + op.id + '" ' + (isChecked ? 'checked' : '') + ' ' + (isDisabled ? 'disabled' : '') + '>' +
          '<span class="card-path">' + pathHtml + '</span>' +
          kindTag + scopeTag + statusTag +
          '<span class="card-reason">' + escapeHtml(reasonText) + '</span>' +
        '</div>' +
        '<div class="card-right">' +
          selectorHtml +
          '<strong>' + (!isApplied && op.score > 0 ? op.score + '%' : '') + '</strong>' +
        '</div>' +
      '</div>' +
      warnHtml +
      diffHtml;
    container.appendChild(card);
  });
}

function escapeHtml(str) {
  return (str || '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

function applyAllGreen() {
  if (!analysisData) return;
  var selected = {};
  analysisData.operations.forEach(function(op) {
    if (!appliedMap[op.id] && op.tier === 'green' && op.can_apply) {
      selected[op.id] = selectedCand[op.id] || 0;
    }
  });
  sendApply(selected);
}

function applySelected() {
  var selected = {};
  document.querySelectorAll('input[type="checkbox"]:checked').forEach(function(cb) {
    selected[cb.dataset.id] = selectedCand[cb.dataset.id] || 0;
  });
  sendApply(selected);
}

function sendApply(selected) {
  if (Object.keys(selected).length === 0) {
    showToast('No changes selected to apply.', true);
    return;
  }
  fetchJSON('/api/apply', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ selected: selected })
  }).then(function(res) {
    (res.applied_ids || []).forEach(function(id) {
      appliedMap[id] = true;
    });
    analysisData = res.analysis;
    render();
    showToast('Applied ' + res.applied_count + ' change(s).', false);
  }).catch(function(err) {
    showToast('Apply failed: ' + err.message, true);
  });
}

function undo() {
  fetchJSON('/api/undo', { method: 'POST' }).then(function(res) {
    appliedMap = {};
    analysisData = res.analysis;
    render();
    showToast('Restored ' + res.restored_count + ' file(s) from backup.', false);
  }).catch(function(err) {
    showToast('Undo failed: ' + err.message, true);
  });
}

function closeSession() {
  fetchJSON('/api/close', { method: 'POST' }).then(function() {
    document.body.innerHTML = '<div style="padding:48px;text-align:center;color:#c9d1d9;font-family:sans-serif;"><h2>Session closed</h2><p style="color:#8b949e;margin-top:8px;">You can close this browser tab.</p></div>';
  }).catch(function(err) {
    showToast('Close failed: ' + err.message, true);
  });
}

window.addEventListener('DOMContentLoaded', function() {
  reanalyze(false);
});
</script>
</body>
</html>`
