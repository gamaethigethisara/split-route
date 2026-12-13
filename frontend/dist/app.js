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
    if (p.system && !state.showSystem && !p.adapter) return false;
    if (state.filter === "assigned" && !p.adapter) return false;
    if (state.filter === "running" && !p.running) return false;
    if (q && !p.name.toLowerCase().includes(q) && !p.exe.toLowerCase().includes(q)) return false;
    return true;
  });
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
    <div class="app-row ${p.adapter ? "assigned" : ""}" style="${kind ? `--row-accent: var(--${kind})` : ""}">
      ${ic}
      <div class="app-main">
        <div class="app-name">${esc(p.name)}</div>
        <div class="app-path" title="${esc(p.exe)}">${esc(p.exe)}</div>
      </div>
      <div class="tags">${tags}</div>
      <select class="route ${kind}" data-row="${i}">${adapterOptions(p.adapter)}</select>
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
  const n = (state.apps || []).filter(p => p.adapter).length;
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
  // count of assigned apps in the sidebar from the start
  api().GetApps().then(list => { if (state.apps === null) { state.apps = list || []; updateCount(); } }).catch(() => {});
}

document.addEventListener("DOMContentLoaded", start);
