(function () {
  "use strict";

  var REFRESH_MS = 1500;
  var FEED_LIMIT = 50;
  var numberFormat = new Intl.NumberFormat("ru-RU");
  var compactFormat = new Intl.NumberFormat("ru-RU", { notation: "compact", maximumFractionDigits: 1 });

  var state = {
    data: null,
    online: true,
    everLoaded: false,
    busy: "",
    refreshing: false,
    feedKeys: [],
    feedSignature: "",
    toastTimer: null,
    bumpTimers: new WeakMap()
  };

  function byId(id) {
    return document.getElementById(id);
  }

  var el = {
    livePill: byId("livePill"),
    liveText: byId("liveText"),
    versionPill: byId("versionPill"),
    refreshBtn: byId("refreshBtn"),
    heroPrefix: byId("heroPrefix"),
    heroPrefixSub: byId("heroPrefixSub"),
    todayTotal: byId("todayTotal"),
    todayIn: byId("todayIn"),
    todayOut: byId("todayOut"),
    todayRequests: byId("todayRequests"),
    allTotal: byId("allTotal"),
    allIn: byId("allIn"),
    allOut: byId("allOut"),
    totalRequests: byId("totalRequests"),
    todayReqSmall: byId("todayReqSmall"),
    totalErrors: byId("totalErrors"),
    autoSaves: byId("autoSaves"),
    todaySaves: byId("todaySaves"),
    avgTtft: byId("avgTtft"),
    ttftSamples: byId("ttftSamples"),
    feedCount: byId("feedCount"),
    feedScroll: byId("feedScroll"),
    feedList: byId("feedList"),
    feedEmpty: byId("feedEmpty"),
    autoState: byId("autoState"),
    poolPrefix: byId("poolPrefix"),
    stackChip: byId("stackChip"),
    poolSizeChip: byId("poolSizeChip"),
    epochChip: byId("epochChip"),
    rotateBtn: byId("rotateBtn"),
    rotateLabel: byId("rotateLabel"),
    autoBtn: byId("autoBtn"),
    autoLabel: byId("autoLabel"),
    lastRotate: byId("lastRotate"),
    resetBtn: byId("resetBtn"),
    nodeCount: byId("nodeCount"),
    poolActive: byId("poolActive"),
    poolStandby: byId("poolStandby"),
    poolCooling: byId("poolCooling"),
    nodeList: byId("nodeList"),
    footerUpdated: byId("footerUpdated"),
    toast: byId("toast"),
    resetDialog: byId("resetDialog")
  };

  function toNumber(value) {
    var n = Number(value);
    return isFinite(n) && n > 0 ? n : 0;
  }

  function fmtFull(value) {
    return numberFormat.format(Math.round(toNumber(value)));
  }

  function fmtMetric(value) {
    var n = toNumber(value);
    if (n >= 1e9) return compactFormat.format(n);
    return fmtFull(n);
  }

  function fmtShort(value) {
    var n = toNumber(value);
    if (n >= 10000) return compactFormat.format(n);
    return fmtFull(n);
  }

  function pad2(value) {
    return value < 10 ? "0" + value : String(value);
  }

  function parseDate(value) {
    if (!value) return null;
    var date = new Date(value);
    return isNaN(date.getTime()) ? null : date;
  }

  function formatClock(value) {
    var date = parseDate(value);
    if (!date) return "—";
    return pad2(date.getHours()) + ":" + pad2(date.getMinutes()) + ":" + pad2(date.getSeconds());
  }

  function formatDateTime(value) {
    var date = parseDate(value);
    if (!date) return "";
    return pad2(date.getDate()) + "." + pad2(date.getMonth() + 1) + " " + formatClock(date);
  }

  function coolingLabel(until) {
    var date = parseDate(until);
    if (!date) return "остывает после 429";
    var ms = date.getTime() - Date.now();
    if (ms <= 0) return "скоро вернётся в пул";
    var minutes = Math.ceil(ms / 60000);
    return "вернётся через " + minutes + " мин";
  }

  function setMetric(node, text, fullTitle) {
    if (!node) return;
    var changed = node.textContent !== text;
    if (changed) {
      node.textContent = text;
      if (state.everLoaded && state.data && node.classList.contains("metric-value") === false) {
        animateBump(node);
      } else if (state.everLoaded && state.data) {
        animateBump(node);
      }
    }
    if (fullTitle !== undefined) node.title = fullTitle;
  }

  function animateBump(node) {
    var previous = state.bumpTimers.get(node);
    if (previous) clearTimeout(previous);
    node.classList.remove("bump");
    void node.offsetWidth;
    node.classList.add("bump");
    var timer = setTimeout(function () {
      node.classList.remove("bump");
      state.bumpTimers.delete(node);
    }, 420);
    state.bumpTimers.set(node, timer);
  }

  function toast(message, kind) {
    if (!el.toast) return;
    el.toast.textContent = message;
    el.toast.className = "toast is-visible" + (kind ? " " + kind : "");
    if (state.toastTimer) clearTimeout(state.toastTimer);
    state.toastTimer = setTimeout(function () {
      el.toast.className = "toast";
      state.toastTimer = null;
    }, 3800);
  }

  function api(path, options, timeoutMs) {
    var controller = new AbortController();
    var timedOut = false;
    var timer = setTimeout(function () {
      timedOut = true;
      try { controller.abort(); } catch (e) {}
    }, timeoutMs || 8000);
    var opts = options || {};
    var headers = { "Accept": "application/json" };
    var init = { method: opts.method || "GET", headers: headers, cache: "no-store", credentials: "same-origin", signal: controller.signal };
    if (opts.body !== undefined) {
      headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(opts.body);
    }
    return fetch(path, init).then(function (response) {
      return response.text().then(function (text) {
        var payload = null;
        if (text) {
          try { payload = JSON.parse(text); } catch (e) {}
        }
        if (!response.ok) {
          var message = payload && payload.error ? String(payload.error) : "HTTP " + response.status;
          var error = new Error(message);
          error.status = response.status;
          error.payload = payload;
          throw error;
        }
        return payload || {};
      });
    }).catch(function (error) {
      if (timedOut) throw new Error("превышено время ожидания");
      throw error;
    }).finally(function () {
      clearTimeout(timer);
    });
  }

  function setOnline() {
    var wasOnline = state.online;
    state.online = true;
    if (state.everLoaded && !wasOnline) toast("Связь с openvold восстановлена", "is-ok");
    state.everLoaded = true;
  }

  function setOffline(manual) {
    var wasOnline = state.online;
    state.online = false;
    render();
    if (wasOnline || manual) toast("Нет связи с openvold. Переподключаюсь…", "is-error");
  }

  function refresh(manual) {
    if (state.refreshing) return Promise.resolve();
    state.refreshing = true;
    if (manual && el.refreshBtn) el.refreshBtn.classList.add("is-spinning");
    return api("/api/stats", undefined, 6000).then(function (payload) {
      state.refreshing = false;
      if (el.refreshBtn) el.refreshBtn.classList.remove("is-spinning");
      setOnline();
      if (payload && typeof payload === "object") state.data = payload;
      render();
    }).catch(function (error) {
      state.refreshing = false;
      if (el.refreshBtn) el.refreshBtn.classList.remove("is-spinning");
      setOffline(!!manual);
      if (manual) toast("Не удалось обновить: " + (error && error.message ? error.message : "нет связи"), "is-error");
    });
  }

  function span(className, text) {
    var node = document.createElement("span");
    node.className = className;
    if (text !== undefined && text !== null) node.textContent = text;
    return node;
  }

  function feedKey(entry) {
    return [
      entry.time, entry.model, entry.status, entry.kind, entry.tokens,
      entry.input_tokens, entry.output_tokens, entry.latency_ms, entry.ip_prefix
    ].join("|");
  }

  function statusBadge(entry) {
    var kind = entry.kind === "saved" ? "saved" : entry.kind === "error" ? "error" : "ok";
    var badge = span("badge badge-" + kind);
    badge.appendChild(span("badge-dot"));
    var label = entry.status_label || (kind === "saved" ? "429 -> Смена IP" : kind === "error" ? "ERROR" : "200 OK");
    badge.appendChild(document.createTextNode(label));
    return badge;
  }

  function buildFeedRow(entry, isNew) {
    var row = document.createElement("div");
    row.className = "feed-row" +
      (entry.kind === "saved" ? " saved" : entry.kind === "error" ? " error" : "") +
      (isNew ? " is-new" : "");

    var timeCell = span("cell-time", formatClock(entry.time));
    var fullTime = parseDate(entry.time);
    timeCell.title = fullTime ? fullTime.toLocaleString("ru-RU") : "";
    row.appendChild(timeCell);

    var modelText = entry.model || "—";
    var modelCell = span("cell-model", modelText);
    modelCell.title = entry.model || "модель не определена";
    row.appendChild(modelCell);

    var ipText = entry.ip_prefix || "—";
    var ipCell = span("cell-ip" + (entry.ip_prefix ? "" : " is-empty"), ipText);
    ipCell.title = ipText;
    row.appendChild(ipCell);

    var tokens = document.createElement("div");
    tokens.className = "cell-tokens";
    var input = toNumber(entry.input_tokens);
    var output = toNumber(entry.output_tokens);
    var total = toNumber(entry.tokens) || input + output;
    if (total === 0) {
      tokens.appendChild(span("tok-none", "—"));
    } else {
      tokens.appendChild(span("tok-in", "↑" + fmtShort(input)));
      tokens.appendChild(span("tok-out", "↓" + fmtShort(output)));
    }
    tokens.title = "Вход: " + fmtFull(input) + " · Выход: " + fmtFull(output) + " · Всего: " + fmtFull(total);
    row.appendChild(tokens);

    var latency = span("cell-latency", fmtFull(entry.latency_ms) + " ms");
    if (toNumber(entry.ttft_ms) > 0) latency.title = "TTFT: " + fmtFull(entry.ttft_ms) + " мс";
    row.appendChild(latency);

    var statusWrap = document.createElement("div");
    statusWrap.className = "cell-status";
    statusWrap.appendChild(statusBadge(entry));
    row.appendChild(statusWrap);

    var details = [
      "Модель: " + modelText,
      "IP-префикс: " + ipText,
      "Токены: вход " + fmtFull(input) + ", выход " + fmtFull(output) + ", всего " + fmtFull(total),
      "Задержка: " + fmtFull(entry.latency_ms) + " мс" + (toNumber(entry.ttft_ms) > 0 ? " · TTFT " + fmtFull(entry.ttft_ms) + " мс" : ""),
      "Статус: " + (entry.status_label || String(entry.status || ""))
    ];
    if (entry.tier) details.push("Tier: " + entry.tier);
    row.title = details.join("\n");
    return row;
  }

  function renderFeed(feed) {
    var list = Array.isArray(feed) ? feed.slice(0, FEED_LIMIT) : [];
    el.feedCount.textContent = list.length + " / " + FEED_LIMIT;
    el.feedEmpty.classList.toggle("is-visible", list.length === 0);
    var keys = [];
    for (var i = 0; i < list.length; i++) keys.push(feedKey(list[i]));
    var signature = keys.join("\n");
    if (signature === state.feedSignature) return;

    var previous = Object.create(null);
    for (var p = 0; p < state.feedKeys.length; p++) previous[state.feedKeys[p]] = true;

    var fragment = document.createDocumentFragment();
    for (var j = 0; j < list.length; j++) {
      fragment.appendChild(buildFeedRow(list[j], !previous[keys[j]]));
    }
    el.feedList.textContent = "";
    el.feedList.appendChild(fragment);
    state.feedKeys = keys;
    state.feedSignature = signature;
    el.feedScroll.scrollTop = 0;
  }

  function renderStats(data) {
    var today = data.today || {};
    var all = data.all_time || {};

    setMetric(el.todayTotal, fmtMetric(today.total_tokens), fmtFull(today.total_tokens) + " токенов сегодня");
    setMetric(el.todayIn, fmtFull(today.input_tokens));
    setMetric(el.todayOut, fmtFull(today.output_tokens));
    setMetric(el.todayRequests, fmtFull(today.requests));

    setMetric(el.allTotal, fmtMetric(all.total_tokens), fmtFull(all.total_tokens) + " токенов за всё время");
    setMetric(el.allIn, fmtFull(all.input_tokens));
    setMetric(el.allOut, fmtFull(all.output_tokens));

    setMetric(el.totalRequests, fmtMetric(all.requests), "Успешно: " + fmtFull(all.success) + " · Ошибок: " + fmtFull(all.errors));
    setMetric(el.todayReqSmall, fmtFull(today.requests));
    setMetric(el.totalErrors, fmtFull(all.errors));

    setMetric(el.autoSaves, fmtMetric(all.auto_saves), "Запросов, спасённых после upstream 429: " + fmtFull(all.auto_saves));
    setMetric(el.todaySaves, fmtFull(today.auto_saves));

    setMetric(el.avgTtft, fmtFull(Math.round(toNumber(all.avg_ttft_ms))));
    var ttftValue = el.avgTtft.parentElement;
    if (ttftValue) ttftValue.title = "Сегодня: " + fmtFull(Math.round(toNumber(today.avg_ttft_ms))) + " мс · замеров сегодня: " + fmtFull(today.ttft_count) + " · за всё время: " + fmtFull(all.ttft_count);
    setMetric(el.ttftSamples, fmtFull(all.ttft_count));
    if (el.footerUpdated) {
      var updated = parseDate(data.updated_at);
      el.footerUpdated.textContent = updated ? "обновлено " + formatClock(updated) : "обновлено —";
    }
  }

  function renderControl(data) {
    var warp = data.warp;
    var auto = !!data.auto;
    var busy = state.busy;
    var offline = !state.online;

    if (el.versionPill) el.versionPill.textContent = data.version ? String(data.version) : "v—";

    el.livePill.classList.toggle("is-offline", offline);
    el.liveText.textContent = offline ? "OFFLINE" : "LIVE";

    el.autoState.textContent = auto ? "Авто вкл" : "Авто выкл";
    el.autoState.className = "state-pill " + (auto ? "is-on" : "is-off");
    el.autoBtn.classList.toggle("is-on", auto);
    el.autoBtn.setAttribute("aria-pressed", auto ? "true" : "false");

    var rotateText = data.last_rotate ? "Последняя ротация: " + formatDateTime(data.last_rotate) : "Последняя ротация: —";
    el.lastRotate.textContent = rotateText;
    var tooltip = [];
    if (data.last_reason) tooltip.push("Причина: " + data.last_reason);
    if (data.last_error) tooltip.push("Последняя ошибка: " + data.last_error);
    tooltip.push("Авто-ротаций: " + fmtFull(data.auto_rotations) + " · ручных: " + fmtFull(data.manual_rotations));
    if (data.cooldown_seconds > 0) tooltip.push("Cooldown: " + Math.ceil(toNumber(data.cooldown_seconds)) + " с");
    el.lastRotate.title = tooltip.join("\n");

    var rotating = busy === "rotate" || !!data.rotating;
    el.rotateBtn.disabled = offline || busy !== "" || rotating || !(warp && warp.enabled);
    el.rotateBtn.classList.toggle("is-busy", busy === "rotate");
    el.rotateLabel.textContent = busy === "rotate" ? "Меняю IP…" : "Сменить IP";
    el.autoBtn.disabled = offline || busy !== "";
    el.autoLabel.textContent = "Авто";
    el.resetBtn.disabled = offline || busy !== "";

    if (el.stackChip) el.stackChip.textContent = warp && warp.enabled ? String(warp.stack || "warp").toUpperCase() : "WARP —";
    if (el.poolSizeChip) el.poolSizeChip.textContent = warp && warp.enabled ? "пул " + toNumber(warp.size) : "пул —";
    if (el.epochChip) el.epochChip.textContent = "epoch " + toNumber(data.epoch);
  }

  function renderPool(warp) {
    var enabled = !!(warp && warp.enabled);
    var nodes = enabled && Array.isArray(warp.nodes) ? warp.nodes : [];
    var prefix = enabled && warp.prefix ? String(warp.prefix) : "—";

    el.heroPrefix.textContent = prefix;
    el.heroPrefix.title = prefix;
    el.poolPrefix.textContent = prefix;
    el.poolPrefix.title = prefix;

    if (enabled) {
      el.heroPrefixSub.textContent = [
        String(warp.stack || "warp").toUpperCase(),
        "узлов " + nodes.length,
        "резерв " + toNumber(warp.standby),
        "остывает " + toNumber(warp.cooling)
      ].join(" · ");
    } else {
      el.heroPrefixSub.textContent = "WARP выключен";
    }

    el.nodeCount.textContent = enabled ? String(nodes.length) : "0";
    el.poolActive.textContent = enabled ? String(toNumber(warp.active)) : "0";
    el.poolStandby.textContent = enabled ? String(toNumber(warp.standby)) : "0";
    el.poolCooling.textContent = enabled ? String(toNumber(warp.cooling)) : "0";

    el.nodeList.textContent = "";
    if (!enabled) {
      el.nodeList.appendChild(span("pool-empty", "WARP выключен в конфигурации шлюза — пул узлов не создан."));
      return;
    }
    if (nodes.length === 0) {
      el.nodeList.appendChild(span("pool-empty", "Пул ещё не готов: узлы появятся после первой регистрации выхода."));
      return;
    }

    var fragment = document.createDocumentFragment();
    for (var i = 0; i < nodes.length; i++) {
      var node = nodes[i] || {};
      var stateName = node.state === "active" ? "active" : node.state === "cooling" ? "cooling" : "standby";
      var row = document.createElement("div");
      row.className = "node-row " + stateName;

      row.appendChild(span("node-dot"));

      var main = document.createElement("div");
      main.className = "node-main";
      var prefixText = node.prefix || node.egress || "—";
      var prefixNode = span("node-prefix", prefixText);
      prefixNode.title = prefixText;
      main.appendChild(prefixNode);
      var subText = node.egress ? String(node.egress) : (stateName === "cooling" ? coolingLabel(node.cooling_until) : "");
      var egressNode = span("node-egress", subText);
      egressNode.title = subText;
      main.appendChild(egressNode);
      row.appendChild(main);

      var pingMS = toNumber(node.ping_ms);
      var pingNode = span("node-ping", stateName === "cooling" ? "—" : (pingMS > 0 ? "ping " + fmtFull(pingMS) + " мс" : "ping —"));
      row.appendChild(pingNode);

      var stateNode = span("node-state", stateName === "active" ? "в работе" : stateName === "cooling" ? "остывает" : "резерв");
      row.appendChild(stateNode);

      var details = ["Префикс: " + prefixText];
      if (node.egress) details.push("Egress: " + node.egress);
      if (stateName === "cooling") {
        details.push(coolingLabel(node.cooling_until));
      } else {
        details.push("Ping: " + (pingMS > 0 ? fmtFull(pingMS) + " мс" : "нет данных"));
        if (toNumber(node.ttfb_ms) > 0) details.push("TTFB: " + fmtFull(node.ttfb_ms) + " мс (" + fmtFull(node.ttfb_samples) + " замеров)");
      }
      row.title = details.join("\n");
      fragment.appendChild(row);
    }
    el.nodeList.appendChild(fragment);
  }

  function render() {
    var data = state.data || {};
    renderControl(data);
    renderStats(data);
    renderFeed(data.feed || []);
    renderPool(data.warp);
  }

  function resetStats() {
    if (state.busy || !state.online) return;
    state.busy = "reset";
    render();
    api("/api/stats/reset", { method: "POST" }, 10000).then(function (payload) {
      if (payload && payload.stats) {
        state.data = payload.stats;
        state.feedKeys = [];
        state.feedSignature = "";
        render();
      }
      toast("Статистика сброшена", "is-ok");
    }).catch(function (error) {
      toast("Не удалось сбросить статистику: " + (error && error.message ? error.message : "ошибка"), "is-error");
    }).finally(function () {
      state.busy = "";
      render();
      refresh(false);
    });
  }

  function rotateIP() {
    if (state.busy || !state.online) return;
    state.busy = "rotate";
    render();
    api("/api/rotate", { method: "POST" }, 95000).then(function (payload) {
      if (payload && payload.status) state.data = Object.assign({}, state.data || {}, payload.status);
      var rotated = payload && toNumber(payload.rotated);
      toast(rotated > 0 ? "IP сменён · узлов заменено: " + rotated : "IP сменён", "is-ok");
    }).catch(function (error) {
      if (error && error.payload && error.payload.status) state.data = Object.assign({}, state.data || {}, error.payload.status);
      toast("Не удалось сменить IP: " + (error && error.message ? error.message : "ошибка"), "is-error");
    }).finally(function () {
      state.busy = "";
      render();
      refresh(false);
    });
  }

  function toggleAuto() {
    if (state.busy || !state.online) return;
    var next = !(state.data && state.data.auto);
    state.busy = "auto";
    render();
    api("/api/auto", { method: "POST", body: { enabled: next } }, 10000).then(function (payload) {
      state.data = Object.assign({}, state.data || {}, payload.status || {}, { auto: payload.auto });
      toast(payload.auto ? "Авто-ротация включена" : "Авто-ротация выключена", "is-ok");
    }).catch(function (error) {
      toast("Не удалось переключить авто: " + (error && error.message ? error.message : "ошибка"), "is-error");
    }).finally(function () {
      state.busy = "";
      render();
      refresh(false);
    });
  }

  el.refreshBtn.addEventListener("click", function () {
    refresh(true);
  });

  el.rotateBtn.addEventListener("click", rotateIP);
  el.autoBtn.addEventListener("click", toggleAuto);

  el.resetBtn.addEventListener("click", function () {
    if (state.busy || !state.online) return;
    if (el.resetDialog && typeof el.resetDialog.showModal === "function") {
      el.resetDialog.returnValue = "";
      el.resetDialog.showModal();
    } else if (window.confirm("Сбросить статистику?")) {
      resetStats();
    }
  });

  if (el.resetDialog) {
    el.resetDialog.addEventListener("close", function () {
      var confirmed = el.resetDialog.returnValue === "confirm";
      el.resetDialog.returnValue = "";
      if (confirmed) resetStats();
    });
  }

  document.addEventListener("visibilitychange", function () {
    if (document.visibilityState === "visible") refresh(false);
  });

  render();
  refresh(false);
  setInterval(function () {
    if (document.visibilityState === "hidden") return;
    refresh(false);
  }, REFRESH_MS);
})();
