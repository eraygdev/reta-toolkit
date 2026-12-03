var HUD_POLL_MS = 1000;
var HUD_AUTO_DISMISS_MS = 5000;
var HUD_INTERACTION_GRACE_MS = 200;
var HUD_STORAGE_SIZE_KEY = "reta_hud_size";
var HUD_DIMENSIONS = {
  sm: { width: 360, height: 195 },
  md: { width: 460, height: 240 },
  lg: { width: 580, height: 300 },
};

var token = new URLSearchParams(window.location.search).get("token");
var hudAnalysis = null;
var hudOpenProjects = [];
var hudTiers = { green: true, yellow: false, red: false };
var hudAppliedMap = {};
var hudMarkdownHash = "";
var hudBusy = false;
var pendingForceTargets = null;
var autoDismissTimer = null;
var isAutoDismissCanceled = false;
var isDismissed = false;
var hudOpenedAt = 0;

function hudFetch(url, opts) {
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

function showHUDToast(msg, variant) {
  var el = document.getElementById("hudToast");
  if (!el) return;
  el.textContent = msg;
  el.className = "hud-toast " + (variant || "ok");
}

function hideHUDToast() {
  var el = document.getElementById("hudToast");
  if (el) {
    el.className = "hud-toast is-hidden";
  }
}

function escapeHUDHtml(str) {
  return (str || "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function setHUDSize(size, skipPersist) {
  if (!HUD_DIMENSIONS[size]) {
    size = "md";
  }
  document.body.classList.remove("size-sm", "size-md", "size-lg");
  document.body.classList.add("size-" + size);

  ["sm", "md", "lg"].forEach(function (key) {
    var btn = document.getElementById(
      "sizeBtn" + key.charAt(0).toUpperCase() + key.slice(1),
    );
    if (btn) {
      btn.classList.toggle("active", key === size);
    }
  });

  var dims = HUD_DIMENSIONS[size];
  try {
    window.resizeTo(dims.width, dims.height);
  } catch (e) {}

  if (!skipPersist) {
    try {
      localStorage.setItem(HUD_STORAGE_SIZE_KEY, size);
    } catch (e) {}
    hudFetch("/api/hud/size", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ size: size }),
    }).catch(function () {});
  }
}

function restoreHUDSize(serverPreset) {
  var saved = "";
  try {
    saved = localStorage.getItem(HUD_STORAGE_SIZE_KEY) || "";
  } catch (e) {}
  var target = HUD_DIMENSIONS[saved]
    ? saved
    : HUD_DIMENSIONS[serverPreset]
      ? serverPreset
      : "md";
  setHUDSize(target, saved === serverPreset);
}

function toggleHUDTier(tier) {
  hudTiers[tier] = !hudTiers[tier];
  renderHUD();
}

function syncHUDCircle(btnId, countId, isChecked, count) {
  var btn = document.getElementById(btnId);
  var countEl = document.getElementById(countId);
  if (btn) {
    btn.classList.toggle("checked", isChecked);
    btn.setAttribute("aria-pressed", isChecked ? "true" : "false");
    var mark = btn.querySelector(".tier-check-mark");
    if (mark) {
      mark.textContent = isChecked ? "✓" : "";
    }
  }
  if (countEl) {
    countEl.textContent = String(count);
  }
}

function renderHUDProject(state) {
  var single = document.getElementById("hudProjectSingle");
  var select = document.getElementById("hudProjectSelect");
  var list = state.open_projects || [];

  if (list.length > 1) {
    single.classList.add("is-hidden");
    select.classList.remove("is-hidden");
    select.innerHTML = list
      .map(function (p) {
        return (
          '<option value="' +
          escapeHUDHtml(p.root) +
          '"' +
          (p.root === state.root ? " selected" : "") +
          ">" +
          escapeHUDHtml(p.name) +
          "</option>"
        );
      })
      .join("");
    return;
  }

  select.classList.add("is-hidden");
  single.classList.remove("is-hidden");
  single.textContent = state.project_name || "";
}

function renderHUD() {
  if (!hudAnalysis) return;

  var counts = { green: 0, yellow: 0, red: 0, blue: 0, ready: 0, redReady: 0 };
  (hudAnalysis.operations || []).forEach(function (op) {
    if (hudAppliedMap[op.id]) return;
    if (Object.prototype.hasOwnProperty.call(counts, op.tier)) {
      counts[op.tier]++;
    }
    if (!op.blocked && op.can_apply && hudTiers[op.tier]) {
      counts.ready++;
      if (op.tier === "red") {
        counts.redReady++;
      }
    }
  });

  syncHUDCircle("hudPickGreen", "hudCountGreen", hudTiers.green, counts.green);
  syncHUDCircle(
    "hudPickYellow",
    "hudCountYellow",
    hudTiers.yellow,
    counts.yellow,
  );
  syncHUDCircle("hudPickRed", "hudCountRed", hudTiers.red, counts.red);

  var applyBtn = document.getElementById("hudApplyBtn");
  applyBtn.textContent = "Apply (" + counts.ready + ")";
  applyBtn.disabled = hudBusy || counts.ready === 0;
  applyBtn.classList.toggle("has-risk", hudTiers.red && counts.redReady > 0);

  var status =
    counts.green +
    " exact · " +
    counts.yellow +
    " near · " +
    counts.red +
    " low" +
    (counts.blue > 0 ? " · " + counts.blue + " already" : "");
  document.getElementById("hudStatusText").textContent = status;

  var showHistoryControls = !!(hudAnalysis.has_undo || hudAnalysis.has_redo);
  var undoBtn = document.getElementById("hudUndoBtn");
  undoBtn.classList.toggle("is-hidden", !showHistoryControls);
  undoBtn.disabled = hudBusy || !hudAnalysis.has_undo;

  var redoBtn = document.getElementById("hudRedoBtn");
  redoBtn.classList.toggle("is-hidden", !showHistoryControls);
  redoBtn.disabled = hudBusy || !hudAnalysis.has_redo;
}

function loadHUDState(isInitial) {
  if (hudBusy) return;
  hudFetch("/api/hud/state")
    .then(function (data) {
      var prevRoot = hudAnalysis ? hudAnalysis.root : "";
      var prevHash = hudMarkdownHash;
      hudOpenProjects = data.open_projects || [];
      hudMarkdownHash = data.markdown_hash || "";
      hudAnalysis = data.analysis;

      if (
        prevRoot &&
        hudAnalysis &&
        (prevRoot !== hudAnalysis.root ||
          (prevHash && hudMarkdownHash && prevHash !== hudMarkdownHash))
      ) {
        hudAppliedMap = {};
        hideHUDToast();
        closeHUDForceModal();
      }
      if (isInitial) {
        restoreHUDSize(data.size_preset || "md");
      }
      renderHUDProject(data);
      renderHUD();
    })
    .catch(function () {});
}

function onHUDProjectChange(sel) {
  if (hudBusy) return;
  hudBusy = true;
  renderHUD();
  hudFetch("/api/hud/project", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ root: sel.value }),
  })
    .then(function (data) {
      hudAppliedMap = {};
      hudAnalysis = data.analysis;
      hudBusy = false;
      renderHUD();
    })
    .catch(function (err) {
      hudBusy = false;
      renderHUD();
      showHUDToast("Project switch failed: " + err.message, "err");
    });
}

function openHUDForceModal(targets, redOps, nonRedCount, blockedRedCount) {
  pendingForceTargets = targets;
  var total = Object.keys(targets).length;
  var bodyEl = document.getElementById("hudForceBody");
  var confirmBtn = document.getElementById("hudConfirmForceBtn");

  var itemsHtml = redOps
    .map(function (op) {
      return (
        "<li>" +
        escapeHUDHtml(op.file_path || "(unknown)") +
        " (" +
        op.score +
        "% — " +
        escapeHUDHtml(op.reason || "Low similarity") +
        ")</li>"
      );
    })
    .join("");

  var extraHtml = "";
  if (nonRedCount > 0) {
    extraHtml +=
      '<p class="modal-note">' +
      nonRedCount +
      " Exact/Near match(es) will also be applied.</p>";
  }
  if (blockedRedCount > 0) {
    extraHtml +=
      '<p class="modal-note">' +
      blockedRedCount +
      " blocked Red item(s) will be skipped.</p>";
  }

  bodyEl.innerHTML =
    "<p>Force-apply <strong>" +
    redOps.length +
    "</strong> low-confidence Red match(es)?</p>" +
    '<ul class="modal-list">' +
    itemsHtml +
    "</ul>" +
    extraHtml;
  confirmBtn.textContent = "Force Apply (" + total + ")";
  document.getElementById("hudForceModal").classList.remove("is-hidden");
}

function closeHUDForceModal() {
  pendingForceTargets = null;
  document.getElementById("hudForceModal").classList.add("is-hidden");
}

function onHUDModalBackdrop(event) {
  if (event.target && event.target.id === "hudForceModal") {
    closeHUDForceModal();
  }
}

function confirmHUDForceApply() {
  if (!pendingForceTargets || hudBusy) return;
  var targets = pendingForceTargets;
  closeHUDForceModal();
  executeHUDApply(targets);
}

function handleHUDApply() {
  if (hudBusy || !hudAnalysis) return;
  var targets = {};
  var redOps = [];
  var nonRedCount = 0;
  var blockedRedCount = 0;

  (hudAnalysis.operations || []).forEach(function (op) {
    if (hudAppliedMap[op.id]) return;
    if (op.tier === "red" && (op.blocked || !op.can_apply)) {
      if (hudTiers.red) {
        blockedRedCount++;
      }
      return;
    }
    if (!op.blocked && op.can_apply && hudTiers[op.tier]) {
      targets[op.id] = 0;
      if (op.tier === "red") {
        redOps.push(op);
      } else {
        nonRedCount++;
      }
    }
  });

  if (Object.keys(targets).length === 0) {
    if (hudTiers.red && blockedRedCount > 0) {
      showHUDToast("Blocked Red items cannot be auto-applied.", "warn");
    } else {
      showHUDToast("No ready operations in selected tiers.", "warn");
    }
    return;
  }

  if (hudTiers.red && redOps.length > 0) {
    openHUDForceModal(targets, redOps, nonRedCount, blockedRedCount);
    return;
  }

  executeHUDApply(targets);
}

function executeHUDApply(selected) {
  hudBusy = true;
  renderHUD();
  hudFetch("/api/apply", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ selected: selected, scope: "hud" }),
  })
    .then(function (res) {
      (res.applied_ids || []).forEach(function (id) {
        hudAppliedMap[id] = true;
      });
      hudAnalysis = res.analysis;
      hudBusy = false;
      renderHUD();
      showHUDToast("Applied " + res.applied_count + " change(s).", "ok");
    })
    .catch(function (err) {
      hudBusy = false;
      renderHUD();
      showHUDToast("Apply failed: " + err.message, "err");
    });
}

function undoHUD() {
  if (hudBusy) return;
  hudBusy = true;
  renderHUD();
  hudFetch("/api/undo", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ scope: "hud" }),
  })
    .then(function (res) {
      var undone = res.undone_ids || [];
      if (undone.length > 0) {
        undone.forEach(function (id) {
          delete hudAppliedMap[id];
        });
      } else {
        hudAppliedMap = {};
      }
      hudAnalysis = res.analysis;
      hudBusy = false;
      renderHUD();
      showHUDToast("Restored " + res.restored_count + " file(s).", "ok");
    })
    .catch(function (err) {
      hudBusy = false;
      renderHUD();
      showHUDToast("Undo failed: " + err.message, "err");
    });
}

function redoHUD() {
  if (hudBusy) return;
  hudBusy = true;
  renderHUD();
  hudFetch("/api/redo", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ scope: "hud" }),
  })
    .then(function (res) {
      (res.redone_ids || []).forEach(function (id) {
        hudAppliedMap[id] = true;
      });
      hudAnalysis = res.analysis;
      hudBusy = false;
      renderHUD();
      showHUDToast("Re-applied " + res.reapplied_count + " file(s).", "ok");
    })
    .catch(function (err) {
      hudBusy = false;
      renderHUD();
      showHUDToast("Redo failed: " + err.message, "err");
    });
}

function openFullUI() {
  hudFetch("/api/hud/open-full", { method: "POST" }).catch(function () {});
}

function dismissHUD() {
  if (isDismissed) {
    window.close();
    return;
  }
  isDismissed = true;
  cancelAutoDismiss();
  hudFetch("/api/hud/dismiss", { method: "POST" })
    .catch(function () {})
    .finally(function () {
      window.close();
    });
}

function cancelAutoDismiss() {
  if (isAutoDismissCanceled) return;
  isAutoDismissCanceled = true;
  if (autoDismissTimer) {
    clearTimeout(autoDismissTimer);
    autoDismissTimer = null;
  }
  var track = document.getElementById("hudTimerTrack");
  if (track) {
    track.classList.add("is-hidden");
  }
}

function startAutoDismissTimer() {
  hudOpenedAt = Date.now();
  var fill = document.getElementById("hudTimerFill");
  if (fill) {
    fill.classList.add("is-running");
  }
  autoDismissTimer = setTimeout(function () {
    dismissHUD();
  }, HUD_AUTO_DISMISS_MS);
}

function onHUDInteraction(event) {
  if (isAutoDismissCanceled) return;
  if (
    (event.type === "mousemove" || event.type === "mouseenter") &&
    Date.now() - hudOpenedAt < HUD_INTERACTION_GRACE_MS
  ) {
    return;
  }
  cancelAutoDismiss();
}

["pointerdown", "mousedown", "keydown", "wheel", "focusin", "change", "mouseenter", "mousemove"].forEach(
  function (evtName) {
    document.addEventListener(evtName, onHUDInteraction, { passive: true });
  },
);

document.addEventListener("keydown", function (e) {
  if (e.key === "Escape") {
    var modal = document.getElementById("hudForceModal");
    if (modal && !modal.classList.contains("is-hidden")) {
      closeHUDForceModal();
      return;
    }
    dismissHUD();
  }
});

window.addEventListener("pagehide", function () {
  if (isDismissed || !token || !navigator.sendBeacon) {
    return;
  }
  isDismissed = true;
  navigator.sendBeacon(
    "/api/hud/dismiss?token=" + encodeURIComponent(token),
  );
});

window.addEventListener("DOMContentLoaded", function () {
  startAutoDismissTimer();
  loadHUDState(true);
  setInterval(function () {
    loadHUDState(false);
  }, HUD_POLL_MS);
});
