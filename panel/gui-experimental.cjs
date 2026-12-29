"use strict";

var Gui = require("@opencode/plugin/gui");
var childProcess = require("child_process");
var fs = require("fs");
var os = require("os");
var path = require("path");

var CONTROL_URL = "http://127.0.0.1:18081";
var POLL_MS = 2000;
var ERROR_FLASH_MS = 6000;
var LAUNCH_COOLDOWN_MS = 15000;
var STORAGE_VISIBLE = "openvold.panel.visible";
var STORAGE_POSITION = "openvold.panel.position";
var SESSION_MARK = "openvold.panel.session";
var DRAG_THRESHOLD = 4;
var lastLaunchAttemptAt = 0;

function tryStartService() {
  var now = Date.now();
  if (now - lastLaunchAttemptAt < LAUNCH_COOLDOWN_MS) return;
  lastLaunchAttemptAt = now;
  try {
    var localAppData = process.env.LOCALAPPDATA || path.join(os.homedir(), "AppData", "Local");
    var installDir = path.join(localAppData, "openvold");
    var exePath = path.join(installDir, "openvold.exe");
    var configPath = path.join(installDir, "config.json");
    if (!fs.existsSync(exePath) || !fs.existsSync(configPath)) return;
    var child = childProcess.spawn(exePath, ["-config", configPath], {
      cwd: installDir,
      detached: true,
      stdio: "ignore",
      windowsHide: true
    });
    if (child && typeof child.unref === "function") child.unref();
    if (child && typeof child.on === "function") child.on("error", function () {});
  } catch (e) {}
}

var CSS = [
  ".ovp-anchor{position:fixed;left:0;top:0;z-index:70;display:inline-flex;margin:0;padding:0;border:0;background:transparent;font-family:inherit;box-sizing:border-box;opacity:0;visibility:hidden;pointer-events:none;transform:translateY(6px);transition:opacity .18s ease,transform .18s ease,visibility 0s linear .18s;}",
  ".ovp-anchor.is-open{opacity:1;visibility:visible;pointer-events:auto;transform:translateY(0);transition:opacity .18s ease,transform .18s ease,visibility 0s;}",
  ".ovp-anchor.is-dragging{transition:none;}",
  ".ovp-anchor.is-dragging .ovp-ip{user-select:none;}",
  ".ovp-anchor.is-dragging .ovp-card,.ovp-anchor.is-dragging .ovp-head{cursor:grabbing;}",
  ".ovp-card{display:flex;flex-direction:column;gap:4px;box-sizing:border-box;width:242px;padding:5px 6px 5px 8px;border:1px solid rgba(255,255,255,.07);border-radius:12px;background:rgba(255,255,255,.025);box-shadow:0 1px 2px rgba(0,0,0,.16);user-select:none;cursor:grab;touch-action:none;}",
  ".ovp-head{display:flex;align-items:center;gap:5px;min-width:0;height:16px;cursor:pointer;border-radius:4px;outline:none;transition:opacity .15s ease,background .15s ease;}",
  ".ovp-head:hover{background:rgba(255,255,255,.055);}",
  ".ovp-head:hover .ovp-name{color:#efffbd;}",
  ".ovp-head:focus-visible{box-shadow:0 0 0 1.5px #141218,0 0 0 3px rgba(217,255,0,.55);}",
  ".ovp-dot{width:6px;height:6px;border-radius:50%;flex:none;background:#7a7682;transition:background .2s ease,box-shadow .2s ease;}",
  ".ovp-dot.is-ok{background:#6dd58c;box-shadow:0 0 0 2.5px rgba(109,213,140,.14);}",
  ".ovp-dot.is-warn{background:#f2c46d;box-shadow:0 0 0 2.5px rgba(242,196,109,.16);animation:ovp-pulse 1.1s ease-in-out infinite;}",
  ".ovp-dot.is-err{background:#f2b8b5;box-shadow:0 0 0 2.5px rgba(242,184,181,.15);}",
  "@keyframes ovp-pulse{0%,100%{opacity:1;}50%{opacity:.45;}}",
  ".ovp-name{font-size:11.5px;font-weight:600;line-height:1;letter-spacing:.01em;color:#e4e4e7;white-space:nowrap;flex:none;transition:color .15s ease;}",
  ".ovp-badge{display:inline-flex;align-items:center;height:16px;padding:0 6px;border:1px solid rgba(255,255,255,.05);border-radius:999px;background:rgba(255,255,255,.04);color:rgba(228,228,231,.56);font-size:9.5px;font-weight:500;line-height:1;letter-spacing:.015em;white-space:nowrap;flex:none;}",
  ".ovp-controls{display:flex;align-items:center;gap:4px;height:24px;min-width:0;}",
  ".ovp-ip{flex:1 1 auto;min-width:0;font-family:ui-monospace,'Cascadia Mono','Segoe UI Mono',Consolas,monospace;font-size:10.5px;font-weight:500;line-height:1;letter-spacing:-.01em;color:#a1a1aa;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;user-select:text;}",
  ".ovp-btn{position:relative;display:inline-flex;align-items:center;justify-content:center;gap:4px;flex:none;height:24px;padding:0 7px;border-radius:999px;border:1px solid rgba(255,255,255,.08);background:rgba(255,255,255,.04);color:#d4d4d8;font:inherit;font-size:11px;font-weight:500;line-height:1;letter-spacing:.005em;cursor:pointer;white-space:nowrap;transition:background .15s ease,border-color .15s ease,color .15s ease,transform .1s ease,opacity .15s ease;outline:none;}",
  ".ovp-btn:hover:not(:disabled){background:rgba(255,255,255,.09);}",
  ".ovp-btn:active:not(:disabled){transform:scale(.97);}",
  ".ovp-btn:focus-visible{box-shadow:0 0 0 1.5px #141218,0 0 0 3px rgba(212,212,216,.55);}",
  ".ovp-btn:disabled{opacity:.4;cursor:default;}",
  ".ovp-btn-primary,.ovp-btn-tonal{background:rgba(255,255,255,.04);border-color:rgba(255,255,255,.08);color:#d4d4d8;}",
  ".ovp-btn-primary:hover:not(:disabled),.ovp-btn-tonal:hover:not(:disabled){background:rgba(255,255,255,.09);}",
  ".ovp-btn-tonal.is-on{background:rgba(255,255,255,.04);border-color:rgba(255,255,255,.08);color:#d4d4d8;}",
  ".ovp-btn-tonal.is-on:hover:not(:disabled){background:rgba(255,255,255,.09);}",
  ".ovp-btn-label{line-height:1;}",
  ".ovp-spinner{width:9px;height:9px;border-radius:50%;border:1.5px solid rgba(212,212,216,.25);border-top-color:#d4d4d8;animation:ovp-spin .8s linear infinite;flex:none;}",
  "@keyframes ovp-spin{to{transform:rotate(360deg);}}",
  ".ovp-auto-ind{width:5px;height:5px;border-radius:50%;background:rgba(255,255,255,.26);flex:none;transition:background .15s ease,box-shadow .15s ease;}",
  ".ovp-btn-tonal.is-on .ovp-auto-ind{background:#6dd58c;box-shadow:0 0 0 2px rgba(109,213,140,.14);}",
  "@media (prefers-reduced-motion: reduce){.ovp-dot.is-warn,.ovp-spinner{animation:none;}.ovp-btn,.ovp-anchor{transition:none;}}"
].join("");

function el(tag, className, text) {
  var node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined && text !== null) node.textContent = text;
  return node;
}

function normalizeOptions(options) {
  var opts = options && typeof options === "object" ? options : {};
  var url = typeof opts.controlUrl === "string" && opts.controlUrl.trim() ? opts.controlUrl.trim() : CONTROL_URL;
  if (url.charAt(url.length - 1) === "/") url = url.replace(/\/+$/, "");
  var token = typeof opts.token === "string" ? opts.token.trim() : "";
  return { controlUrl: url, token: token };
}

function formatTime(value) {
  if (!value) return "";
  var date = new Date(value);
  if (isNaN(date.getTime())) return "";
  return date.toLocaleString("ru-RU", { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function shortAddress(value) {
  if (!value) return "";
  var addr = String(value).trim();
  if (addr.indexOf(":") < 0) return addr;
  var parts = addr.split("::")[0].split(":").filter(function (part) { return part.length > 0; });
  if (parts.length >= 2) return parts.slice(0, 2).join(":") + ":...";
  return addr;
}

function readPosition() {
  try {
    var raw = window.localStorage.getItem(STORAGE_POSITION);
    if (!raw) return null;
    var parsed = JSON.parse(raw);
    if (!parsed || typeof parsed.x !== "number" || typeof parsed.y !== "number") return null;
    if (!isFinite(parsed.x) || !isFinite(parsed.y)) return null;
    return { x: parsed.x, y: parsed.y };
  } catch (e) {
    return null;
  }
}

function savePosition(x, y) {
  try {
    window.localStorage.setItem(STORAGE_POSITION, JSON.stringify({ x: Math.round(x), y: Math.round(y) }));
  } catch (e) {}
}

function saveVisible(value) {
  try {
    window.localStorage.setItem(STORAGE_VISIBLE, value ? "1" : "0");
  } catch (e) {}
}

function initialOpenState() {
  try {
    if (!window.sessionStorage.getItem(SESSION_MARK)) {
      window.sessionStorage.setItem(SESSION_MARK, "1");
      window.localStorage.setItem(STORAGE_VISIBLE, "0");
      return false;
    }
    return window.localStorage.getItem(STORAGE_VISIBLE) === "1";
  } catch (e) {
    return false;
  }
}

function createPanel(options, ctxSignal) {
  var cfg = normalizeOptions(options);
  var disposed = false;
  var pollTimer = null;
  var flashTimer = null;
  var inflight = null;
  var action = null;
  var open = false;
  var userPos = readPosition();
  var dragState = null;
  var suppressClick = false;
  var suppressTimer = null;

  var state = {
    loaded: false,
    online: false,
    status: null,
    busy: "",
    error: "",
    errorAt: 0,
  };

  var host = el("span", "ovp-host");
  host.style.display = "none";

  var wrap = el("div", "ovp-anchor");
  wrap.setAttribute("data-openvold", "panel");

  var headEl = el("div", "ovp-head");
  headEl.setAttribute("role", "button");
  headEl.setAttribute("tabindex", "0");
  headEl.setAttribute("aria-label", "openvold — открыть дашборд в браузере");
  var dotEl = el("span", "ovp-dot");
  var nameEl = el("span", "ovp-name", "openvold");
  var badgeEl = el("span", "ovp-badge", "by voldcore");
  headEl.appendChild(dotEl);
  headEl.appendChild(nameEl);
  headEl.appendChild(badgeEl);

  var controlsEl = el("div", "ovp-controls");
  var ipEl = el("span", "ovp-ip", "…");
  controlsEl.appendChild(ipEl);
  var rotateBtn = el("button", "ovp-btn ovp-btn-primary");
  rotateBtn.type = "button";
  rotateBtn.setAttribute("aria-label", "Сменить IP");
  var spinnerEl = el("span", "ovp-spinner");
  spinnerEl.style.display = "none";
  var rotateLabel = el("span", "ovp-btn-label", "Сменить IP");
  rotateBtn.appendChild(spinnerEl);
  rotateBtn.appendChild(rotateLabel);
  var autoBtn = el("button", "ovp-btn ovp-btn-tonal");
  autoBtn.type = "button";
  autoBtn.setAttribute("aria-label", "Авто-ротация IP");
  autoBtn.setAttribute("aria-pressed", "false");
  var autoInd = el("span", "ovp-auto-ind");
  var autoLabel = el("span", "ovp-btn-label", "Авто");
  autoBtn.appendChild(autoInd);
  autoBtn.appendChild(autoLabel);
  controlsEl.appendChild(rotateBtn);
  controlsEl.appendChild(autoBtn);

  var card = el("div", "ovp-card");
  card.appendChild(headEl);
  card.appendChild(controlsEl);
  wrap.appendChild(card);

  function primaryEgress(status) {
    if (!status) return "";
    if (Array.isArray(status.egress)) {
      for (var i = 0; i < status.egress.length; i++) {
        if (typeof status.egress[i] === "string" && status.egress[i]) return status.egress[i];
      }
    }
    if (status.warp && Array.isArray(status.warp.egress)) {
      for (var j = 0; j < status.warp.egress.length; j++) {
        if (typeof status.warp.egress[j] === "string" && status.warp.egress[j]) return status.warp.egress[j];
      }
    }
    return "";
  }

  var placeTimer = null;
  var placePending = null;
  var layoutObserver = null;
  var observedLayout = [];

  function findComposer() {
    var editors = document.querySelectorAll('[contenteditable="true"],[contenteditable=""],textarea');
    var best = null;
    var bestArea = 0;
    for (var i = 0; i < editors.length; i++) {
      var editor = editors[i];
      var er = editor.getBoundingClientRect();
      if (!er || er.width <= 0 || er.height <= 0) continue;
      var form = editor.closest("form");
      if (!form) continue;
      var fr = form.getBoundingClientRect();
      if (!fr || fr.width < 200 || fr.height <= 0) continue;
      if (fr.bottom < 0 || fr.top > window.innerHeight) continue;
      var area = fr.width * fr.height;
      if (area > bestArea) {
        best = form;
        bestArea = area;
      }
    }
    return best;
  }

  function bottomRowCenter(form, formRect) {
    var buttons = form.querySelectorAll("button");
    var top = Infinity;
    var bottom = -Infinity;
    for (var i = 0; i < buttons.length; i++) {
      var r = buttons[i].getBoundingClientRect();
      if (!r || r.width <= 0 || r.height <= 0) continue;
      if (r.top < formRect.top + formRect.height * 0.55) continue;
      if (r.bottom > formRect.bottom + 2) continue;
      if (r.top < top) top = r.top;
      if (r.bottom > bottom) bottom = r.bottom;
    }
    if (top === Infinity) return formRect.bottom - 18;
    return (top + bottom) / 2;
  }

  function findChatColumn(form) {
    var chat = document.querySelector('[data-slot="session-chat-panel"]');
    if (!chat || !chat.contains(form)) return null;
    var rect = chat.getBoundingClientRect();
    if (!rect || rect.width <= 0 || rect.height <= 0) return null;
    return rect;
  }

  function observeLayout(nodes) {
    if (typeof ResizeObserver !== "function") return;
    var changed = nodes.length !== observedLayout.length;
    if (!changed) {
      for (var i = 0; i < nodes.length; i++) {
        if (nodes[i] !== observedLayout[i]) { changed = true; break; }
      }
    }
    if (!layoutObserver) layoutObserver = new ResizeObserver(schedulePlace);
    if (!changed) return;
    for (var j = 0; j < observedLayout.length; j++) {
      try { layoutObserver.unobserve(observedLayout[j]); } catch (e) {}
    }
    observedLayout = [];
    for (var k = 0; k < nodes.length; k++) {
      if (!nodes[k]) continue;
      try { layoutObserver.observe(nodes[k]); observedLayout.push(nodes[k]); } catch (e) {}
    }
  }

  function clampPosition(x, y) {
    var edge = 8;
    var w = wrap.offsetWidth || 242;
    var h = wrap.offsetHeight || 56;
    var maxX = Math.max(edge, window.innerWidth - w - edge);
    var maxY = Math.max(edge, window.innerHeight - h - edge);
    var cx = Math.min(Math.max(x, edge), maxX);
    var cy = Math.min(Math.max(y, edge), maxY);
    return { x: Math.round(cx), y: Math.round(cy) };
  }

  function applyPosition(x, y) {
    wrap.style.left = x + "px";
    wrap.style.top = y + "px";
  }

  function place() {
    if (disposed || !document.body) return;
    if (dragState && dragState.moved) return;
    var w = wrap.offsetWidth || 242;
    var h = wrap.offsetHeight || 56;
    if (userPos) {
      var saved = clampPosition(userPos.x, userPos.y);
      applyPosition(saved.x, saved.y);
      return;
    }
    var form = findComposer();
    var chat = document.querySelector('[data-slot="session-chat-panel"]');
    observeLayout([form, chat]);
    var x;
    var y;
    if (form) {
      var column = findChatColumn(form);
      var fr = form.getBoundingClientRect();
      var gap = 12;
      var edge = 8;
      var columnLeft = column ? column.left : 0;
      var columnRight = column ? column.right : window.innerWidth - edge;
      var beside = fr.right + gap + w <= columnRight;
      if (!beside && fr.right + 6 + w <= columnRight) {
        gap = 6;
        beside = true;
      }
      if (beside) {
        x = fr.right + gap;
        y = bottomRowCenter(form, fr) - (h - 17);
        if (fr.height >= h + 4) {
          if (y < fr.top + 2) y = fr.top + 2;
          if (y + h > fr.bottom - 2) y = fr.bottom - 2 - h;
        }
      } else {
        x = fr.right - w;
        y = fr.top - h - 8;
      }
      if (x < columnLeft + edge) x = columnLeft + edge;
      if (x + w > columnRight) x = columnRight - w;
    } else {
      x = window.innerWidth - w - 16;
      y = window.innerHeight - h - 96;
    }
    var clamped = clampPosition(x, y);
    applyPosition(clamped.x, clamped.y);
  }

  function schedulePlace() {
    if (disposed || placePending) return;
    placePending = setTimeout(function () {
      placePending = null;
      place();
    }, 0);
  }

  function detachClickSwallow() {
    window.removeEventListener("click", swallowClick, true);
    if (suppressTimer) {
      clearTimeout(suppressTimer);
      suppressTimer = null;
    }
    suppressClick = false;
  }

  function swallowClick(event) {
    if (event && typeof event.preventDefault === "function") event.preventDefault();
    if (event && typeof event.stopPropagation === "function") event.stopPropagation();
    detachClickSwallow();
  }

  function setOpen(next, persist) {
    if (disposed) return;
    next = !!next;
    if (!next && dragState) endDrag(null);
    open = next;
    if (open) place();
    if (open) wrap.classList.add("is-open");
    else wrap.classList.remove("is-open");
    wrap.setAttribute("aria-hidden", open ? "false" : "true");
    if (persist !== false) saveVisible(open);
  }

  function isToggleShortcut(event) {
    return !!event && event.code === "KeyI" && event.altKey === true;
  }

  function onKeyDown(event) {
    if (!isToggleShortcut(event)) return;
    if (typeof event.preventDefault === "function") event.preventDefault();
    if (typeof event.stopPropagation === "function") event.stopPropagation();
    if (event.repeat) return;
    setOpen(!open);
  }

  function onKeyUp(event) {
    if (!isToggleShortcut(event)) return;
    if (typeof event.preventDefault === "function") event.preventDefault();
    if (typeof event.stopPropagation === "function") event.stopPropagation();
  }

  function onCardPointerDown(event) {
    if (disposed || !open || dragState) return;
    if (!event) return;
    if (event.button !== undefined && event.button !== 0) return;
    if (event.target && typeof event.target.closest === "function" && event.target.closest("button")) return;
    detachClickSwallow();
    var rect = wrap.getBoundingClientRect();
    dragState = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      originX: rect.left,
      originY: rect.top,
      x: rect.left,
      y: rect.top,
      moved: false,
    };
  }

  function onPointerMove(event) {
    if (!dragState || !event || event.pointerId !== dragState.pointerId) return;
    var dx = event.clientX - dragState.startX;
    var dy = event.clientY - dragState.startY;
    if (!dragState.moved) {
      if (Math.abs(dx) < DRAG_THRESHOLD && Math.abs(dy) < DRAG_THRESHOLD) return;
      dragState.moved = true;
      wrap.classList.add("is-dragging");
      try { card.setPointerCapture(event.pointerId); } catch (e) {}
    }
    if (typeof event.preventDefault === "function") event.preventDefault();
    var next = clampPosition(dragState.originX + dx, dragState.originY + dy);
    dragState.x = next.x;
    dragState.y = next.y;
    applyPosition(next.x, next.y);
  }

  function endDrag(event) {
    if (!dragState) return;
    if (event && event.pointerId !== undefined && event.pointerId !== dragState.pointerId) return;
    var state = dragState;
    dragState = null;
    wrap.classList.remove("is-dragging");
    try {
      if (card.hasPointerCapture && card.hasPointerCapture(state.pointerId)) card.releasePointerCapture(state.pointerId);
    } catch (e) {}
    if (!state.moved) return;
    userPos = clampPosition(state.x, state.y);
    applyPosition(userPos.x, userPos.y);
    savePosition(userPos.x, userPos.y);
    suppressClick = true;
    window.addEventListener("click", swallowClick, true);
    if (suppressTimer) clearTimeout(suppressTimer);
    suppressTimer = setTimeout(function () {
      suppressTimer = null;
      window.removeEventListener("click", swallowClick, true);
      suppressClick = false;
    }, 120);
  }

  function statusTitle(stateLabel) {
    if (!cfg.token) {
      return "Плагин openvold-panel установлен без токена control API. Переустановите openvold через install.ps1.";
    }
    if (!state.online) {
      var base = "openvold · " + (stateLabel || (state.loaded ? "Нет связи" : "Подключение…"));
      base += "\nНет связи с control API: " + cfg.controlUrl;
      if (state.error) base += "\n" + state.error;
      base += "\nby voldcore — https://github.com/voldcore/openvold";
      return base;
    }
    var status = state.status || {};
    var lines = [];
    var ip = primaryEgress(status);
    lines.push("openvold · " + (stateLabel || "Подключено"));
    lines.push("Внешний IP: " + (ip || "нет данных"));
    lines.push("Эпоха: " + (status.epoch !== undefined && status.epoch !== null ? status.epoch : 0));
    if (status.warp) {
      lines.push("WARP: активно " + status.warp.active + " из " + status.warp.size + ", резерв " + status.warp.standby + ", остывает " + status.warp.cooling);
    }
    lines.push("Авто-ротация: " + (status.auto ? "включена" : "выключена"));
    lines.push("Ротаций: авто " + (status.auto_rotations || 0) + ", вручную " + (status.manual_rotations || 0));
    if (status.last_rotate) lines.push("Последняя ротация: " + formatTime(status.last_rotate));
    if (status.last_reason) lines.push("Причина: " + status.last_reason);
    if (status.last_error) lines.push("Последняя ошибка: " + status.last_error);
    if (status.cooldown_seconds > 0) lines.push("Cooldown: " + Math.ceil(status.cooldown_seconds) + " с");
    if (state.error) lines.push("Ошибка действия: " + state.error);
    if (status.version) lines.push("Версия: " + status.version);
    lines.push("by voldcore — https://github.com/voldcore/openvold");
    return lines.join("\n");
  }

  function render() {
    if (disposed) return;
    var status = state.status;
    var tokenMissing = !cfg.token;
    var flashing = state.errorAt > 0 && Date.now() - state.errorAt < ERROR_FLASH_MS && !!state.error;
    var rotating = state.busy === "rotate" || !!(status && status.rotating);
    var isOn = !!(status && status.auto);

    var dotClass = "ovp-dot";
    var stateText = "Подключение…";
    if (tokenMissing) {
      dotClass += " is-err";
      stateText = "Нет токена";
    } else if (!state.online) {
      dotClass += state.loaded ? " is-err" : " is-warn";
      stateText = state.loaded ? "Нет связи" : "Подключение…";
    } else if (flashing) {
      dotClass += " is-err";
      stateText = "Ошибка";
    } else if (rotating) {
      dotClass += " is-warn";
      stateText = "Ротация…";
    } else if (isOn) {
      dotClass += " is-ok";
      stateText = "Авто";
    } else {
      dotClass += " is-ok";
      stateText = "Подключено";
    }
    dotEl.className = dotClass;

    var ip = state.online ? primaryEgress(status) : "";
    var shortIp;
    if (tokenMissing) {
      shortIp = "нет токена";
    } else if (!state.online) {
      shortIp = state.loaded ? "нет связи" : "подключение…";
    } else {
      shortIp = ip ? shortAddress(ip) : "—";
    }
    ipEl.textContent = shortIp;

    var tip = statusTitle(stateText);
    wrap.title = tip;
    card.title = tip;
    headEl.title = tip + "\nКлик — открыть дашборд в браузере · Перетащите карточку, чтобы переместить";

    var rotateDisabled = tokenMissing || !state.online || state.busy !== "" || !!(status && status.rotating);
    rotateBtn.disabled = rotateDisabled;
    rotateBtn.setAttribute("aria-busy", rotating ? "true" : "false");
    rotateBtn.title = tokenMissing ? "Нет токена control API" : "Принудительно сменить внешний IP (WARP)";
    rotateLabel.textContent = rotating ? "Меняю…" : "Сменить IP";
    spinnerEl.style.display = rotating ? "inline-block" : "none";

    var autoDisabled = tokenMissing || !state.online || state.busy !== "";
    autoBtn.disabled = autoDisabled;
    autoBtn.className = "ovp-btn ovp-btn-tonal" + (isOn ? " is-on" : "");
    autoBtn.setAttribute("aria-pressed", isOn ? "true" : "false");
    autoBtn.title = isOn ? "Авто-ротация включена: смена IP перед новым чатом и при 429/блокировке" : "Авто-ротация выключена: при 429 ошибка уходит в чат";
    schedulePlace();
  }

  function setFlashError(message) {
    state.error = message || "";
    state.errorAt = message ? Date.now() : 0;
    if (flashTimer) {
      clearTimeout(flashTimer);
      flashTimer = null;
    }
    if (message) {
      flashTimer = setTimeout(function () {
        flashTimer = null;
        state.error = "";
        state.errorAt = 0;
        render();
      }, ERROR_FLASH_MS);
    }
  }

  function abortInflight() {
    if (inflight) {
      try { inflight.abort(); } catch (e) {}
      inflight = null;
    }
  }

  function abortAction() {
    if (action) {
      try { action.abort(); } catch (e) {}
      action = null;
    }
  }

  function request(method, path, body, timeoutMs, isAction) {
    var controller = new AbortController();
    if (isAction) {
      abortAction();
      action = controller;
    } else {
      abortInflight();
      inflight = controller;
    }
    var timedOut = false;
    var timer = setTimeout(function () {
      timedOut = true;
      try { controller.abort(); } catch (e) {}
    }, timeoutMs);
    var headers = { "Authorization": "Bearer " + cfg.token };
    var init = { method: method, headers: headers, signal: controller.signal, cache: "no-store" };
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body);
    }
    return fetch(cfg.controlUrl + path, init).then(function (response) {
      return response.text().then(function (text) {
        var payload = null;
        if (text) {
          try { payload = JSON.parse(text); } catch (e) {}
        }
        if (!response.ok) {
          var message = payload && payload.error ? String(payload.error) : "HTTP " + response.status;
          var error = new Error(message);
          error.isHttp = true;
          error.status = response.status;
          error.payload = payload;
          throw error;
        }
        return payload || {};
      });
    }).catch(function (error) {
      if (timedOut) {
        var timeoutError = new Error("таймаут запроса");
        timeoutError.isTimeout = true;
        throw timeoutError;
      }
      throw error;
    }).finally(function () {
      clearTimeout(timer);
      if (isAction && action === controller) action = null;
      if (!isAction && inflight === controller) inflight = null;
    });
  }

  function refresh() {
    if (disposed || !cfg.token) return Promise.resolve();
    if (inflight) return Promise.resolve();
    return request("GET", "/status", undefined, 6000, false).then(function (payload) {
      if (disposed) return;
      state.loaded = true;
      state.online = true;
      state.status = payload;
      state.error = state.errorAt && Date.now() - state.errorAt < ERROR_FLASH_MS ? state.error : "";
      render();
    }).catch(function (error) {
      if (disposed) return;
      if (ctxSignal && ctxSignal.aborted) return;
      state.loaded = true;
      state.online = false;
      state.error = error && error.message ? error.message : "Нет связи";
      tryStartService();
      render();
    });
  }

  function runAction(label, task) {
    if (disposed || !cfg.token) return;
    if (state.busy) return;
    state.busy = label;
    setFlashError("");
    render();
    task().then(function (payload) {
      if (disposed) return;
      state.busy = "";
      state.loaded = true;
      state.online = true;
      if (payload && payload.status) state.status = payload.status;
      render();
      refresh();
    }).catch(function (error) {
      if (disposed) return;
      state.busy = "";
      if (error && error.isHttp) {
        state.loaded = true;
        state.online = true;
        if (error.payload && error.payload.status) state.status = error.payload.status;
      } else {
        state.online = false;
      }
      setFlashError(error && error.message ? error.message : "неизвестная ошибка");
      render();
    });
  }

  function showDashboard() {
    if (!cfg.token) {
      setFlashError("Нет токена control API");
      render();
      return;
    }
    runAction("open", function () {
      return request("POST", "/api/open-dashboard", undefined, 8000, true);
    });
  }

  headEl.addEventListener("click", function (event) {
    if (event && typeof event.stopPropagation === "function") event.stopPropagation();
    if (suppressClick) {
      if (event && typeof event.preventDefault === "function") event.preventDefault();
      return;
    }
    showDashboard();
  });

  headEl.addEventListener("keydown", function (event) {
    if (!event) return;
    if (event.key !== "Enter" && event.key !== " ") return;
    if (typeof event.preventDefault === "function") event.preventDefault();
    showDashboard();
  });

  rotateBtn.addEventListener("click", function () {
    runAction("rotate", function () {
      return request("POST", "/rotate", undefined, 95000, true);
    });
  });

  autoBtn.addEventListener("click", function () {
    var next = !(state.status && state.status.auto);
    runAction("auto", function () {
      return request("POST", "/auto", { enabled: next }, 10000, true);
    });
  });

  function startPolling() {
    if (pollTimer) clearInterval(pollTimer);
    pollTimer = setInterval(function () {
      if (disposed) return;
      if (state.busy === "rotate") return;
      refresh();
    }, POLL_MS);
  }

  function onSignalAbort() {
    dispose();
  }
  if (ctxSignal) {
    if (ctxSignal.aborted) {
      disposed = true;
    } else {
      ctxSignal.addEventListener("abort", onSignalAbort);
    }
  }

  function dispose() {
    if (disposed) return;
    disposed = true;
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
    if (flashTimer) {
      clearTimeout(flashTimer);
      flashTimer = null;
    }
    if (placeTimer) {
      clearInterval(placeTimer);
      placeTimer = null;
    }
    if (placePending) {
      clearTimeout(placePending);
      placePending = null;
    }
    if (layoutObserver) {
      layoutObserver.disconnect();
      layoutObserver = null;
      observedLayout = [];
    }
    detachClickSwallow();
    dragState = null;
    wrap.classList.remove("is-dragging");
    wrap.removeEventListener("pointerdown", onCardPointerDown);
    window.removeEventListener("pointermove", onPointerMove, true);
    window.removeEventListener("pointerup", endDrag, true);
    window.removeEventListener("pointercancel", endDrag, true);
    window.removeEventListener("keydown", onKeyDown, true);
    window.removeEventListener("keyup", onKeyUp, true);
    window.removeEventListener("resize", schedulePlace);
    window.removeEventListener("scroll", schedulePlace, true);
    if (wrap.parentNode) wrap.parentNode.removeChild(wrap);
    abortInflight();
    abortAction();
    if (ctxSignal) ctxSignal.removeEventListener("abort", onSignalAbort);
  }

  open = initialOpenState();
  render();
  startPolling();
  if (cfg.token) refresh();

  if (!disposed && document.body) {
    document.body.appendChild(wrap);
    wrap.addEventListener("pointerdown", onCardPointerDown);
    window.addEventListener("pointermove", onPointerMove, true);
    window.addEventListener("pointerup", endDrag, true);
    window.addEventListener("pointercancel", endDrag, true);
    window.addEventListener("keydown", onKeyDown, true);
    window.addEventListener("keyup", onKeyUp, true);
    window.addEventListener("resize", schedulePlace);
    window.addEventListener("scroll", schedulePlace, true);
    place();
    wrap.setAttribute("aria-hidden", open ? "false" : "true");
    if (open) wrap.classList.add("is-open");
    placeTimer = setInterval(function () {
      if (!disposed && document.visibilityState !== "hidden") place();
    }, 600);
    schedulePlace();
  }

  wrap.__openvoldDispose = dispose;
  host.__openvoldDispose = dispose;
  return host;
}

module.exports = {
  default: Gui.Plugin.define({
    setup: function (ctx) {
      var instances = [];
      ctx.add(Gui.Style, CSS);
      ctx.add(Gui.Slot, {
        at: "window.bottom",
        order: 0,
        render: function () {
          var node = createPanel(ctx.options, ctx.signal);
          instances.push(node);
          return node;
        },
      });
      ctx.signal.addEventListener("abort", function () {
        for (var i = 0; i < instances.length; i++) {
          var instance = instances[i];
          if (instance && typeof instance.__openvoldDispose === "function") {
            try { instance.__openvoldDispose(); } catch (e) {}
          }
        }
        instances.length = 0;
      });
    },
  }),
};
