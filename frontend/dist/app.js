"use strict";

const HISTORY = 60; // seconds of speed shown in each card's graph
const history = new Map(); // adapter id -> [{rx, tx}]

const ROLE = { builtin: "Built-in card", usb: "USB adapter", other: "Other adapter" };
const ICON = { wifi: "", ethernet: "", other: "" };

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

function signalBars(q) {
  if (q < 0) return "";
  const n = q >= 80 ? 4 : q >= 55 ? 3 : q >= 30 ? 2 : 1;
  return `<span class="bars" title="Signal ${q}%">${[1, 2, 3, 4].map(i => `<i class="${i <= n ? "on" : ""}"></i>`).join("")}</span>`;
}

function cardHTML(a) {
  const on = a.status === "connected";
  const [dn, du] = speed(a.rxBps);
  const [up, uu] = speed(a.txBps);
  let network;
  if (!on) network = `<span class="ssid none">Not connected</span>`;
  else if (a.medium === "wifi") network = `<span class="ssid">${esc(a.ssid || "Wi-Fi network")}</span>${signalBars(a.signal)}`;
  else network = `<span class="ssid">Wired network</span>`;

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
      <div class="network">${network}</div>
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

function drawSpark(canvas, points, accent) {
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
  line("rx", accent.down, true);
  line("tx", accent.up, false);
}

const css = getComputedStyle(document.documentElement);
const colors = { down: css.getPropertyValue("--down").trim(), up: css.getPropertyValue("--up").trim() };

async function refresh() {
  const cards = document.getElementById("cards");
  const msg = document.getElementById("message");
  try {
    const list = (await window.go.main.App.GetAdapters()) || [];
    msg.hidden = true;
    for (const a of list) {
      const h = history.get(a.id) || [];
      h.push({ rx: a.rxBps, tx: a.txBps });
      if (h.length > HISTORY) h.shift();
      history.set(a.id, h);
    }
    cards.innerHTML = list.length
      ? list.map(cardHTML).join("")
      : `<div class="empty">No network adapters found.</div>`;
    cards.querySelectorAll(".card").forEach(el => {
      const c = el.querySelector(".spark");
      if (c) drawSpark(c, history.get(el.dataset.id) || [], colors);
    });
  } catch (e) {
    msg.hidden = false;
    msg.textContent = "Could not read the network adapters: " + (e && e.message ? e.message : e);
  }
}

function start() {
  if (!window.go) {
    document.getElementById("message").hidden = false;
    document.getElementById("message").textContent = "Open Split Route from its .exe to see your adapters.";
    return;
  }
  refresh();
  setInterval(refresh, 1000);
}

document.addEventListener("DOMContentLoaded", start);
