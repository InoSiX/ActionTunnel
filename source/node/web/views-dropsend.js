"use strict";
// ---------- File Drop: making a Send link ----------
// The link choices and the "link created" box, shared with views-drop.js, and the Send dialog.
// File Drop › Send Files shows a one-pane file browser like the Files tab with the chosen files
// listed beside it; Files › right-click › Create Send Link shows only that list.

// the tunnels File Drop last heard about, for how long a tunnel link really lasts
const DROP = { tunnels: [] };

// 0.9.8: one "Link type" choice; a direct link works but is not recommended (it needs the
// router's port open, shows the home address, and some networks block odd ports)
const LINK_OPTS = [
  ["cloudflare", "Cloudflare tunnel (Recommended)"],
  ["localhostrun", "localhost.run tunnel (Slow fallback)"],
  ["direct", "Direct link (Not recommended)"]
];
const DIRECT_WARN = "Not recommended: a direct link points at your home internet address and File Drop port. It only works while that port is open on the router, it shows your address to whoever gets the link, and some work or school networks block it. Use a tunnel unless the tunnel cannot start.";
function linkDefault(cfg) {
  return cfg.tunnelByDefault !== false ? (cfg.defaultTunnel || "cloudflare") : "direct";
}
function linkBody(cfg, v) {
  return v === "direct"
    ? { useTunnel: false, tunnelProvider: cfg.defaultTunnel || "cloudflare" }
    : { useTunnel: true, tunnelProvider: v || "cloudflare" };
}
function linkWarnHTML(on) {
  return `<div class="banner warn small ${on ? "" : "hide"}" data-direct-warn>${svg("warn", 16)}<span>${esc(DIRECT_WARN)}</span></div>`;
}
// 0.9.8: short "Expires in [72] h" box on the same line as the link type
function linkRowHTML(cfg, hours) {
  return `<div class="row nowrap" style="gap:10px;align-items:flex-end;margin-top:8px">
    <label class="f" style="flex:0 0 auto;width:120px;margin:0">Expires in (h)
      <input type="number" name="hours" value="${esc(hours)}" min="1" max="720" style="width:100%">
    </label>
    <label class="f grow" style="margin:0;min-width:0">Link type
      <select name="linkType">${LINK_OPTS.map(([v, l]) => `<option value="${esc(v)}" ${linkDefault(cfg) === v ? "selected" : ""}>${esc(l)}</option>`).join("")}</select>
    </label>
  </div>`;
}
function wireLinkType(root) {
  const sel = root.querySelector("[name=linkType],#shLinkType");
  const w = root.querySelector("[data-direct-warn]");
  if (sel && w) sel.addEventListener("change", () => w.classList.toggle("hide", sel.value !== "direct"));
}

function tunnelName(id) {
  const m = { cloudflare: "Cloudflare", localhostrun: "localhost.run", none: "Direct" };
  return m[id] || id || "Direct";
}

function fmtCountdown(sec) {
  if (sec <= 0) return "Expired";
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  const pad = n => String(n).padStart(2, "0");
  if (d > 0) return `${d}d ${pad(h)}h ${pad(m)}m ${pad(s)}s`;
  if (h > 0) return `${h}h ${pad(m)}m ${pad(s)}s`;
  if (m > 0) return `${m}m ${pad(s)}s`;
  return `${s}s`;
}

function tunnelExpiresAt(provider) {
  if (!provider) return 0;
  const t = DROP.tunnels.find(x => x.id === provider);
  if (!t || !t.running) return 0;
  return t.expiresAt || 0;
}

function effectiveExpiry(expiresAt, tunnelProvider) {
  const linkExp = expiresAt || 0;
  const tunExp = tunnelExpiresAt(tunnelProvider);
  if (tunExp > 0 && (linkExp <= 0 || tunExp < linkExp)) {
    return { ts: tunExp, viaTunnel: true };
  }
  return { ts: linkExp, viaTunnel: false };
}

function expiryBannerHTML(expiresAt, tunnelProvider) {
  const exp = effectiveExpiry(expiresAt, tunnelProvider);
  if (!exp.ts) return "";
  const rem = Math.max(0, exp.ts - Math.floor(Date.now() / 1000));
  const cls = rem <= 300 ? "crit" : rem <= 900 ? "warn" : "";
  const bg = cls === "crit"
    ? "rgba(240,82,82,.13);border-color:rgba(240,82,82,.42)"
    : cls === "warn"
      ? "rgba(245,158,11,.13);border-color:rgba(245,158,11,.42)"
      : "rgba(91,140,255,.10);border-color:rgba(91,140,255,.35)";
  const valCol = cls === "crit" ? "#fca5a5" : cls === "warn" ? "#fcd34d" : "var(--text)";
  const lbl = rem <= 0 ? "Link Expired" : (exp.viaTunnel ? "Tunnel Link Expires In" : "Link Expires In");
  const sub = rem <= 0
    ? "Expired"
    : `${when(exp.ts)}${exp.viaTunnel ? " (tunnel limit)" : ""}`;
  return `<div class="row" data-exp-box data-exp-ts="${exp.ts}" data-exp-tun="${exp.viaTunnel ? "1" : "0"}" style="justify-content:space-between;align-items:center;gap:10px;padding:10px 14px;margin-top:10px;border-radius:10px;border:1px solid;background:${bg};flex-wrap:wrap">
    <div class="col" style="gap:1px">
      <span data-exp-lbl style="font-size:11px;font-weight:700;letter-spacing:.06em;text-transform:uppercase;color:var(--muted)">${esc(lbl)}</span>
      <span data-exp-val style="font-size:20px;font-weight:800;line-height:1.15;font-variant-numeric:tabular-nums;color:${valCol}">${esc(fmtCountdown(rem))}</span>
    </div>
    <span data-exp-sub class="xs muted">${esc(sub)}</span>
  </div>`;
}

function tickCountdowns(root) {
  const scope = root;
  if (!scope) return;
  const now = Math.floor(Date.now() / 1000);
  scope.querySelectorAll("[data-exp-box]").forEach(box => {
    const ts = +box.dataset.expTs || 0;
    if (!ts) return;
    const viaTun = box.dataset.expTun === "1";
    const rem = Math.max(0, ts - now);
    const cls = rem <= 300 ? "crit" : rem <= 900 ? "warn" : "";
    box.style.background = cls === "crit" ? "rgba(240,82,82,.13)" : cls === "warn" ? "rgba(245,158,11,.13)" : "rgba(91,140,255,.10)";
    box.style.borderColor = cls === "crit" ? "rgba(240,82,82,.42)" : cls === "warn" ? "rgba(245,158,11,.42)" : "rgba(91,140,255,.35)";
    const lbl = box.querySelector("[data-exp-lbl]");
    const val = box.querySelector("[data-exp-val]");
    const sub = box.querySelector("[data-exp-sub]");
    if (lbl) lbl.textContent = rem <= 0 ? "Link Expired" : (viaTun ? "Tunnel Link Expires In" : "Link Expires In");
    if (val) {
      val.textContent = fmtCountdown(rem);
      val.style.color = cls === "crit" ? "#fca5a5" : cls === "warn" ? "#fcd34d" : "var(--text)";
    }
    if (sub) sub.textContent = rem <= 0 ? "Expired" : `${when(ts)}${viaTun ? " (tunnel limit)" : ""}`;
  });
}

function showLinkDialog(res, titleText) {
  const url = res.url || "";
  const direct = res.directUrl || "";
  const hasBoth = direct && url && direct !== url;
  const expStr = res.expiresAt > 0 ? `valid until ${when(res.expiresAt)}` : "set to never expire";
  const usesStr = res.maxUses > 0 ? ` · Max ${res.maxUses} use${res.maxUses === 1 ? "" : "s"}` : "";
  const tunStr = res.tunnelUrl ? `Via ${tunnelName(res.tunnelProvider)} zero-account tunnel` : "Direct cluster link (not recommended)";
  const e2eBanner = res.e2e
    ? `<div class="banner good small"><span><b>End-to-End Encrypted (AES-256-GCM):</b> The encryption key stays in the URL <code>#fragment</code> and is never seen by tunnel providers.</span></div>`
    : "";

  const lhrWarn = res.tunnelUrl && res.tunnelProvider === "localhostrun"
    ? `<div class="banner warn small">${svg("warn", 16)}<span><b>Not recommended:</b> localhost.run's free tier is heavily throttled when busy and capped at 192 KB chunks, which can cause slow or stalled uploads. Use <b>Cloudflare Quick Tunnel</b> instead whenever possible.</span></div>`
    : "";

  const d = document.createElement("dialog");
  d.innerHTML = `
    <div class="dh"><h3>${esc(titleText)}</h3><button class="btn icon ghost" data-x aria-label="Close">${svg("x")}</button></div>
    <div class="db col" style="gap:10px">
      ${expiryBannerHTML(res.expiresAt, res.tunnelProvider)}
      ${e2eBanner}
      ${lhrWarn}
      ${res.warn ? `<div class="banner warn small">${svg("warn", 16)}<span>${esc(res.warn)}</span></div>` : ""}
      <p class="small muted">${esc(tunStr)} · ${esc(expStr)}${esc(usesStr)}.</p>
      <div class="row nowrap" style="gap:6px">
        <input type="text" readonly value="${esc(url || ("Token: " + res.token))}" id="dropLinkOut">
        <button type="button" class="btn pri sm" id="dropCopyBtn">${svg("copy", 14)} Copy</button>
      </div>
      ${hasBoth ? `<div class="col" style="gap:4px;margin-top:4px">
        <span class="xs muted">Direct link (Not recommended: use only if the tunnel link does not open)</span>
        <div class="row nowrap" style="gap:6px">
          <input type="text" readonly value="${esc(direct)}" id="dropDirectOut">
          <button type="button" class="btn sm" id="dropCopyDirect">${svg("copy", 14)} Copy</button>
        </div>
      </div>` : ""}
    </div>
    <div class="df"><button class="btn" data-x>Done</button></div>`;
  document.body.appendChild(d);
  const dlgTimer = setInterval(() => tickCountdowns(d), 1000);
  const closeDlg = () => { clearInterval(dlgTimer); d.close(); d.remove(); };
  d.addEventListener("close", () => clearInterval(dlgTimer));
  d.querySelectorAll("[data-x]").forEach(b => b.onclick = closeDlg);
  const cp = d.querySelector("#dropCopyBtn");
  if (cp) cp.onclick = async () => {
    const val = d.querySelector("#dropLinkOut").value;
    try { await navigator.clipboard.writeText(val); toast("Link copied to clipboard"); }
    catch (_) { d.querySelector("#dropLinkOut").select(); document.execCommand("copy"); toast("Link copied"); }
  };
  const cpd = d.querySelector("#dropCopyDirect");
  if (cpd) cpd.onclick = async () => {
    const val = d.querySelector("#dropDirectOut").value;
    try { await navigator.clipboard.writeText(val); toast("Direct link copied"); }
    catch (_) { d.querySelector("#dropDirectOut").select(); document.execCommand("copy"); toast("Direct link copied"); }
  };
  d.showModal();
}

const DS_VIDEO = /\.(mp4|mkv|avi|mov|wmv|m4v|webm|ts|mpg|mpeg|flv|3gp)$/i;
// a path on the Cluster Master (C:\…, /volume1/…) rather than a Files location (n/<device>/…)
const dsRaw = p => !!p && !p.startsWith("n/");
function dsWhere(p) {
  if (!dsRaw(p)) return locLabel(p.split("/").slice(0, -1).join("/"));
  const cut = p.replace(/[\\/]+$/, "").replace(/[^\\/]*$/, "").replace(/(.[^:\\/])[\\/]$/, "$1");
  return (cut || p) + " · Cluster Master";
}
// the small picture in the list of chosen files
function dsRowIcon(it) {
  if (it.isDir) return xfFolder(30);
  const icon = xfPage(32, { name: it.name });
  if (dsRaw(it.path) || !(xfThumbable(it.name) || DS_VIDEO.test(it.name))) return icon;
  return `<img alt="" loading="lazy" decoding="async" data-f="${esc(icon)}" src="/api/fs/thumb?loc=${encodeURIComponent(it.path)}">`;
}

// Files › right-click › Create Send Link: items are {path, name, isDir, size}
async function dropSendItems(items) {
  let state;
  try { state = await api("/api/drop/admin"); } catch (e) { toast(e.message, 6000); return; }
  DROP.tunnels = state.tunnels || [];
  await dropSend({ cfg: state.config || {}, items, done: () => { if (S.view === "drop") route(); } });
}

// The Send dialog. browse: with the file browser (File Drop › Send Files); without it only the
// list of chosen files shows (from the Files tab).
async function dropSend({ cfg, items, browse, done }) {
  const selected = new Map((items || []).map(it => [it.path, it]));
  const d = document.createElement("dialog");
  d.className = "dsend" + (browse ? " browse" : "");
  document.body.appendChild(d);
  let stream = null;
  const stopThumbs = () => { if (stream) { stream.stop(); stream = null; } };
  const close = () => { if (d.open) d.close(); };
  d.addEventListener("close", () => { stopThumbs(); d.remove(); });

  const view0 = XF.view === "list" ? "list" : "grid";
  const browserHTML = browse ? `
    <div class="xw single" data-nochkall style="--z:${XF.zoom}px">
      <div class="xtop">
        <button type="button" class="xb" data-ds="back" title="Back" aria-label="Back">${svg("back", 16)}</button>
        <button type="button" class="xb" data-ds="fwd" title="Forward" aria-label="Forward">${svg("fwd", 16)}</button>
        <button type="button" class="xb" data-ds="up" title="Up" aria-label="Up">${svg("upw", 16)}</button>
        <button type="button" class="xb" data-ds="home" title="Home: all devices" aria-label="Home">${svg("home", 16)}</button>
        <label class="xsearch">${svg("search", 14)}<input type="search" id="dsq" placeholder="Filter this folder…" aria-label="Filter folder"></label>
        <button type="button" class="xb" data-ds="mkdir" title="New folder in here" aria-label="New folder">${svg("folderplus", 16)}</button>
        <button type="button" class="xb" data-ds="refresh" title="Refresh" aria-label="Refresh">${svg("refresh", 16)}</button>
        <span class="xsys hide">${sysChkHTML()}</span>
      </div>
      <div class="xmid">
        <nav class="xside" id="dsside" aria-label="Places"></nav>
        <div class="xpanes"><section class="xpane act">
          <div class="xph"><div class="xcrumbs" id="dscr"></div></div>
          <div class="xnote hide" id="dsnote"></div>
          <div class="xbody" id="dsbody"></div>
        </section></div>
      </div>
      <div class="xstat" id="dsstat"></div>
    </div>` : "";

  d.innerHTML = `
    <div class="dh"><h3>${browse ? "Send files" : "Create Send Link"}</h3><button class="btn icon ghost" data-x aria-label="Close">${svg("x")}</button></div>
    <div class="db col" style="gap:12px">
      <div class="dsmain">
        ${browserHTML}
        <section class="dssel" aria-label="Selected files">
          <div class="dshd"><b>Selected</b><span class="xs muted grow" id="dscount"></span><button type="button" class="btn sm ghost" data-ds="clear">Clear all</button></div>
          <div class="dsrows" id="dsrows"></div>
        </section>
      </div>
      <div class="row" style="gap:10px;flex-wrap:wrap">
        <label class="f grow" style="min-width:200px">Share title (optional)
          <input type="text" id="shTitle" placeholder="e.g. Project Deliverable">
        </label>
        <label class="f" style="min-width:140px">Expires in
          <select id="shHours">
            <option value="1">1 hour</option>
            <option value="6">6 hours</option>
            <option value="24">24 hours (1 day)</option>
            <option value="72" selected>72 hours (3 days)</option>
            <option value="168">7 days</option>
            <option value="720">30 days</option>
            <option value="0">Never expires</option>
          </select>
        </label>
        <label class="f" style="min-width:160px">Number of uses
          <select id="shMaxUses">
            <option value="0" selected>Unlimited uses</option>
            <option value="1">1 use (single use)</option>
            <option value="3">3 uses</option>
            <option value="5">5 uses</option>
            <option value="10">10 uses</option>
            <option value="25">25 uses</option>
            <option value="custom">Custom…</option>
          </select>
        </label>
        <label class="f hide" id="shCustomUsesWrap" style="width:110px">Custom uses
          <input type="number" id="shCustomUses" min="1" max="10000" value="5">
        </label>
        <label class="f" style="min-width:240px">Link type
          <select id="shLinkType">
            ${LINK_OPTS.map(([v, l]) => `<option value="${esc(v)}" ${linkDefault(cfg) === v ? "selected" : ""}>${esc(l)}</option>`).join("")}
          </select>
        </label>
      </div>
      <label class="row small ${linkDefault(cfg) === "direct" ? "hide" : ""}" id="shKeepWrap" style="gap:8px;align-items:center">
        <input type="checkbox" id="shKeepTun">
        <span>Keep the link and tunnel open until it expires <span class="muted">(otherwise both close once a guest has downloaded everything, after 15 minutes when their browser can't confirm it saved)</span></span>
      </label>
      ${linkWarnHTML(linkDefault(cfg) === "direct")}
    </div>
    <div class="df">
      <span class="crit small hide grow" id="shErr" role="alert"></span>
      <button type="button" class="btn" data-x>Cancel</button>
      <button type="button" class="btn pri" id="shCreate">Create Send Link</button>
    </div>`;

  const $d = q => d.querySelector(q);
  d.querySelectorAll("[data-x]").forEach(b => b.onclick = close);
  wireLinkType(d);
  const ltSel = $d("#shLinkType");
  ltSel.addEventListener("change", () => $d("#shKeepWrap").classList.toggle("hide", ltSel.value === "direct"));
  const maxUsesSel = $d("#shMaxUses");
  maxUsesSel.onchange = () => $d("#shCustomUsesWrap").classList.toggle("hide", maxUsesSel.value !== "custom");
  // a picture that cannot be made falls back to the file's icon
  d.addEventListener("error", e => { const im = e.target; if (im.tagName === "IMG" && im.dataset.f) im.parentNode.innerHTML = im.dataset.f; }, true);

  // ---- the chosen files ----
  function drawSelected() {
    const list = [...selected.values()];
    const size = list.reduce((a, x) => a + (x.size || 0), 0), more = list.some(x => x.isDir && !x.size);
    $d("#dscount").textContent = list.length ? `${list.length} item${list.length === 1 ? "" : "s"}${size ? " · " + bytes(size) + (more ? "+" : "") : ""}` : "";
    $d("[data-ds=clear]").disabled = !list.length;
    $d("#dsrows").innerHTML = list.length ? list.map(it => {
      const where = dsWhere(it.path);
      return `<div class="dsrow">
        <span class="dsic">${dsRowIcon(it)}</span>
        <span class="col" style="min-width:0;gap:1px"><span class="ell dsn" title="${esc(it.name)}">${esc(it.name)}</span><span class="ell xs muted" title="${esc(where)}">${esc(where)}</span></span>
        <span class="xs muted">${it.isDir ? "Folder" : bytes(it.size || 0)}</span>
        <button type="button" class="btn icon ghost sm" data-rm="${esc(it.path)}" title="Remove" aria-label="Remove ${esc(it.name)}">${svg("x", 12)}</button>
      </div>`;
    }).join("") : `<p class="empty small">${browse ? "Tick the files and folders to send. They are listed here, from as many folders as you like." : "Nothing is selected."}</p>`;
  }
  $d(".dssel").addEventListener("click", e => {
    const b = e.target.closest("button");
    if (!b) return;
    if (b.dataset.rm !== undefined) selected.delete(b.dataset.rm);
    else if (b.dataset.ds === "clear") selected.clear();
    else return;
    drawSelected();
    if (browse) marks();
  });

  // ---- the file browser (one pane) ----
  let fr = { self: (S.me || {}).node, nodes: [] }, drives = [];
  let loc = "", parent = "", ents = [], hist = [], fwd = [], filter = "", view = view0, zoom = XF.zoom;
  let loading = false, err = "", cached = false, vthumbs = false, gen = 0, anchor = "";
  const nodes = () => (fr.nodes || []).filter(n => n.online && n.folders && n.folders.length);
  const inFolder = () => loc.startsWith("n/") && loc.split("/").length >= 3;
  const nasHere = () => dsRaw(loc) ? !!isNas(nodeById(cfg.masterNodeId || (S.me || {}).node)) : !!locNas(loc);
  const visible = () => ents.filter(e => e.dir || fileMatch(filter, e.name));
  const canPick = e => !e.dev && !e.drive && !cached;
  const pickItem = e => ({ path: e.path, name: e.name, isDir: e.dir, size: e.dir ? (e.tree || 0) : e.size });

  function drawSide() {
    const it = (l, ic, label, extra, cls) => `<button type="button" class="xsi${loc === l ? " on" : ""} ${cls || ""}" data-go="${esc(l)}" title="${esc(label)}">${ic}<span class="ell">${esc(label)}</span>${extra || ""}</button>`;
    const self = fr.self || (S.me || {}).node;
    $d("#dsside").innerHTML = it("", `<span class="xsic" style="color:#f0a93b">${svg("home", 16)}</span>`, "Home") +
      `<div class="xsh">Devices</div>` + nodes().slice().sort((a, b) => (b.id === self) - (a.id === self)).map(n => {
        const open = n.id === self || loc === "n/" + n.id || loc.startsWith("n/" + n.id + "/");
        return it("n/" + n.id, `<span class="xsic">${svg(devIcon(nodeById(n.id) || n), 16)}</span>`, n.name) +
          (open ? n.folders.map(f => it(`n/${n.id}/${f}`, `<span class="xsic">${xfFolder(16, isSysRoot(n, f) ? "#8a93a0" : "#4a9eef")}</span>`, f, "", "sub")).join("") : "");
      }).join("") +
      (drives.length ? `<div class="xsh">Cluster Master</div>` + drives.map(x => it(x.path, `<span class="xsic">${svg("nas", 16)}</span>`, x.name)).join("") : "");
  }
  function drawCrumbs() {
    const c = [["", "Home"]];
    if (dsRaw(loc)) c.push([loc, loc]);
    else if (loc) {
      const p = loc.split("/");
      let a = "n/" + p[1];
      c.push([a, nodeName(p[1])]);
      p.slice(2).forEach(x => { a += "/" + x; c.push([a, x]); });
    }
    $d("#dscr").innerHTML = c.map(([l, t], k) => `${k ? `<span class="xcs">${svg("fwd", 12)}</span>` : ""}<button type="button" class="xcrumb" data-go="${esc(l)}">${k ? "" : svg("home", 14)}${esc(t)}</button>`).join("");
  }
  function iconHTML(e, sz) {
    if (e.dev) return `<span class="xdev">${svg(devIcon(e.dev), Math.round(sz * .62))}</span>`;
    if (e.drive) return `<span class="xdev">${svg("nas", Math.round(sz * .62))}</span>`;
    if (e.dir) return xfFolder(sz, e.share ? (e.sys ? "#8a93a0" : "#4a9eef") : undefined);
    const vid = vthumbs && DS_VIDEO.test(e.name);
    const failed = stream && stream.loc === loc && stream.errs.has(e.name);
    if (inFolder() && !cached && !failed && sz >= 48 && (vid || xfThumbable(e.name))) {
      const cur = stream && stream.loc === loc ? stream.map.get(e.name) : "";
      return `<span class="xthumb${vid ? " vid" : ""}" style="height:${sz}px"><img decoding="async" alt="" data-thumb="${esc(e.name)}"${cur ? ` src="${cur}"` : ""}>${vid ? `<i class="xplay">${svg("play", Math.max(12, Math.round(sz * .18)))}</i>` : ""}</span>`;
    }
    return xfPage(sz, e);
  }
  function syncThumbs() {
    // not before the listing is in: it says whether this folder can have video pictures
    if (!inFolder() || loading || cached || view === "list" || zoom < 48) { stopThumbs(); return; }
    if (stream && stream.loc === loc) return;
    stopThumbs();
    const at = loc;
    const apply = (name, url) => d.querySelectorAll("img[data-thumb]").forEach(im => {
      if (im.dataset.thumb !== name || loc !== at) return;
      if (url) { im.src = url; return; }
      const c = im.closest(".xic");
      if (c) c.innerHTML = c.dataset.f;
    });
    stream = streamFolderThumbs(at, { video: vthumbs, onThumb: apply, onError: name => apply(name, "") });
  }
  // ticks and highlights without redrawing the pictures
  function marks() {
    d.querySelectorAll("#dsbody .xt").forEach(t => {
      const on = selected.has(t.dataset.p), c = t.querySelector(".dschk");
      t.classList.toggle("sel", on);
      if (c) c.checked = on;
    });
    drawStat();
  }
  function drawStat() {
    const vis = visible(), zi = xfZi(zoom), n = vis.filter(e => selected.has(e.path)).length, list = view === "list";
    $d("#dsstat").innerHTML = `<span>${vis.length} item${vis.length === 1 ? "" : "s"}</span>${n ? `<span class="xsep"></span><span>${n} selected here</span>` : ""}
      ${vis.some(canPick) ? `<span class="xsep"></span><button type="button" class="xlink" data-ds="all">${vis.filter(canPick).every(e => selected.has(e.path)) ? "Select none" : "Select all"}</button>` : ""}
      <span class="grow"></span>
      <button type="button" class="xb sm" data-ds="list" aria-pressed="${list}" title="Details" aria-label="Details view">${svg("list", 14)}</button>
      <button type="button" class="xb sm" data-ds="grid" aria-pressed="${!list}" title="Icons" aria-label="Icons view">${svg("grid", 14)}</button>
      <input type="range" id="dszoom" min="0" max="${XZ.length - 1}" step="1" value="${zi}" aria-label="Icon size" ${list ? "disabled" : ""}>`;
  }
  function drawBody() {
    const list = view === "list", z = list ? 20 : zoom, vis = visible(), body = $d("#dsbody");
    body.className = "xbody" + (list ? " list" : "");
    $d(".xsys").classList.toggle("hide", !loc || !nasHere());
    $d("[data-ds=mkdir]").disabled = !dsRaw(loc);
    $d("[data-ds=up]").disabled = !loc;
    $d("[data-ds=back]").disabled = !hist.length;
    $d("[data-ds=fwd]").disabled = !fwd.length;
    const note = $d("#dsnote");
    note.classList.toggle("hide", !cached);
    note.textContent = cached ? "This device is asleep. Wake it to send its files." : "";
    body.innerHTML = loading ? '<p class="empty">Loading…</p>' : err ? `<p class="empty">${esc(err)}</p>` : !vis.length ? `<p class="empty">${ents.length ? "Nothing matches the filter" : "This folder is empty."}</p>` :
      (list ? `<div class="xrow xhead"><span></span><span></span><span>Name</span><span class="r">Size</span><span class="r">Modified</span></div>` : "") + vis.map(e => {
        const sel = selected.has(e.path), size = e.dir ? (e.tree ? bytes(e.tree) : "") : bytes(e.size);
        const chk = canPick(e) ? `<input type="checkbox" class="dschk" ${sel ? "checked" : ""} aria-label="Send ${esc(e.name)}">` : list ? "<span></span>" : "";
        const icon = `<span class="xic" ${list ? "" : `style="height:${z}px"`} data-f="${e.dir ? "" : esc(xfPage(z, e))}">${iconHTML(e, z)}</span>`;
        const at = `data-p="${esc(e.path)}" tabindex="0" title="${esc(e.name)}${size ? " · " + size : ""}"`;
        return list ? `<div class="xrow xt${sel ? " sel" : ""}" ${at}>${chk}${icon}<span class="ell">${esc(e.name)}</span><span class="r muted">${size}</span><span class="r muted">${e.mod ? day(e.mod) : ""}</span></div>`
          : `<div class="xtile xt${sel ? " sel" : ""}" ${at}>${chk}${icon}<span class="xnm">${esc(e.name)}</span></div>`;
      }).join("");
    drawStat();
    syncThumbs();
  }

  async function load(to) {
    const g = ++gen;
    loc = to; err = ""; ents = []; parent = ""; cached = false; vthumbs = false; anchor = ""; loading = true;
    stopThumbs();
    drawSide(); drawCrumbs(); drawBody();
    const p = loc.split("/");
    try {
      if (!loc) {
        ents = nodes().map(n => ({ name: n.name, path: "n/" + n.id, dir: true, dev: nodeById(n.id) || n }))
          .concat(drives.map(x => ({ name: x.name, path: x.path, dir: true, drive: true })));
      } else if (dsRaw(loc)) {
        const r = await api("/api/drop/browse?path=" + encodeURIComponent(loc));
        if (g !== gen) return;
        parent = r.parent || "";
        ents = (r.entries || []).filter(sysFilter(nasHere())).map(e => ({ name: e.name, path: e.path, dir: e.isDir, size: e.size, mod: e.modTime }));
      } else if (p.length === 2) {
        const n = nodes().find(x => x.id === p[1]);
        ents = (n ? n.folders : []).map(f => ({ name: f, path: loc + "/" + f, dir: true, share: 1, sys: isSysRoot(n, f) }));
      } else {
        parent = p.slice(0, -1).join("/");
        const r = await api("/api/fs/list?loc=" + encodeURIComponent(loc));
        if (g !== gen) return;
        cached = !!r.cached;
        vthumbs = !!r.vthumbs;
        ents = r.entries.filter(sysFilter(nasHere()))
          .sort((a, b) => (b.dir - a.dir) || a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: "base" }))
          .map(e => ({ name: e.name, path: joinLoc(to, e.name), dir: e.dir, size: e.size, mod: e.mod, tree: e.tree }));
      }
    } catch (e) {
      if (g !== gen) return;
      err = e.message;
    }
    loading = false;
    if (loc && !err) try { localStorage.setItem("at_dropsend_loc", loc); } catch (e) {}
    drawBody();
  }
  function go(to) {
    if (to !== loc) { hist.push(loc); fwd = []; filter = ""; $d("#dsq").value = ""; }
    load(to);
  }
  function toggle(e, on) {
    if (!canPick(e)) return;
    if (on === undefined) on = !selected.has(e.path);
    if (on) selected.set(e.path, pickItem(e)); else selected.delete(e.path);
  }

  if (browse) {
    const xw = $d(".xw");
    xw.addEventListener("click", ev => {
      const b = ev.target.closest("[data-ds]");
      if (b && !b.disabled) {
        const k = b.dataset.ds;
        if (k === "back") { fwd.push(loc); load(hist.pop()); }
        else if (k === "fwd") { hist.push(loc); load(fwd.pop()); }
        else if (k === "up") go(parent);
        else if (k === "home") go("");
        else if (k === "refresh") load(loc);
        else if (k === "list" || k === "grid") { view = k; drawBody(); }
        else if (k === "all") {
          const all = visible().filter(canPick), on = !all.every(e => selected.has(e.path));
          all.forEach(e => toggle(e, on));
          marks(); drawSelected();
        } else if (k === "mkdir") {
          askFolderName().then(async n => {
            if (!n) return;
            try {
              await api("/api/drop/mkdir", "POST", { path: loc, name: n });
              toast("Folder created");
              load(loc);
            } catch (e) { toast(e.message, 6000); }
          });
        }
        return;
      }
      const g = ev.target.closest("[data-go]");
      if (g) { go(g.dataset.go); return; }
      const t = ev.target.closest(".xt");
      if (!t) return;
      const e = ents.find(x => x.path === t.dataset.p);
      if (!e) return;
      const tick = ev.target.classList.contains("dschk");
      // the second click of a double click must not untick what the first one ticked
      if (!tick && ev.detail > 1) return;
      if (e.dir && !tick && !ev.ctrlKey && !ev.metaKey && !ev.shiftKey) { go(e.path); return; }
      const vis = visible().map(x => x.path), a = vis.indexOf(anchor), z = vis.indexOf(e.path);
      if (ev.shiftKey && a >= 0) {
        const on = tick ? ev.target.checked : true;
        visible().slice(Math.min(a, z), Math.max(a, z) + 1).forEach(x => toggle(x, on));
      } else {
        toggle(e, tick ? ev.target.checked : undefined);
        anchor = e.path;
      }
      marks(); drawSelected();
    });
    xw.addEventListener("keydown", ev => {
      const t = ev.target.closest(".xt");
      if (t && ev.target === t && (ev.key === "Enter" || ev.key === " ")) { ev.preventDefault(); if (ev.key === " ") { const e = ents.find(x => x.path === t.dataset.p); if (e) { toggle(e); marks(); drawSelected(); } } else t.click(); }
      else if (ev.key === "Backspace" && !ev.target.closest("input[type=search],input[type=text]") && loc) { ev.preventDefault(); go(parent); }
    });
    xw.addEventListener("input", ev => {
      if (ev.target.id === "dsq") { filter = ev.target.value; drawBody(); }
      else if (ev.target.id === "dszoom") {
        zoom = XZ[+ev.target.value][0];
        xw.style.setProperty("--z", zoom + "px");
        drawBody();
        $d("#dszoom").focus();
      }
    });
    sysChkWire(d, () => load(loc));
  }

  const createBtn = $d("#shCreate");
  createBtn.onclick = async () => {
    const errEl = $d("#shErr");
    errEl.classList.add("hide");
    const fail = m => { errEl.textContent = m; errEl.classList.remove("hide"); };
    if (!selected.size) return fail("Please select at least one file or folder to share.");
    const maxUses = maxUsesSel.value === "custom" ? (+$d("#shCustomUses").value || 1) : (+maxUsesSel.value || 0);
    createBtn.disabled = true;
    createBtn.classList.add("busy");
    try {
      const res = await api("/api/drop/share", "POST", {
        paths: [...selected.keys()],
        title: $d("#shTitle").value.trim(),
        hours: +$d("#shHours").value,
        maxUses,
        keepTunnel: $d("#shKeepTun").checked,
        ...linkBody(cfg, ltSel.value)
      });
      close();
      if (done) await done();
      showLinkDialog(res, "Send Link Created");
    } catch (e) {
      fail(e.message);
    } finally {
      createBtn.disabled = false;
      createBtn.classList.remove("busy");
    }
  };

  drawSelected();
  d.showModal();
  if (!browse) return;
  $d("#dsbody").innerHTML = '<p class="empty">Loading…</p>';
  try { fr = await api("/api/fs/roots"); } catch (e) {}
  try { drives = ((await api("/api/drop/browse?path=")).entries || []).filter(e => dsRaw(e.path)); } catch (e) { toast(e.message, 6000); }
  if (!d.isConnected) return;
  let start = "";
  try { start = localStorage.getItem("at_dropsend_loc") || ""; } catch (e) {}
  if (start.startsWith("n/") && !nodes().some(n => n.id === start.split("/")[1])) start = "";
  if (!start) {
    const n = nodes().find(x => x.id === (fr.self || (S.me || {}).node)) || nodes()[0];
    start = n ? `n/${n.id}/${pickFolder(n)}` : "";
  }
  await load(start);
}

(function () {
  const st = document.createElement("style");
  st.textContent = `
dialog.dsend{width:min(720px,96vw);max-height:94vh}dialog.dsend.browse{width:min(1180px,97vw)}
dialog.dsend .db{max-height:calc(94vh - 120px)}
.dsmain{display:grid;grid-template-columns:minmax(0,1fr);gap:10px;flex:none}
.dsend.browse .dsmain{grid-template-columns:minmax(0,1fr) 340px;height:min(56vh,500px);min-height:320px}
.dsend .xw{height:100%;min-height:0;border-radius:10px;overflow:hidden;border:1px solid var(--line)}
.dsend .xw .xmid{grid-template-columns:minmax(130px,170px) minmax(0,1fr)}
.dsend .xw .xpanes{grid-template-columns:minmax(0,1fr);grid-template-rows:minmax(0,1fr)}
.dsend .xtile,.dsend .xrow{position:relative;cursor:pointer}
.dsend .xtile .dschk{position:absolute;left:4px;top:4px;z-index:1;margin:0;opacity:0}
.dsend .xtile:hover .dschk,.dsend .xtile:focus-within .dschk,.dsend .xtile.sel .dschk{opacity:1}
@media (hover:none){.dsend .xtile .dschk{opacity:1}}
.dsend .xrow{grid-template-columns:18px 26px minmax(0,1fr) 72px 96px}.dsend .xrow .dschk{margin:0}
@container (max-width:460px){.dsend .xrow{grid-template-columns:18px 26px minmax(0,1fr) 64px}.dsend .xrow>:nth-child(5){display:none}}
.dssel{display:flex;flex-direction:column;min-height:0;border:1px solid var(--line);border-radius:10px;background:var(--bg);overflow:hidden}
.dshd{display:flex;align-items:center;gap:8px;padding:6px 8px 6px 12px;border-bottom:1px solid var(--line);min-height:40px}
.dsrows{overflow:auto;padding:4px;flex:1;min-height:0}
.dsend:not(.browse) .dsrows{max-height:36vh}
.dsrow{display:grid;grid-template-columns:36px minmax(0,1fr) auto auto;align-items:center;gap:8px;padding:3px 4px;border-radius:6px}
.dsrow:hover{background:color-mix(in srgb,var(--text) 6%,transparent)}
.dsic{display:flex;align-items:center;justify-content:center;width:36px;height:34px;overflow:hidden}.dsic img{max-width:36px;max-height:34px;border-radius:3px;object-fit:contain}
.dsic .xpage b{display:none}
.dsn{font-size:12.5px}
@media (max-width:760px){.dsend #dszoom{display:none}.dsend.browse .dsmain{grid-template-columns:minmax(0,1fr);height:auto}.dsend .xw{height:52vh;min-height:300px}.dsend .dsrows{max-height:30vh}.dsend .xw .xmid{grid-template-columns:minmax(0,1fr)}.dsend .xw .xside{display:none}}`;
  document.head.appendChild(st);
})();
