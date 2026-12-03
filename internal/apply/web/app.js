var ANALYZE_DEBOUNCE_MS = 200;
var COLLAPSE_THRESHOLD_LINES = 10;
var COLLAPSED_HEAD_LINES = 8;
var SELECTION_SCROLL_EDGE_PX = 28;
var SELECTION_SCROLL_MAX_STEP_PX = 24;
var WHEEL_LINE_HEIGHT_PX = 20;
var DRAG_THRESHOLD_PX = 4;

var token = new URLSearchParams(window.location.search).get("token");
var analysisData = null;
var selectedCand = {};
var checkedMap = {};
var expandedMap = {};
var appliedMap = {};
var activeFilter = null;
var debounceTimer = null;
var isBusy = false;
var suppressExpandClick = false;
var dragScrollState = {
  container: null,
  startX: 0,
  hasDragged: false,
  speedX: 0,
  rafId: 0,
};

function showToast(msg, variant) {
  var el = document.getElementById("toast");
  var cls = variant;
  if (variant === true) cls = "err";
  if (!variant) cls = "ok";
  el.textContent = msg;
  el.className = "toast " + cls;
}

function escapeHtml(str) {
  return (str || "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function fetchJSON(url, opts) {
  opts = opts || {};
  opts.headers = opts.headers || {};
  opts.headers["X-Reta-Token"] = token;
  var sep = url.indexOf("?") >= 0 ? "&" : "?";
  return fetch(url + sep + "token=" + encodeURIComponent(token), opts).then(
    function (res) {
      if (!res.ok) {
        return res.text().then(function (txt) {
          throw new Error(txt || "HTTP " + res.status);
        });
      }
      return res.json();
    },
  );
}

function setBusy(busy, targetBtn, busyLabel) {
  isBusy = busy;
  var lockIDs = [
    "clipboardBtn",
    "reanalyzeBtn",
    "undoBtn",
    "applyAllBtn",
    "applySelectedBtn",
  ];
  lockIDs.forEach(function (id) {
    var btn = document.getElementById(id);
    if (!btn) return;
    if (busy) {
      if (!btn.dataset.origLabel) {
        btn.dataset.origLabel = btn.textContent;
      }
      btn.disabled = true;
    } else {
      if (btn.dataset.origLabel) {
        btn.textContent = btn.dataset.origLabel;
        delete btn.dataset.origLabel;
      }
      btn.disabled = false;
    }
  });

  document.querySelectorAll(".btn-apply-one").forEach(function (btn) {
    if (busy) {
      btn.disabled = true;
    }
  });

  if (busy && targetBtn && busyLabel) {
    if (!targetBtn.dataset.origLabel) {
      targetBtn.dataset.origLabel = targetBtn.textContent;
    }
    targetBtn.textContent = busyLabel;
  }

  if (!busy) {
    render();
  }
}

function loadClipboard() {
  if (isBusy) return;
  var btn = document.getElementById("clipboardBtn");
  setBusy(true, btn, "Loading...");
  fetchJSON("/api/clipboard")
    .then(function (data) {
      if (data.markdown) {
        document.getElementById("markdownInput").value = data.markdown;
        setBusy(false);
        reanalyze(true);
        return;
      }
      setBusy(false);
      showToast("Clipboard is empty.", "warn");
    })
    .catch(function (err) {
      setBusy(false);
      showToast("Clipboard error: " + err.message, "err");
    });
}

function scheduleReanalyze() {
  clearTimeout(debounceTimer);
  debounceTimer = setTimeout(function () {
    reanalyze(true);
  }, ANALYZE_DEBOUNCE_MS);
}

function reanalyze(resetState) {
  if (isBusy) return;
  var btn = document.getElementById("reanalyzeBtn");
  var md = document.getElementById("markdownInput").value;
  setBusy(true, btn, "Analyzing...");
  fetchJSON("/api/analyze", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ markdown: md }),
  })
    .then(function (data) {
      if (resetState) {
        appliedMap = {};
        selectedCand = {};
        checkedMap = {};
        expandedMap = {};
      }
      if (data.markdown && !document.getElementById("markdownInput").value) {
        document.getElementById("markdownInput").value = data.markdown;
      }
      analysisData = data.analysis;
      setBusy(false);
    })
    .catch(function (err) {
      setBusy(false);
      showToast("Analyze failed: " + err.message, "err");
    });
}

function toggleTierFilter(tier) {
  activeFilter = activeFilter === tier ? null : tier;
  render();
}

function clearTierFilter() {
  activeFilter = null;
  render();
}

function getVisibleOps() {
  if (!analysisData) return [];
  return analysisData.operations.filter(function (op) {
    return !activeFilter || op.tier === activeFilter;
  });
}

function getTierBadge(op, isApplied) {
  if (isApplied) {
    return { cls: "applied", text: "✓ Applied" };
  }
  if (op.tier === "blue") {
    return { cls: "blue", text: "✓ Already Applied" };
  }
  if (op.tier === "green") {
    return { cls: "green", text: "✓ Exact Match" };
  }
  if (op.tier === "yellow") {
    return { cls: "yellow", text: "~ Near Match" };
  }
  if (op.score > 0 && !op.blocked) {
    return { cls: "red", text: "! Low Match" };
  }
  if (op.has_elision) {
    return { cls: "red", text: "✕ Blocked" };
  }
  return { cls: "red", text: "✕ No Match" };
}

function buildDiffRows(op, cand, cands) {
  var rows = [];
  if (op.kind === "replace_all" && cands.length > 1) {
    cands.forEach(function (c, idx) {
      rows.push({
        kind: "hunk",
        text:
          "Match #" + (idx + 1) + " (L" + c.start_line + "-" + c.end_line + ")",
      });
      (c.diff || []).forEach(function (d) {
        rows.push({
          kind: "line",
          type: d.type,
          lineNo: d.type === "del" ? d.old_line : d.new_line || "",
          text: d.text,
        });
      });
    });
    return rows;
  }

  if (cand && cand.diff) {
    cand.diff.forEach(function (d) {
      rows.push({
        kind: "line",
        type: d.type,
        lineNo: d.type === "del" ? d.old_line : d.new_line || "",
        text: d.text,
      });
    });
    return rows;
  }

  if (op.find) {
    op.find.split("\n").forEach(function (line, idx) {
      rows.push({ kind: "line", type: "del", lineNo: idx + 1, text: line });
    });
  }
  if (op.replace) {
    op.replace.split("\n").forEach(function (line, idx) {
      rows.push({ kind: "line", type: "add", lineNo: idx + 1, text: line });
    });
  }
  return rows;
}

function renderDiffRow(row) {
  if (row.kind === "hunk") {
    return '<div class="hunk-head">' + escapeHtml(row.text) + "</div>";
  }
  var prefix = row.type === "del" ? "- " : row.type === "add" ? "+ " : "  ";
  return (
    '<div class="diff-line ' +
    row.type +
    '"><span class="diff-no">' +
    row.lineNo +
    "</span><span>" +
    prefix +
    escapeHtml(row.text) +
    "</span></div>"
  );
}

function renderDiffInner(op, rows, isExpanded) {
  var lineRows = rows.filter(function (r) {
    return r.kind === "line";
  });
  var totalLines = lineRows.length;

  if (rows.length <= COLLAPSE_THRESHOLD_LINES) {
    return (
      '<div class="diff-view"><div class="diff-lines">' +
      rows.map(renderDiffRow).join("") +
      "</div></div>"
    );
  }

  if (isExpanded) {
    return (
      '<div class="diff-view"><div class="diff-lines">' +
      rows.map(renderDiffRow).join("") +
      "</div></div>" +
      '<div class="diff-toggle-hint">Click code to collapse (' +
      totalLines +
      " lines)</div>"
    );
  }

  var headRows = rows.slice(0, COLLAPSED_HEAD_LINES);
  var tailRow =
    lineRows.length > 0 ? lineRows[lineRows.length - 1] : rows[rows.length - 1];
  var hiddenLines = Math.max(1, rows.length - COLLAPSED_HEAD_LINES - 1);

  return (
    '<div class="diff-view"><div class="diff-lines">' +
    headRows.map(renderDiffRow).join("") +
    '<div class="diff-ellipsis"><span>... ' +
    hiddenLines +
    " hidden line(s) — click code to expand ...</span></div>" +
    renderDiffRow(tailRow) +
    "</div></div>" +
    '<div class="diff-toggle-hint">Click code to expand (' +
    totalLines +
    " lines)</div>"
  );
}

function findOpById(opId) {
  if (!analysisData) return null;
  for (var i = 0; i < analysisData.operations.length; i++) {
    if (analysisData.operations[i].id === opId) {
      return analysisData.operations[i];
    }
  }
  return null;
}

function toggleCodeExpand(container, event) {
  if (suppressExpandClick) {
    suppressExpandClick = false;
    return;
  }
  var view = container.querySelector(".diff-view");
  if (
    view &&
    event &&
    event.target === view &&
    event.offsetY > view.clientHeight
  ) {
    return;
  }
  var sel = window.getSelection();
  if (sel && sel.toString().length > 0) {
    return;
  }
  var opId = container.dataset.opId;
  var op = findOpById(opId);
  if (!op) return;

  var cands = op.candidates || [];
  var candIdx = selectedCand[op.id] || 0;
  if (candIdx >= cands.length) candIdx = 0;
  var rows = buildDiffRows(op, cands[candIdx], cands);
  if (rows.length <= COLLAPSE_THRESHOLD_LINES) {
    return;
  }

  var nextExpanded = !expandedMap[opId];
  expandedMap[opId] = nextExpanded;
  container.classList.toggle("expanded", nextExpanded);
  container.innerHTML = renderDiffInner(op, rows, nextExpanded);
}

function onCandidateChange(sel) {
  selectedCand[sel.dataset.id] = parseInt(sel.value, 10) || 0;
  render();
}

function onCheckboxChange(cb) {
  if (cb.checked) {
    checkedMap[cb.dataset.id] = true;
  } else {
    delete checkedMap[cb.dataset.id];
  }
  updateApplyButtons();
}

function toggleSelectAll(shouldSelect) {
  getVisibleOps().forEach(function (op) {
    var isReady = !appliedMap[op.id] && !op.blocked && op.can_apply;
    if (!isReady) return;
    if (shouldSelect) {
      checkedMap[op.id] = true;
    } else {
      delete checkedMap[op.id];
    }
  });
  render();
}

function updateFilterUI() {
  var summary = analysisData
    ? analysisData.summary
    : { total: 0, green: 0, yellow: 0, blue: 0, red: 0 };
  var filters = [
    {
      id: "filterGreen",
      tier: "green",
      count: summary.green || 0,
      label: "Exact Match",
    },
    {
      id: "filterYellow",
      tier: "yellow",
      count: summary.yellow || 0,
      label: "Near Match",
    },
    {
      id: "filterBlue",
      tier: "blue",
      count: summary.blue || 0,
      label: "Already Applied",
    },
    {
      id: "filterRed",
      tier: "red",
      count: summary.red || 0,
      label: "No Match / Low",
    },
  ];

  var statusText = "All changes (" + summary.total + ")";
  filters.forEach(function (f) {
    var btn = document.getElementById(f.id);
    var isActive = activeFilter === f.tier;
    btn.textContent = f.count;
    btn.classList.toggle("active", isActive);
    btn.setAttribute("aria-pressed", isActive ? "true" : "false");
    if (isActive) {
      statusText = "Showing " + f.label + " (" + f.count + ")";
    }
  });

  document.getElementById("filterStatus").textContent = statusText;
  document
    .getElementById("clearFilterBtn")
    .classList.toggle("is-hidden", !activeFilter);
}

function updateApplyButtons() {
  var selectedCount = 0;
  var applyAllCount = 0;
  var visibleEligible = 0;
  var visibleChecked = 0;

  if (analysisData) {
    analysisData.operations.forEach(function (op) {
      var isReady = !appliedMap[op.id] && !op.blocked && op.can_apply;
      if (isReady && checkedMap[op.id]) {
        selectedCount++;
      }
      if (isReady && op.tier !== "red") {
        applyAllCount++;
      }
    });

    getVisibleOps().forEach(function (op) {
      var isReady = !appliedMap[op.id] && !op.blocked && op.can_apply;
      if (isReady) {
        visibleEligible++;
        if (checkedMap[op.id]) {
          visibleChecked++;
        }
      }
    });
  }

  var selBtn = document.getElementById("applySelectedBtn");
  selBtn.textContent = "Apply Selected (" + selectedCount + ")";
  selBtn.classList.toggle("is-hidden", selectedCount === 0);

  var allBtn = document.getElementById("applyAllBtn");
  allBtn.disabled = isBusy || applyAllCount === 0;

  var selectAllCb = document.getElementById("selectAllCheckbox");
  selectAllCb.disabled = isBusy || visibleEligible === 0;
  selectAllCb.checked =
    visibleEligible > 0 && visibleChecked === visibleEligible;
  selectAllCb.indeterminate =
    visibleChecked > 0 && visibleChecked < visibleEligible;
}

function handleOpenClick(btn) {
  var absPath = btn.dataset.abs;
  var line = parseInt(btn.dataset.line, 10) || 1;
  if (!absPath) return;

  fetchJSON("/api/open", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path: absPath, line: line }),
  })
    .then(function (res) {
      if (res.ok) {
        showToast(res.message || "Opened in editor.", "ok");
      } else {
        showToast(res.warning || "Could not open in editor.", "warn");
      }
    })
    .catch(function (err) {
      showToast("Editor open failed: " + err.message, "err");
    });
}

function buildCardElement(op, inGroup) {
  var isApplied = !!appliedMap[op.id];
  var card = document.createElement("section");
  card.className = "card " + (isApplied ? "applied" : op.tier);

  var cands = op.candidates || [];
  var candIdx = selectedCand[op.id] || 0;
  if (candIdx >= cands.length) candIdx = 0;
  var cand = cands[candIdx];
  var line = cand ? cand.start_line : 1;

  var isDisabled = isBusy || isApplied || op.blocked || !op.can_apply;
  var isChecked =
    !(isApplied || op.blocked || !op.can_apply) && !!checkedMap[op.id];

  var badge = getTierBadge(op, isApplied);
  var tierHtml =
    '<span class="tier-pill ' + badge.cls + '">' + badge.text + "</span>";
  var scoreHtml =
    !isApplied && op.tier !== "blue" && op.score > 0
      ? '<span class="score-label">' + op.score + "%</span>"
      : "";
  var scopeTag =
    cand && cand.scope_name
      ? '<span class="tag">' + escapeHtml(cand.scope_name) + "</span>"
      : "";
  var kindTag =
    '<span class="tag">' + escapeHtml(op.kind.replace(/_/g, " ")) + "</span>";

  var pathLabel = inGroup
    ? "L" + line
    : (op.file_path || "(unknown)") + ":" + line;
  var pathHtml = op.abs_path
    ? '<button type="button" class="path-link" data-abs="' +
      escapeHtml(op.abs_path) +
      '" data-line="' +
      line +
      '" onclick="handleOpenClick(this)">' +
      escapeHtml(pathLabel) +
      "</button>"
    : "<span>" + escapeHtml(op.file_path || "(unknown)") + "</span>";

  var selectorHtml = "";
  if (!isApplied && cands.length > 1 && op.kind !== "replace_all") {
    selectorHtml =
      '<select class="cand-select" data-id="' +
      op.id +
      '" onchange="onCandidateChange(this)">' +
      cands
        .map(function (c, idx) {
          var scope = c.scope_name ? " [" + c.scope_name + "]" : "";
          return (
            '<option value="' +
            idx +
            '"' +
            (idx === candIdx ? " selected" : "") +
            ">#" +
            (idx + 1) +
            " L" +
            c.start_line +
            "-" +
            c.end_line +
            escapeHtml(scope) +
            "</option>"
          );
        })
        .join("") +
      "</select>";
  }

  var warnHtml = "";
  if (op.warnings && op.warnings.length > 0 && !isApplied) {
    warnHtml =
      '<div class="card-warn">' +
      op.warnings.map(escapeHtml).join(" | ") +
      "</div>";
  }

  var reasonText = isApplied
    ? "Applied successfully (click Undo to revert)."
    : op.reason;
  var metaHtml = reasonText
    ? '<div class="card-meta">' + escapeHtml(reasonText) + "</div>"
    : "";

  var diffHtml = "";
  if (!isApplied) {
    var rows = buildDiffRows(op, cand, cands);
    if (rows.length > 0) {
      var isCollapsible = rows.length > COLLAPSE_THRESHOLD_LINES;
      var isExpanded = !!expandedMap[op.id];
      var cls =
        "diff-container" +
        (isCollapsible ? " is-collapsible" : "") +
        (isExpanded ? " expanded" : "");
      var clickAttr = isCollapsible
        ? ' onclick="toggleCodeExpand(this, event)"'
        : "";
      diffHtml =
        '<div class="' +
        cls +
        '" data-op-id="' +
        op.id +
        '"' +
        clickAttr +
        ">" +
        renderDiffInner(op, rows, isExpanded) +
        "</div>";
    }
  }

  card.innerHTML =
    '<div class="card-head">' +
    '<div class="card-left">' +
    tierHtml +
    scoreHtml +
    '<span class="card-path">' +
    pathHtml +
    "</span>" +
    kindTag +
    scopeTag +
    "</div>" +
    '<div class="card-right">' +
    selectorHtml +
    '<button type="button" class="btn-apply-one" data-id="' +
    op.id +
    '" onclick="applySingle(this)" ' +
    (isDisabled ? "disabled" : "") +
    ">Apply Now</button>" +
    '<input type="checkbox" class="op-checkbox" id="check-' +
    op.id +
    '" data-id="' +
    op.id +
    '" onchange="onCheckboxChange(this)" ' +
    (isChecked ? "checked" : "") +
    " " +
    (isDisabled ? "disabled" : "") +
    ">" +
    "</div>" +
    "</div>" +
    warnHtml +
    metaHtml +
    diffHtml;

  return card;
}

function render() {
  if (!analysisData) {
    return;
  }
  document.getElementById("workspaceRoot").textContent =
    analysisData.root || "";
  updateFilterUI();

  var container = document.getElementById("cardsList");
  container.innerHTML = "";

  var visibleOps = getVisibleOps();
  if (visibleOps.length === 0) {
    var empty = document.createElement("div");
    empty.className = "empty-state";
    empty.textContent =
      analysisData.operations.length === 0
        ? "No edit blocks detected yet. Paste AI output above or load from clipboard."
        : "No operations match the selected filter.";
    container.appendChild(empty);
    updateApplyButtons();
    return;
  }

  var fileCounts = {};
  visibleOps.forEach(function (op) {
    var key = op.file_path || "";
    fileCounts[key] = (fileCounts[key] || 0) + 1;
  });

  var idx = 0;
  while (idx < visibleOps.length) {
    var first = visibleOps[idx];
    var fileKey = first.file_path || "";
    var runEnd = idx + 1;
    while (
      runEnd < visibleOps.length &&
      (visibleOps[runEnd].file_path || "") === fileKey
    ) {
      runEnd++;
    }
    var runLen = runEnd - idx;

    if (runLen > 1 || (fileKey !== "" && fileCounts[fileKey] > 1)) {
      var group = document.createElement("section");
      group.className = "file-group";

      var head = document.createElement("div");
      head.className = "file-group-head";
      var firstAbs = first.abs_path || "";
      var pathAction = firstAbs
        ? '<button type="button" class="path-link" data-abs="' +
          escapeHtml(firstAbs) +
          '" data-line="1" onclick="handleOpenClick(this)">' +
          escapeHtml(fileKey) +
          "</button>"
        : '<span class="card-path">' +
          escapeHtml(fileKey || "(unknown)") +
          "</span>";
      head.innerHTML =
        pathAction +
        '<span class="file-group-count">' +
        runLen +
        " edit(s)</span>";
      group.appendChild(head);

      for (var j = idx; j < runEnd; j++) {
        group.appendChild(buildCardElement(visibleOps[j], true));
      }
      container.appendChild(group);
    } else {
      container.appendChild(buildCardElement(first, false));
    }
    idx = runEnd;
  }

  updateApplyButtons();
}

function applySingle(btn) {
  if (isBusy) return;
  var opId = btn.dataset.id;
  var selected = {};
  selected[opId] = selectedCand[opId] || 0;
  sendApply(selected, btn, "Applying...");
}

function applyAll() {
  if (isBusy || !analysisData) return;
  var selected = {};
  analysisData.operations.forEach(function (op) {
    if (
      !appliedMap[op.id] &&
      !op.blocked &&
      op.can_apply &&
      op.tier !== "red"
    ) {
      selected[op.id] = selectedCand[op.id] || 0;
    }
  });
  if (Object.keys(selected).length === 0) {
    showToast("No Exact or Near Match changes available to apply.", "warn");
    return;
  }
  sendApply(selected, document.getElementById("applyAllBtn"), "Applying...");
}

function applySelected() {
  if (isBusy || !analysisData) return;
  var selected = {};
  analysisData.operations.forEach(function (op) {
    if (
      !appliedMap[op.id] &&
      !op.blocked &&
      op.can_apply &&
      checkedMap[op.id]
    ) {
      selected[op.id] = selectedCand[op.id] || 0;
    }
  });
  sendApply(
    selected,
    document.getElementById("applySelectedBtn"),
    "Applying...",
  );
}

function sendApply(selected, triggerBtn, busyLabel) {
  if (Object.keys(selected).length === 0) {
    showToast("No changes selected to apply.", "warn");
    return;
  }
  setBusy(true, triggerBtn, busyLabel);
  fetchJSON("/api/apply", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ selected: selected }),
  })
    .then(function (res) {
      (res.applied_ids || []).forEach(function (id) {
        appliedMap[id] = true;
        delete checkedMap[id];
      });
      analysisData = res.analysis;
      setBusy(false);
      showToast("Applied " + res.applied_count + " change(s).", "ok");
    })
    .catch(function (err) {
      setBusy(false);
      showToast("Apply failed: " + err.message, "err");
    });
}

function undo() {
  if (isBusy) return;
  var btn = document.getElementById("undoBtn");
  setBusy(true, btn, "Undoing...");
  fetchJSON("/api/undo", { method: "POST" })
    .then(function (res) {
      appliedMap = {};
      analysisData = res.analysis;
      setBusy(false);
      showToast(
        "Restored " + res.restored_count + " file(s) from backup.",
        "ok",
      );
    })
    .catch(function (err) {
      setBusy(false);
      showToast("Undo failed: " + err.message, "err");
    });
}

function closeSession() {
  fetchJSON("/api/close", { method: "POST" })
    .then(function () {
      document.body.innerHTML =
        '<div style="padding:48px;text-align:center;color:#c9d1d9;font-family:sans-serif;"><h2>Session closed</h2><p style="color:#8b949e;margin-top:8px;">You can close this browser tab.</p></div>';
    })
    .catch(function (err) {
      showToast("Close failed: " + err.message, "err");
    });
}

document.addEventListener("keydown", function (e) {
  if (
    (e.ctrlKey || e.metaKey) &&
    e.key === "Enter" &&
    document.activeElement &&
    document.activeElement.id === "markdownInput"
  ) {
    e.preventDefault();
    reanalyze(true);
    return;
  }
  if (e.key === "Escape") {
    if (activeFilter !== null) {
      clearTierFilter();
      return;
    }
    if (Object.keys(expandedMap).length > 0) {
      expandedMap = {};
      render();
    }
  }
});

function stopDragScroll() {
  dragScrollState.container = null;
  dragScrollState.hasDragged = false;
  dragScrollState.speedX = 0;
  if (dragScrollState.rafId) {
    cancelAnimationFrame(dragScrollState.rafId);
    dragScrollState.rafId = 0;
  }
}

function stepDragScroll() {
  var el = dragScrollState.container;
  if (!el || dragScrollState.speedX === 0) {
    dragScrollState.rafId = 0;
    return;
  }
  el.scrollLeft += dragScrollState.speedX;
  dragScrollState.rafId = requestAnimationFrame(stepDragScroll);
}

document.addEventListener(
  "wheel",
  function (e) {
    if (!e.shiftKey || e.deltaY === 0 || e.deltaX !== 0) {
      return;
    }
    var target =
      e.target && e.target.closest ? e.target.closest(".diff-view") : null;
    if (!target || target.scrollWidth <= target.clientWidth) {
      return;
    }
    var delta = e.deltaY;
    if (e.deltaMode === 1) {
      delta *= WHEEL_LINE_HEIGHT_PX;
    } else if (e.deltaMode === 2) {
      delta *= target.clientWidth;
    }
    target.scrollLeft += delta;
    e.preventDefault();
  },
  { passive: false },
);

document.addEventListener("mousedown", function (e) {
  if (e.button !== 0) {
    return;
  }
  var target =
    e.target && e.target.closest ? e.target.closest(".diff-view") : null;
  if (!target || target.scrollWidth <= target.clientWidth) {
    stopDragScroll();
    return;
  }
  if (e.target === target && e.offsetY > target.clientHeight) {
    suppressExpandClick = true;
    stopDragScroll();
    return;
  }
  suppressExpandClick = false;
  dragScrollState.container = target;
  dragScrollState.startX = e.clientX;
  dragScrollState.hasDragged = false;
  dragScrollState.speedX = 0;
});

document.addEventListener("mousemove", function (e) {
  var el = dragScrollState.container;
  if (!el) {
    return;
  }
  if ((e.buttons & 1) === 0) {
    stopDragScroll();
    return;
  }
  if (
    !dragScrollState.hasDragged &&
    Math.abs(e.clientX - dragScrollState.startX) < DRAG_THRESHOLD_PX
  ) {
    return;
  }
  dragScrollState.hasDragged = true;

  var rect = el.getBoundingClientRect();
  var speed = 0;
  if (e.clientX > rect.right - SELECTION_SCROLL_EDGE_PX) {
    var overRight = e.clientX - (rect.right - SELECTION_SCROLL_EDGE_PX);
    speed = Math.min(
      SELECTION_SCROLL_MAX_STEP_PX,
      Math.max(2, Math.round(overRight / 4)),
    );
  } else if (e.clientX < rect.left + SELECTION_SCROLL_EDGE_PX) {
    var overLeft = rect.left + SELECTION_SCROLL_EDGE_PX - e.clientX;
    speed = -Math.min(
      SELECTION_SCROLL_MAX_STEP_PX,
      Math.max(2, Math.round(overLeft / 4)),
    );
  }

  dragScrollState.speedX = speed;
  if (speed !== 0 && !dragScrollState.rafId) {
    dragScrollState.rafId = requestAnimationFrame(stepDragScroll);
  }
});

document.addEventListener("mouseup", function () {
  stopDragScroll();
  if (suppressExpandClick) {
    setTimeout(function () {
      suppressExpandClick = false;
    }, 0);
  }
});

window.addEventListener("blur", stopDragScroll);

window.addEventListener("DOMContentLoaded", function () {
  reanalyze(false);
});
