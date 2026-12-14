"use strict";

const HISTORY = 60; // seconds of speed shown in each card's graph
const ROLE = { builtin: "Built-in card", usb: "USB adapter", other: "Other adapter" };
const ICON = { wifi: "", ethernet: "", other: "" };

const state = {
  page: "network",
  adapters: [],
  history: new Map(), // adapter id -> [{rx, tx}]
  editing: null,      // adapter id whose network is being renamed
  apps: null,         // AppEntry list, loaded on first visit
  filter: "all",
  search: "",
  showSystem: false,
  icons: new Map(),   // exe key -> data URL or ""
  sites: [],
  presets: [],
  status: null,
  settings: null,
  prevBytes: new Map(), // conn id -> {rx, tx, t}
  limitEdit: "",        // "app:<row>" or "site:<index>" being edited
};

const api = () => window.go.main.App;
const $ = id => document.getElementById(id);

function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

// bytes/s -> [number, unit] in bits, as speed tests show it
function speed(bps) {
  const bits = bps * 8;
  if (bits >= 1e6) return [(bits / 1e6).toFixed(bits >= 1e8 ? 0 : 1), "Mbps"];
  if (bits >= 1e3) return [(bits / 1e3).toFixed(0), "kbps"];
  return [bits.toFixed(0), "bps"];
}

function mbps(kbps) {
  const v = kbps / 1000;
  return (v >= 10 || Number.isInteger(v) ? v.toFixed(0) : v.toFixed(1)).replace(/\.0$/, "");
}

function limitLabel(down, up) {
  if (!down && !up) return "";
  const parts = [];
  if (down) parts.push("↓ " + mbps(down));
  if (up) parts.push("↑ " + mbps(up));
  return parts.join("  ") + " Mbps";
}

function limitButton(kind, i, down, up) {
  const l = limitLabel(down, up);
  return `<button class="limit-btn ${l ? "on" : ""}" data-limit="${kind}:${i}" title="Speed limit">
    <span class="btn-ic">\uEC4A</span>${l || "No limit"}</button>`;
}

function limitEditor(kind, i, down, up) {
  return `<form class="limit-edit" data-limitform="${kind}:${i}">
    <span class="le-title">Speed limit</span>
    <label>Download <input name="down" type="number" min="0.1" max="1000" step="0.1" value="${down ? mbps(down) : ""}" placeholder="No limit" /> Mbps</label>
    <label>Upload <input name="up" type="number" min="0.1" max="1000" step="0.1" value="${up ? mbps(up) : ""}" placeholder="No limit" /> Mbps</label>
    <button type="submit" class="btn primary small">Save</button>
    <button type="button" class="btn small" data-nolimit>No limit</button>
    <button type="button" class="btn small" data-cancel>Cancel</button>
  </form>`;
}

function networkLabel(a) {
  if (a.status !== "connected") return "not connected";
  return a.nickname || a.ssid || "wired network";
}

/* ---------- Network page ---------- */

function signalBars(q) {
  if (q < 0) return "";
  const n = q >= 80 ? 4 : q >= 55 ? 3 : q >= 30 ? 2 : 1;
  return `<span class="bars" title="Signal ${q}%">${[1, 2, 3, 4].map(i => `<i class="${i <= n ? "on" : ""}"></i>`).join("")}</span>`;
}

function networkBlock(a) {
  if (a.status !== "connected") return `<span class="ssid none">Not connected</span>`;
  if (state.editing === a.id) {
    return `<form class="rename" data-id="${esc(a.id)}">
      <input name="name" maxlength="40" value="${esc(a.nickname || a.ssid)}" placeholder="Name this network" />
      <button type="submit" class="btn save">Save</button>
      <button type="button" class="btn cancel">Cancel</button>
    </form>`;
  }
  const base = a.medium === "wifi" ? (a.ssid || "Wi-Fi network") : "Wired network";
  const title = a.nickname || base;
  const sub = a.nickname ? `<div class="ssid-sub">${a.medium === "wifi" ? "Wi-Fi" : "Network"}: ${esc(base)}</div>` : "";
  const pen = a.networkKey ? `<button class="icon-btn" data-rename="${esc(a.id)}" title="Name this network"></button>` : "";
  return `<div class="network-col"><div class="net-name"><span class="ssid">${esc(title)}</span>${pen}</div>${sub}</div>${signalBars(a.signal)}`;
}

function cardHTML(a) {
  const on = a.status === "connected";
  const [dn, du] = speed(a.rxBps);
  const [up, uu] = speed(a.txBps);
  const details = on ? [
    ["IP address", a.ipv4 ? `${a.ipv4}/${a.prefix}` : "—"],
    ["Gateway", a.gateway || "—"],
    ["DNS", a.dns.length ? a.dns.slice(0, 2).join(", ") : "—"],
    ["Link speed", a.linkMbps ? `${a.linkMbps} Mbps` : "—"],
  ] : [["MAC address", a.mac || "—"], ["Adapter", a.description]];

  return `
    <article class="card ${a.kind} ${on ? "" : "off"}" data-id="${esc(a.id)}">
      <div class="card-top">
        <div class="kind-ic">${ICON[a.medium] || ICON.other}</div>
        <div class="title">
          <div class="role">${ROLE[a.kind]}</div>
          <div class="winname" title="${esc(a.description)}">${esc(a.name)} · ${esc(a.description)}</div>
        </div>
        <div class="pills">
          <span class="pill status ${on ? "" : "off"}">${on ? "Connected" : "Disconnected"}</span>
          ${a.isDefault ? `<span class="pill default">Default internet</span>` : ""}
        </div>
      </div>
      <div class="network">${networkBlock(a)}</div>
      ${on ? `
      <div class="speed">
        <div><div class="lbl"><span class="arrow-down">&#9660;</span>Download</div><div class="val">${dn}<small>${du}</small></div></div>
        <div><div class="lbl"><span class="arrow-up">&#9650;</span>Upload</div><div class="val">${up}<small>${uu}</small></div></div>
        <canvas class="spark"></canvas>
      </div>` : ""}
      <div class="details">
        ${details.map(([k, v]) => `<div><span>${k}</span><b>${esc(v)}</b></div>`).join("")}
      </div>
    </article>`;
}

function drawSpark(canvas, points, colors) {
  const dpr = window.devicePixelRatio || 1;
  const w = canvas.clientWidth, h = canvas.clientHeight;
  canvas.width = w * dpr;
  canvas.height = h * dpr;
  const g = canvas.getContext("2d");
  g.scale(dpr, dpr);
  const max = Math.max(1, ...points.map(p => Math.max(p.rx, p.tx)));
  const x = i => (i / (HISTORY - 1)) * w;
  const y = v => h - 2 - (v / max) * (h - 6);
  const off = HISTORY - points.length;
  const line = (key, color, fill) => {
    if (points.length < 2) return;
    g.beginPath();
    points.forEach((p, i) => (i ? g.lineTo : g.moveTo).call(g, x(i + off), y(p[key])));
    g.strokeStyle = color;
    g.lineWidth = 1.6;
    g.lineJoin = "round";
    g.stroke();
    if (fill) {
      g.lineTo(x(points.length - 1 + off), h);
      g.lineTo(x(off), h);
      g.closePath();
      const grad = g.createLinearGradient(0, 0, 0, h);
      grad.addColorStop(0, color + "55");
      grad.addColorStop(1, color + "00");
      g.fillStyle = grad;
      g.fill();
    }
  };
  line("rx", colors.down, true);
  line("tx", colors.up, false);
}

const css = getComputedStyle(document.documentElement);
const colors = { down: css.getPropertyValue("--down").trim(), up: css.getPropertyValue("--up").trim() };

function renderCards() {
  const cards = $("cards");
  const list = state.adapters;
  cards.innerHTML = list.length
    ? list.map(cardHTML).join("")
    : `<div class="empty">No network adapters found.</div>`;
  cards.querySelectorAll(".card").forEach(el => {
    const c = el.querySelector(".spark");
    if (c) drawSpark(c, state.history.get(el.dataset.id) || [], colors);
  });
  const input = cards.querySelector(".rename input");
  if (input) { input.focus(); input.select(); }
}

async function refreshAdapters() {
  const msg = $("message");
  try {
    const list = (await api().GetAdapters()) || [];
    msg.hidden = true;
    for (const a of list) {
      const h = state.history.get(a.id) || [];
      h.push({ rx: a.rxBps, tx: a.txBps });
      if (h.length > HISTORY) h.shift();
      state.history.set(a.id, h);
    }
    state.adapters = list;
    if (state.page === "network" && !state.editing) renderCards();
  } catch (e) {
    msg.hidden = false;
    msg.textContent = "Could not read the network adapters: " + (e && e.message ? e.message : e);
  }
}

$("cards").addEventListener("click", e => {
  const pen = e.target.closest("[data-rename]");
  if (pen) {
    state.editing = pen.dataset.rename;
    renderCards();
  } else if (e.target.closest(".cancel")) {
    state.editing = null;
    renderCards();
  }
});

$("cards").addEventListener("submit", async e => {
  e.preventDefault();
  const form = e.target;
  const a = state.adapters.find(x => x.id === form.dataset.id);
  const name = form.elements.name.value.trim();
  if (a) {
    try {
      await api().RenameNetwork(a.networkKey, name === a.ssid ? "" : name);
    } catch (err) {
      alertBox("Could not save the name: " + err);
    }
  }
  state.editing = null;
  await refreshAdapters();
  renderCards();
});

$("cards").addEventListener("keydown", e => {
  if (e.key === "Escape" && state.editing) {
    state.editing = null;
    renderCards();
  }
});

/* ---------- Apps page ---------- */

function adapterOptions(selected) {
  const opts = [`<option value="">Default connection</option>`];
  let found = selected === "";
  for (const a of state.adapters) {
    if (a.id === selected) found = true;
    opts.push(`<option value="${esc(a.id)}" ${a.id === selected ? "selected" : ""}>${ROLE[a.kind]} · ${esc(networkLabel(a))}</option>`);
  }
  if (!found) opts.push(`<option value="${esc(selected)}" selected>Adapter not plugged in</option>`);
  return opts.join("");
}

function kindOf(adapterId) {
  const a = state.adapters.find(x => x.id === adapterId);
  return a ? a.kind : "other";
}

function visibleApps() {
  const q = state.search.toLowerCase();
  return (state.apps || []).filter(p => {
    if ((p.system || p.helper) && !state.showSystem && !hasRule(p)) return false;
    if (state.filter === "assigned" && !hasRule(p)) return false;
    if (state.filter === "running" && !p.running) return false;
    if (q && !p.name.toLowerCase().includes(q) && !p.exe.toLowerCase().includes(q)) return false;
    return true;
  });
}

function hasRule(p) {
  return !!(p.adapter || p.downKbps || p.upKbps);
}

function rowHTML(p, i) {
  const kind = p.adapter ? kindOf(p.adapter) : "";
  const icon = state.icons.get(p.key);
  const ic = icon
    ? `<div class="app-ic"><img src="${icon}" alt="" /></div>`
    : `<div class="app-ic ph" data-icon="${i}">${esc((p.name || "?").charAt(0).toUpperCase())}</div>`;
  const tags = [
    p.running ? `<span class="tag run">Running</span>` : "",
    p.missing ? `<span class="tag miss">Not found</span>` : "",
  ].join("");
  return `
    <div class="app-row ${hasRule(p) ? "assigned" : ""}" style="${kind ? `--row-accent: var(--${kind})` : ""}">
      ${ic}
      <div class="app-main">
        <div class="app-name">${esc(p.name)}</div>
        <div class="app-path" title="${esc(p.exe)}">${esc(p.exe)}</div>
      </div>
      <div class="tags">${tags}</div>
      ${limitButton("app", i, p.downKbps, p.upKbps)}
      <select class="route ${kind}" data-row="${i}">${adapterOptions(p.adapter)}</select>
      ${state.limitEdit === "app:" + i ? limitEditor("app", i, p.downKbps, p.upKbps) : ""}
    </div>`;
}

let shown = [];
let iconObserver = null;

function renderApps() {
  const list = $("appList");
  if (!state.apps) {
    list.innerHTML = `<div class="list-empty">Loading programs…</div>`;
    return;
  }
  shown = visibleApps();
  list.innerHTML = shown.length
    ? shown.map(rowHTML).join("")
    : `<div class="list-empty">${state.filter === "assigned" ? "No programs assigned yet. Pick an adapter next to a program to assign it." : "No programs match."}</div>`;
  watchIcons();
  updateCount();
}

function watchIcons() {
  if (iconObserver) iconObserver.disconnect();
  iconObserver = new IntersectionObserver(entries => {
    for (const en of entries) {
      if (!en.isIntersecting) continue;
      const el = en.target;
      iconObserver.unobserve(el);
      const p = shown[+el.dataset.icon];
      if (!p || state.icons.has(p.key)) continue;
      state.icons.set(p.key, "");
      api().GetAppIcon(p.exe).then(url => {
        state.icons.set(p.key, url);
        if (url && el.isConnected) {
          el.classList.remove("ph");
          el.innerHTML = `<img src="${url}" alt="" />`;
        }
      });
    }
  }, { root: document.querySelector("main"), rootMargin: "200px" });
  document.querySelectorAll("[data-icon]").forEach(el => iconObserver.observe(el));
}

function updateCount() {
  const n = (state.apps || []).filter(hasRule).length;
  const el = $("assignedCount");
  el.hidden = n === 0;
  el.textContent = n;
}

async function loadApps() {
  state.apps = null;
  renderApps();
  try {
    state.apps = (await api().GetApps()) || [];
  } catch (e) {
    state.apps = [];
    $("appList").innerHTML = `<div class="list-empty">Could not list programs: ${esc(e)}</div>`;
    return;
  }
  renderApps();
}

$("appList").addEventListener("change", async e => {
  const sel = e.target.closest("select.route");
  if (!sel) return;
  const p = shown[+sel.dataset.row];
  if (!p) return;
  const before = p.adapter;
  p.adapter = sel.value;
  try {
    await api().SetAppAdapter(p.exe, p.name, p.adapter);
  } catch (err) {
    p.adapter = before;
    alertBox("Could not save: " + err);
  }
  const row = sel.closest(".app-row");
  row.outerHTML = rowHTML(p, +sel.dataset.row);
  watchIcons();
  updateCount();
});

$("appSearch").addEventListener("input", e => { state.search = e.target.value; renderApps(); });
$("showSystem").addEventListener("change", e => { state.showSystem = e.target.checked; renderApps(); });
$("appFilter").addEventListener("click", e => {
  const chip = e.target.closest(".chip");
  if (!chip) return;
  state.filter = chip.dataset.filter;
  document.querySelectorAll("#appFilter .chip").forEach(c => c.classList.toggle("active", c === chip));
  renderApps();
});
$("reloadApps").addEventListener("click", loadApps);

/* ---------- Shell ---------- */

function alertBox(text) {
  const msg = $("message");
  msg.hidden = false;
  msg.textContent = text;
}

function show(page) {
  state.page = page;
  document.querySelectorAll(".nav").forEach(b => b.classList.toggle("active", b.dataset.page === page));
  document.querySelectorAll(".page").forEach(p => { p.hidden = p.id !== "page-" + page; });
  if (page === "network") renderCards();
  if (page === "apps") {
    if (state.apps === null) loadApps(); else renderApps();
  }
  if (page === "websites") loadSites();
  if (page === "activity") refreshActivity();
  if (page === "settings") loadSettings();
}

document.querySelector("nav").addEventListener("click", e => {
  const b = e.target.closest(".nav");
  if (b && !b.disabled) show(b.dataset.page);
});

async function start() {
  if (!window.go) {
    alertBox("Open Split Route from its .exe to see your adapters.");
    return;
  }
  const problem = await api().SettingsProblem();
  if (problem) alertBox(problem);
  await refreshAdapters();
  setInterval(refreshAdapters, 1000);
  refreshStatus();
  setInterval(refreshStatus, 2000);
  setInterval(() => { if (state.page === "activity") refreshActivity(); }, 1000);
  api().GetSites().then(l => { state.sites = l || []; updateSiteCount(); });
  // count of assigned apps in the sidebar from the start
  api().GetApps().then(list => { if (state.apps === null) { state.apps = list || []; updateCount(); } }).catch(() => {});
}

/* ---------- Websites ---------- */

function siteAdapterOptions(selected, inRow) {
  const list = state.adapters;
  if (inRow) {
    const opts = [`<option value="" ${selected ? "" : "selected"}>Normal internet</option>`];
    let found = !selected;
    for (const a of list) {
      if (a.id === selected) found = true;
      opts.push(`<option value="${esc(a.id)}" ${a.id === selected ? "selected" : ""}>${ROLE[a.kind]} · ${esc(networkLabel(a))}</option>`);
    }
    if (!found) opts.push(`<option value="${esc(selected)}" selected>Adapter not plugged in</option>`);
    return opts.join("");
  }
  if (!selected) {
    const pick = list.find(a => a.status === "connected" && !a.isDefault) || list[0];
    selected = pick ? pick.id : "";
  }
  let found = false;
  const opts = list.map(a => {
    if (a.id === selected) found = true;
    return `<option value="${esc(a.id)}" ${a.id === selected ? "selected" : ""}>${ROLE[a.kind]} · ${esc(networkLabel(a))}</option>`;
  });
  if (!found && selected) opts.push(`<option value="${esc(selected)}" selected>Adapter not plugged in</option>`);
  return opts.join("");
}

function updateSiteCount() {
  const el = $("siteCount");
  el.hidden = state.sites.length === 0;
  el.textContent = state.sites.length;
}

async function loadSites() {
  try {
    [state.sites, state.presets] = await Promise.all([api().GetSites(), api().GetPresets()]);
  } catch (e) {
    alertBox("Could not load website rules: " + e);
  }
  state.sites = state.sites || [];
  if (!$("siteAdapter").options.length) $("siteAdapter").innerHTML = siteAdapterOptions("");
  renderSites();
}

function renderSites() {
  const have = new Set(state.sites.map(s => s.name.toLowerCase()));
  $("presetChips").innerHTML = (state.presets || []).map(p =>
    `<button class="chip" data-preset="${esc(p.name)}" ${have.has(p.name.toLowerCase()) ? "disabled" : ""}>${esc(p.name)}</button>`).join("");
  $("siteList").innerHTML = state.sites.length ? state.sites.map((r, i) => {
    const kind = r.adapter ? kindOf(r.adapter) : "off";
    return `<div class="app-row site-row assigned" style="--row-accent: var(--${kind})">
      <div class="site-ic">\uE774</div>
      <div class="app-main">
        <div class="app-name">${esc(r.name)}</div>
        <div class="app-path" title="${esc(r.domains.join(", "))}">${esc(r.domains.join(", "))}</div>
      </div>
      ${limitButton("site", i, r.downKbps, r.upKbps)}
      <select class="route ${r.adapter ? kind : ""}" data-site="${i}">${siteAdapterOptions(r.adapter, true)}</select>
      <button class="btn danger icon-only" data-del="${i}" title="Remove">\uE74D</button>
      ${state.limitEdit === "site:" + i ? limitEditor("site", i, r.downKbps, r.upKbps) : ""}
    </div>`;
  }).join("") : `<div class="list-empty">No websites yet. Type an address above or use Quick add.</div>`;
  $("quicHint").hidden = state.sites.length === 0;
  updateSiteCount();
}

async function addSite(input) {
  try {
    const r = await api().AddSite(input, $("siteAdapter").value);
    state.sites.push(r);
    $("siteInput").value = "";
    $("message").hidden = true;
  } catch (e) {
    alertBox(String(e));
  }
  renderSites();
}

$("addSite").addEventListener("submit", e => {
  e.preventDefault();
  const v = $("siteInput").value.trim();
  if (v) addSite(v);
});
$("presetChips").addEventListener("click", e => {
  const c = e.target.closest("[data-preset]");
  if (c && !c.disabled) addSite(c.dataset.preset);
});
$("siteList").addEventListener("change", async e => {
  const sel = e.target.closest("[data-site]");
  if (!sel) return;
  const r = state.sites[+sel.dataset.site];
  try {
    await api().SetSiteAdapter(r.id, sel.value);
    r.adapter = sel.value;
  } catch (err) {
    alertBox(String(err));
  }
  renderSites();
});
$("siteList").addEventListener("click", async e => {
  const b = e.target.closest("[data-del]");
  if (!b) return;
  const r = state.sites[+b.dataset.del];
  try {
    await api().DeleteSite(r.id);
    state.sites = state.sites.filter(x => x.id !== r.id);
  } catch (err) {
    alertBox(String(err));
  }
  renderSites();
});

/* ---------- Speed limits ---------- */

function rerenderFor(kind) {
  if (kind === "app") renderApps(); else renderSites();
}

document.addEventListener("click", async e => {
  const btn = e.target.closest("[data-limit]");
  if (btn) {
    state.limitEdit = state.limitEdit === btn.dataset.limit ? "" : btn.dataset.limit;
    rerenderFor(btn.dataset.limit.split(":")[0]);
    const inp = document.querySelector(".limit-edit input");
    if (inp) inp.focus();
    return;
  }
  const form = e.target.closest("[data-limitform]");
  if (!form) return;
  if (e.target.closest("[data-cancel]")) {
    state.limitEdit = "";
    rerenderFor(form.dataset.limitform.split(":")[0]);
  } else if (e.target.closest("[data-nolimit]")) {
    saveLimit(form.dataset.limitform, 0, 0);
  }
});

document.addEventListener("submit", e => {
  const form = e.target.closest("[data-limitform]");
  if (!form) return;
  e.preventDefault();
  const k = v => (v === "" ? 0 : Math.round(parseFloat(v) * 1000));
  saveLimit(form.dataset.limitform, k(form.elements.down.value), k(form.elements.up.value));
});

async function saveLimit(id, down, up) {
  const [kind, idx] = id.split(":");
  try {
    if (kind === "app") {
      const p = shown[+idx];
      await api().SetAppLimit(p.exe, p.name, down, up);
      p.downKbps = down; p.upKbps = up;
    } else {
      const r = state.sites[+idx];
      await api().SetSiteLimit(r.id, down, up);
      r.downKbps = down; r.upKbps = up;
    }
    $("message").hidden = true;
    state.limitEdit = "";
  } catch (err) {
    alertBox(String(err));
  }
  rerenderFor(kind);
  if (kind === "app") updateCount();
}

/* ---------- Activity ---------- */

function bytes(n) {
  if (n >= 1e9) return (n / 1e9).toFixed(2) + " GB";
  if (n >= 1e6) return (n / 1e6).toFixed(1) + " MB";
  if (n >= 1e3) return (n / 1e3).toFixed(0) + " KB";
  return n + " B";
}

function adapterTag(id) {
  if (!id) return `<span class="net-tag"><i></i>Normal internet</span>`;
  const a = state.adapters.find(x => x.id === id);
  const kind = a ? a.kind : "other";
  return `<span class="net-tag" style="--accent: var(--${kind})"><i></i>${a ? `${ROLE[a.kind]} · ${esc(networkLabel(a))}` : "Adapter not plugged in"}</span>`;
}

async function refreshActivity() {
  let list;
  try {
    list = (await api().GetActivity()) || [];
  } catch (e) {
    return;
  }
  const now = performance.now();
  const rates = new Map();
  const seen = new Map();
  for (const c of list) {
    const p = state.prevBytes.get(c.id);
    let rx = 0, tx = 0;
    if (p) {
      const dt = (now - p.t) / 1000;
      if (dt > 0) { rx = Math.max(0, (c.rx - p.rx) / dt); tx = Math.max(0, (c.tx - p.tx) / dt); }
    }
    rates.set(c.id, { rx, tx });
    seen.set(c.id, { rx: c.rx, tx: c.tx, t: now });
  }
  state.prevBytes = seen;

  // one tile per network
  const groups = new Map();
  for (const c of list) {
    if (c.blocked) continue;
    const g = groups.get(c.adapter) || { n: 0, rx: 0, tx: 0 };
    const r = rates.get(c.id);
    g.n++; g.rx += r.rx; g.tx += r.tx;
    groups.set(c.adapter, g);
  }
  const tileIds = [...new Set([...state.adapters.filter(a => a.status === "connected").map(a => a.id), ...groups.keys()])];
  if (groups.has("") && !tileIds.includes("")) tileIds.push("");
  $("actTiles").innerHTML = tileIds.map(id => {
    const g = groups.get(id) || { n: 0, rx: 0, tx: 0 };
    const a = state.adapters.find(x => x.id === id);
    const kind = a ? a.kind : "other";
    const [d, du] = speed(g.rx), [u, uu] = speed(g.tx);
    return `<div class="tile" style="--accent: var(--${id ? kind : "off"})">
      <div class="t-name">${id ? (a ? ROLE[a.kind] : "Adapter") : "Normal internet"}</div>
      <div class="t-sub">${id ? esc(a ? networkLabel(a) : "not plugged in") : "programs with no rule"}</div>
      <div class="t-val">${g.n} connection${g.n === 1 ? "" : "s"} · ▼ ${d} ${du} · ▲ ${u} ${uu}</div>
    </div>`;
  }).join("");

  const st = state.status;
  if (!list.length) {
    $("actList").innerHTML = `<div class="list-empty">${st && st.running
      ? "Nothing to show right now. Connections appear here while an assigned program or website is in use."
      : "Routing is not running. Assign a program or a website, and make sure Routing is on in Settings."}</div>`;
    return;
  }
  $("actList").innerHTML = `<div class="app-row act-row head"><div>Program</div><div>Website</div><div>Network</div><div class="num">Down / Up</div></div>` +
    list.map(c => {
      const r = rates.get(c.id) || { rx: 0, tx: 0 };
      const [d, du] = speed(r.rx);
      return `<div class="app-row act-row ${c.blocked ? "blocked" : ""}">
        <div class="cell"><div>${esc(c.app || "Unknown")}</div><div class="sub">${esc(c.via)}${c.limit ? " · " + esc(c.limit) : ""}</div></div>
        <div class="cell" title="${esc(c.host)}:${c.port}">${esc(c.host)}<div class="sub">port ${c.port}</div></div>
        <div class="cell">${c.blocked ? "Blocked" : adapterTag(c.adapter)}</div>
        <div class="cell num">${c.blocked ? "—" : `${d} ${du}`}<div class="sub">${bytes(c.rx)} / ${bytes(c.tx)}</div></div>
      </div>`;
    }).join("");
}

/* ---------- Settings and status ---------- */

async function loadSettings() {
  try {
    state.settings = await api().GetSettings();
  } catch (e) {
    alertBox("Could not load settings: " + e);
    return;
  }
  const s = state.settings;
  $("setRouting").checked = !s.routingOff;
  $("setPreferred").innerHTML = `<option value="">Let Windows decide</option>` + state.adapters.map(a =>
    `<option value="${esc(a.id)}" ${a.id === s.preferred ? "selected" : ""}>${ROLE[a.kind]} · ${esc(networkLabel(a))}</option>`).join("") +
    (s.preferred && !state.adapters.some(a => a.id === s.preferred) ? `<option value="${esc(s.preferred)}" selected>Adapter not plugged in</option>` : "");
  $("setGone").value = s.blockIfGone ? "block" : "normal";
  $("setAutostart").checked = s.autostart;
  $("setMinimized").checked = s.startMinimized;
  $("setUpdCheck").checked = !s.noUpdateCheck;
  renderStatus();
  renderUpdate();
}

async function saveSettings() {
  const s = state.settings;
  s.routingOff = !$("setRouting").checked;
  s.preferred = $("setPreferred").value;
  s.blockIfGone = $("setGone").value === "block";
  s.autostart = $("setAutostart").checked;
  s.startMinimized = $("setMinimized").checked;
  s.noUpdateCheck = !$("setUpdCheck").checked;
  try {
    await api().SaveSettings(s);
    $("message").hidden = true;
  } catch (e) {
    alertBox(String(e));
    loadSettings();
  }
  refreshStatus();
}

["setRouting", "setPreferred", "setGone", "setAutostart", "setMinimized", "setUpdCheck"].forEach(id =>
  $(id).addEventListener("change", saveSettings));

async function refreshStatus() {
  try {
    state.status = await api().GetStatus();
    if (!state.settings) state.settings = await api().GetSettings();
  } catch (e) {
    return;
  }
  renderStatus();
}

function renderStatus() {
  const st = state.status || {};
  const off = state.settings && state.settings.routingOff;
  const el = $("routeState");
  el.className = "route-state " + (st.running ? "on" : st.error ? "err" : "");
  $("routeStateText").textContent = st.running ? "Routing on" : st.error ? "Routing not working" : off ? "Routing off" : "No rules yet";
  const b = $("banner");
  if (st.error) {
    b.hidden = false;
    b.className = "banner";
    b.textContent = "Routing is not working: " + st.error + ".";
  } else if (off) {
    b.hidden = false;
    b.className = "banner info";
    b.textContent = "Routing is turned off in Settings. Programs and websites use the normal internet.";
  } else {
    b.hidden = true;
  }
  const ss = $("setStatus");
  if (ss) ss.textContent = st.running ? "Working now." : st.error ? "Not working: " + st.error + "." : off ? "Off." : "Waiting for a program or website to be assigned.";
}

/* ---------- Updates ---------- */

let updTimer = null;

function versionLabel(u) {
  return `Version ${u.version}${u.current ? " · build " + u.current : ""}`;
}

function renderUpdate() {
  const u = state.update;
  if (!u) return;
  $("versionText").textContent = versionLabel(u);
  let text, canInstall = false;
  if (u.busy === "downloading") text = `Downloading build ${u.latest}… ${Math.round(u.progress * 100)}%`;
  else if (u.busy === "installing") text = `Installing build ${u.latest}. Split Route will restart.`;
  else if (u.problem) { text = "Update failed: " + u.problem; canInstall = u.available; }
  else if (u.available) { text = `Build ${u.latest} is available. You have build ${u.current}.`; canInstall = true; }
  else if (u.error && !u.latest) text = `${versionLabel(u)}. Could not check for updates: ${u.error}.`;
  else if (!u.current) text = `${versionLabel(u)}. This copy has no build number, so it can't compare versions.`;
  else if (u.latest) text = `${versionLabel(u)}. You have the newest build.`;
  else text = `${versionLabel(u)}. Not checked yet.`;
  $("updText").textContent = text;
  $("updInstall").hidden = !canInstall;
  $("updInstall").disabled = !!u.busy;
  $("updCheck").disabled = !!u.busy;

  const b = $("updBanner");
  b.hidden = !(u.available || u.busy);
  $("updBannerText").textContent = u.busy ? text : `Split Route build ${u.latest} is ready.`;
  $("updBannerBtn").hidden = !!u.busy;
}

async function refreshUpdate() {
  try {
    state.update = await api().GetUpdate();
  } catch (e) {
    return;
  }
  renderUpdate();
  clearTimeout(updTimer);
  updTimer = setTimeout(refreshUpdate, state.update.busy ? 700 : 30000);
}

async function installUpdate() {
  const p = api().InstallUpdate().catch(e => alertBox(String(e)));
  setTimeout(refreshUpdate, 300);
  await p;
  refreshUpdate();
}

$("updInstall").addEventListener("click", installUpdate);
$("updBannerBtn").addEventListener("click", installUpdate);
$("updCheck").addEventListener("click", async () => {
  $("updText").textContent = "Checking…";
  try {
    state.update = await api().CheckUpdate();
  } catch (e) {
    alertBox(String(e));
  }
  renderUpdate();
});

document.addEventListener("DOMContentLoaded", () => { start(); if (window.go) refreshUpdate(); });
