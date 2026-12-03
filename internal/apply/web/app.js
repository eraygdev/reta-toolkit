var ANALYZE_DEBOUNCE_MS = 200;
var OVERFLOW_TOLERANCE_PX = 4;

var token = new URLSearchParams(window.location.search).get("token");
var analysisData = null;
var selectedCand = {};
var checkedMap = {};
var expandedMap = {};
var appliedMap = {};
var activeFilter = null;
var debounceTimer = null;

function showToast(msg, isError) {
  var el = document.getElementById("toast");
  el.textContent = msg;
  el.className = "toast " + (isError ? "err" : "ok");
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

function loadClipboard() {
  fetchJSON("/api/clipboard")
    .then(function (data) {
      if (data.markdown) {
        document.getElementById("markdownInput").value = data.markdown;
        reanalyze(true);
      } else {
        showToast("Clipboard is empty.", true);
      }
    })
    .catch(function (err) {
      showToast("Clipboard error: " + err.message, true);
    });
}

function scheduleReanalyze() {
  clearTimeout(debounceTimer);
  debounceTimer = setTimeout(function () {
    reanalyze(true);
  }, ANALYZE_DEBOUNCE_MS);
}

function reanalyze(resetState) {
  var md = document.getElementById("markdownInput").value;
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
      render();
    })
    .catch(function (err) {
      showToast("Analyze failed: " + err.message, true);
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

function getTierBadge(op, isApplied) {
  if (isApplied) {
    return { cls: "applied", text: "✓ Applied" };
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

function renderDiffLines(diff) {
  return (diff || [])
    .map(function (d) {
      var prefix = d.type === "del" ? "- " : d.type === "add" ? "+ " : "  ";
      var ln = d.type === "del" ? d.old_line : d.new_line || "";
      return (
        '<div class="diff-line ' +
        d.type +
        '"><span class="diff-no">' +
        ln +
        "</span><span>" +
        prefix +
        escapeHtml(d.text) +
        "</span></div>"
      );
    })
    .join("");
}

function renderRawPreview(op) {
  var html = "";
  if (op.find) {
    op.find.split("\n").forEach(function (line) {
      html +=
        '<div class="diff-line del"><span class="diff-no"></span><span>- ' +
        escapeHtml(line) +
        "</span></div>";
    });
  }
  if (op.replace) {
    op.replace.split("\n").forEach(function (line) {
      html +=
        '<div class="diff-line add"><span class="diff-no"></span><span>+ ' +
        escapeHtml(line) +
        "</span></div>";
    });
  }
  return html ? '<div class="diff-view">' + html + "</div>" : "";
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

function updateFilterUI() {
  var summary = analysisData
    ? analysisData.summary
    : { total: 0, green: 0, yellow: 0, red: 0 };
  var filters = [
    {
      id: "filterGreen",
      tier: "green",
      count: summary.green,
      label: "Exact Match",
    },
    {
      id: "filterYellow",
      tier: "yellow",
      count: summary.yellow,
      label: "Near Match",
    },
    {
      id: "filterRed",
      tier: "red",
      count: summary.red,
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
  }

  var selBtn = document.getElementById("applySelectedBtn");
  selBtn.textContent = "Apply Selected (" + selectedCount + ")";
  selBtn.classList.toggle("is-hidden", selectedCount === 0);

  var allBtn = document.getElementById("applyAllBtn");
  allBtn.disabled = applyAllCount === 0;
}

function toggleCodeExpand(container) {
  var sel = window.getSelection();
  if (sel && sel.toString().length > 0) {
    return;
  }
  if (!container.classList.contains("can-expand")) {
    return;
  }
  var opId = container.dataset.opId;
  var isExpanded = !container.classList.contains("expanded");
  expandedMap[opId] = isExpanded;
  container.classList.toggle("expanded", isExpanded);

  var hint = container.querySelector(".diff-toggle-hint");
  if (hint) {
    var lineCount = hint.dataset.lines || "";
    hint.textContent = isExpanded
      ? "Click code to collapse"
      : "Click code to expand" +
        (lineCount ? " (" + lineCount + " lines)" : "");
  }
}

function countDiffLines(op, cand, cands) {
  if (op.kind === "replace_all" && cands.length > 1) {
    return cands.reduce(function (sum, c) {
      return sum + (c.diff ? c.diff.length : 0);
    }, 0);
  }
  if (cand && cand.diff) {
    return cand.diff.length;
  }
  var findLen = op.find ? op.find.split("\n").length : 0;
  var repLen = op.replace ? op.replace.split("\n").length : 0;
  return findLen + repLen;
}

function buildDiffHtml(op, cand, cands, isApplied) {
  if (isApplied) {
    return "";
  }
  var inner = "";
  if (op.kind === "replace_all" && cands.length > 1) {
    inner = cands
      .map(function (c, idx) {
        return (
          '<div class="hunk-head">Match #' +
          (idx + 1) +
          " (L" +
          c.start_line +
          "-" +
          c.end_line +
          ")</div>" +
          '<div class="diff-view">' +
          renderDiffLines(c.diff) +
          "</div>"
        );
      })
      .join("");
  } else if (cand && cand.diff) {
    inner = '<div class="diff-view">' + renderDiffLines(cand.diff) + "</div>";
  } else if (op.find || op.replace) {
    inner = renderRawPreview(op);
  }
  if (!inner) {
    return "";
  }

  var isExpanded = !!expandedMap[op.id];
  var lineCount = countDiffLines(op, cand, cands);
  var hintText = isExpanded
    ? "Click code to collapse"
    : "Click code to expand (" + lineCount + " lines)";

  return (
    '<div class="diff-container' +
    (isExpanded ? " expanded can-expand" : "") +
    '" data-op-id="' +
    op.id +
    '" onclick="toggleCodeExpand(this)">' +
    inner +
    '<div class="diff-toggle-hint" data-lines="' +
    lineCount +
    '">' +
    hintText +
    "</div>" +
    "</div>"
  );
}

function measureExpandableContainers() {
  document.querySelectorAll(".diff-container").forEach(function (el) {
    if (el.classList.contains("expanded")) {
      el.classList.add("can-expand");
      return;
    }
    if (el.scrollHeight > el.clientHeight + OVERFLOW_TOLERANCE_PX) {
      el.classList.add("can-expand");
    }
  });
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

  var visibleOps = analysisData.operations.filter(function (op) {
    return !activeFilter || op.tier === activeFilter;
  });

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

  visibleOps.forEach(function (op) {
    var isApplied = !!appliedMap[op.id];
    var card = document.createElement("section");
    card.className = "card " + (isApplied ? "applied" : op.tier);

    var cands = op.candidates || [];
    var candIdx = selectedCand[op.id] || 0;
    if (candIdx >= cands.length) candIdx = 0;
    var cand = cands[candIdx];
    var line = cand ? cand.start_line : 1;

    var editor = analysisData.editor || "code";
    var normalizedAbs = (op.abs_path || "").replace(/\\/g, "/");
    var link = editor + "://file/" + normalizedAbs + ":" + line;
    var isDisabled = isApplied || op.blocked || !op.can_apply;
    var isChecked = !isDisabled && !!checkedMap[op.id];

    var badge = getTierBadge(op, isApplied);
    var tierHtml =
      '<span class="tier-pill ' + badge.cls + '">' + badge.text + "</span>";
    var scoreHtml =
      !isApplied && op.score > 0
        ? '<span class="score-label">' + op.score + "%</span>"
        : "";
    var scopeTag =
      cand && cand.scope_name
        ? '<span class="tag">' + escapeHtml(cand.scope_name) + "</span>"
        : "";
    var kindTag =
      '<span class="tag">' + escapeHtml(op.kind.replace(/_/g, " ")) + "</span>";
    var pathHtml = op.abs_path
      ? '<a href="' +
        escapeHtml(link) +
        '">' +
        escapeHtml(op.file_path) +
        ":" +
        line +
        "</a>"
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
      '" onclick="applySingle(\'' +
      op.id +
      "')\" " +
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
      buildDiffHtml(op, cand, cands, isApplied);

    container.appendChild(card);
  });

  updateApplyButtons();
  measureExpandableContainers();
}

function applySingle(opId) {
  var selected = {};
  selected[opId] = selectedCand[opId] || 0;
  sendApply(selected);
}

function applyAll() {
  if (!analysisData) return;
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
    showToast("No Exact or Near Match changes available to apply.", true);
    return;
  }
  sendApply(selected);
}

function applySelected() {
  if (!analysisData) return;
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
  sendApply(selected);
}

function sendApply(selected) {
  if (Object.keys(selected).length === 0) {
    showToast("No changes selected to apply.", true);
    return;
  }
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
      render();
      showToast("Applied " + res.applied_count + " change(s).", false);
    })
    .catch(function (err) {
      showToast("Apply failed: " + err.message, true);
    });
}

function undo() {
  fetchJSON("/api/undo", { method: "POST" })
    .then(function (res) {
      appliedMap = {};
      analysisData = res.analysis;
      render();
      showToast(
        "Restored " + res.restored_count + " file(s) from backup.",
        false,
      );
    })
    .catch(function (err) {
      showToast("Undo failed: " + err.message, true);
    });
}

function closeSession() {
  fetchJSON("/api/close", { method: "POST" })
    .then(function () {
      document.body.innerHTML =
        '<div style="padding:48px;text-align:center;color:#c9d1d9;font-family:sans-serif;"><h2>Session closed</h2><p style="color:#8b949e;margin-top:8px;">You can close this browser tab.</p></div>';
    })
    .catch(function (err) {
      showToast("Close failed: " + err.message, true);
    });
}

window.addEventListener("DOMContentLoaded", function () {
  reanalyze(false);
});
