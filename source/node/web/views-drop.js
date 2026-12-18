"use strict";
// ---------- File Drop (Files & Backups > Guest Uploads / File Drop) ----------
// Supports:
//   - External Guest Upload Links (resumable chunked uploads to Cluster Master)
//   - Cluster Master Content Sharing (select files/folders, expiry & max uses, resumable Range downloads)
//   - 2 HTTPS Zero-Account Tunnels: Cloudflare Quick Tunnel (default), localhost.run (Built-in SSH)

VIEWS.drop = function (V) {
  let state = null;
  let tunnelsExpanded = false;
  const expanded = new Set();
  const expandedShares = new Set();

  const TUNNEL_OPTS = [
    ["cloudflare", "Cloudflare Quick Tunnel (Recommended)"],
    ["localhostrun", "localhost.run (Not recommended — slow/throttled fallback)"]
  ];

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
    if (!state || !state.tunnels || !provider) return 0;
    const t = state.tunnels.find(x => x.id === provider);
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
    const scope = root || V;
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

  function jobBarHTML(j) {
    const tot = j.totalBytes || 0;
    const rec = j.receivedBytes || 0;
    const p = j.status === "completed" ? 100 : (tot > 0 ? Math.min(100, Math.round((rec / tot) * 100)) : 0);
    const done = j.status === "completed";
    const meta = done
      ? `${p}% (${bytes(tot)} · ${(j.files || []).length} file${(j.files || []).length === 1 ? "" : "s"})`
      : tot > 0
        ? `${p}% (${bytes(rec)} / ${bytes(tot)}${j.rateBps > 0 ? " · " + rate(j.rateBps) : ""})`
        : j.status === "awaiting"
          ? "Waiting for sender to start"
          : "0%";
    return `
      <div style="height:7px;background:var(--bg);border:1px solid var(--line);border-radius:999px;overflow:hidden;margin:10px 0 6px">
        <div style="height:100%;width:${p}%;background:${done ? "var(--good,#22c55e)" : "var(--accent)"};border-radius:999px;transition:width .2s"></div>
      </div>
      <div class="xs muted">${esc(meta)}</div>`;
  }

  function statusPill(st) {
    switch (st) {
      case "completed": return `<span class="pill good">Completed</span>`;
      case "transferring": return `<span class="pill acc">Transferring</span>`;
      case "disconnected": return `<span class="pill warn">Disconnected (Resumable)</span>`;
      case "expired": return `<span class="pill crit">Expired</span>`;
      default: return `<span class="pill">Awaiting files</span>`;
    }
  }

  function filesDetailHTML(j) {
    if (!expanded.has(j.id) || !j.files || !j.files.length) return "";
    return `<div class="col" style="gap:6px;margin-top:10px;padding-top:10px;border-top:1px solid var(--line)">
      ${j.files.map(f => {
        const fp = f.size > 0 ? Math.min(100, Math.round(((f.received || 0) / f.size) * 100)) : (f.status === "completed" ? 100 : 0);
        return `<div class="row xs" style="justify-content:space-between;gap:8px">
          <span class="ell grow">${esc(f.name)}</span>
          <span class="muted">${fp}% · ${bytes(f.received || 0)} / ${bytes(f.size || 0)}${f.rateBps > 0 ? " · " + rate(f.rateBps) : ""}</span>
        </div>`;
      }).join("")}
    </div>`;
  }

  function jobCardHTML(j, isCompleted) {
    const canDel = S.me && (S.me.master || j.createdBy === S.me.user || can("devices.config", "*"));
    const hasFiles = j.files && j.files.length > 0;
    return `<div class="card" style="padding:14px 16px">
      <div class="row" style="justify-content:space-between;align-items:flex-start;gap:10px">
        <div class="col grow" style="min-width:0;gap:2px">
          <div class="row" style="gap:8px;flex-wrap:wrap">
            <b>${esc(j.title || "File Drop")}</b>
            ${j.comment ? `<span class="small muted">${esc(j.comment)}</span>` : ""}
          </div>
        </div>
        <div class="row" style="gap:8px;flex-wrap:wrap;justify-content:flex-end">
          <span class="xs muted">Created by <b>${esc(j.createdBy || "unknown")}</b></span>
          ${statusPill(j.status)}
        </div>
      </div>
      ${!isCompleted ? expiryBannerHTML(j.expiresAt, j.tunnelProvider) : ""}
      ${jobBarHTML(j)}
      <div class="row" style="justify-content:space-between;align-items:center;margin-top:10px;gap:8px;flex-wrap:wrap">
        <div class="row" style="gap:8px">
          ${hasFiles ? `<button class="btn sm ghost" data-drop-files="${esc(j.id)}">${expanded.has(j.id) ? "Hide files" : `Files (${j.files.length})`}</button>` : ""}
          <span class="xs muted">Updated ${ago(j.updatedAt)}</span>
        </div>
        <div class="row" style="gap:8px">
          ${!isCompleted ? `<button class="btn sm pri" data-drop-regen="${esc(j.id)}">${svg("link", 14)} Generate Link Again</button>` : `<button class="btn sm" data-act="go" data-arg="files">${svg("folder", 14)} Open in Files</button>`}
          ${canDel ? `<button class="btn sm ghost" data-drop-del="${esc(j.id)}" title="Remove job" aria-label="Remove job">${svg("trash", 14)}</button>` : ""}
        </div>
      </div>
      ${filesDetailHTML(j)}
    </div>`;
  }

  function shareStatusPill(s) {
    const now = Math.floor(Date.now() / 1000);
    if (s.expiresAt > 0 && now > s.expiresAt) return `<span class="pill crit">Expired</span>`;
    if (s.maxUses > 0 && s.uses >= s.maxUses) return `<span class="pill warn">Limit Reached</span>`;
    return `<span class="pill good">Active</span>`;
  }

  function shareCardHTML(s) {
    const canDel = S.me && (S.me.master || s.createdBy === S.me.user || can("devices.config", "*"));
    const expText = s.expiresAt > 0 ? "Expires " + when(s.expiresAt) : "Never expires";
    const usesText = s.maxUses > 0 ? `${s.uses || 0} / ${s.maxUses} uses` : `${s.uses || 0} / Unlimited uses`;
    const isExp = expandedShares.has(s.id);
    return `<div class="card" style="padding:14px 16px">
      <div class="row" style="justify-content:space-between;align-items:flex-start;gap:10px">
        <div class="col grow" style="min-width:0;gap:3px">
          <div class="row" style="gap:8px;flex-wrap:wrap">
            <b>${esc(s.title || "Shared Content")}</b>
            ${s.tunnel && s.tunnel !== "none" ? `<span class="pill acc">${esc(tunnelName(s.tunnel))}</span>` : ""}
          </div>
          <span class="xs muted">${(s.files || []).length} file${(s.files || []).length === 1 ? "" : "s"} · ${bytes(s.totalBytes || 0)} · ${esc(usesText)} · ${esc(expText)}</span>
        </div>
        <div class="row" style="gap:8px;flex-wrap:wrap;justify-content:flex-end">
          <span class="xs muted">Shared by <b>${esc(s.createdBy || "unknown")}</b></span>
          ${shareStatusPill(s)}
        </div>
      </div>
      ${expiryBannerHTML(s.expiresAt, s.tunnel)}
      <div class="row" style="justify-content:space-between;align-items:center;margin-top:10px;gap:8px;flex-wrap:wrap">
        <button class="btn sm ghost" data-share-files="${esc(s.id)}">${isExp ? "Hide files" : `Files (${(s.files || []).length})`}</button>
        ${canDel ? `<button class="btn sm ghost" data-share-del="${esc(s.id)}" title="Revoke & remove share" aria-label="Remove share">${svg("trash", 14)}</button>` : ""}
      </div>
      ${isExp && s.files && s.files.length ? `<div class="col" style="gap:5px;margin-top:10px;padding-top:10px;border-top:1px solid var(--line)">
        ${s.files.map(f => `<div class="row xs" style="justify-content:space-between;gap:8px"><span class="ell grow">${esc(f.name)}</span><span class="muted">${bytes(f.size || 0)}</span></div>`).join("")}
      </div>` : ""}
    </div>`;
  }

  function showLinkDialog(res, titleText) {
    const url = res.url || "";
    const direct = res.directUrl || "";
    const hasBoth = direct && url && direct !== url;
    const expStr = res.expiresAt > 0 ? `valid until ${when(res.expiresAt)}` : "set to never expire";
    const usesStr = res.maxUses > 0 ? ` · Max ${res.maxUses} use${res.maxUses === 1 ? "" : "s"}` : "";
    const tunStr = res.tunnelUrl ? `Via ${tunnelName(res.tunnelProvider)} zero-account tunnel` : "Direct cluster link";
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
          <span class="xs muted">Direct / Front Door Fallback Link</span>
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

  function tunnelsCardHTML(cfg, tunnels) {
    if (!tunnels || !tunnels.length) return "";
    const def = cfg.defaultTunnel || "cloudflare";
    const live = tunnels.filter(t => t.running && t.url);
    const shown = tunnelsExpanded ? tunnels : live;
    const statusPill = live.length
      ? `<span class="pill good">${live.length} live</span>`
      : `<span class="pill">None active</span>`;
    return `<div class="card" style="padding:14px 16px;margin-top:12px">
      <div class="row" style="justify-content:space-between;align-items:center;${shown.length ? "margin-bottom:10px;" : ""}gap:8px;flex-wrap:wrap">
        <div class="col" style="gap:2px">
          <div class="row" style="gap:8px;flex-wrap:wrap">
            <b>Zero-Account Tunnels</b>
            ${statusPill}
            <span class="pill good">AES-256-GCM E2EE</span>
            <span class="xs muted">Default: <b>${esc(tunnelName(def))}</b> · ${cfg.tunnelByDefault !== false ? "On by default" : "Off by default"}</span>
          </div>
          <span class="xs muted">Tunnels open only while an active File Drop job or share needs them, and close automatically when all jobs finish or expire.</span>
        </div>
        <button type="button" class="btn sm ghost" id="dropTunToggle">${tunnelsExpanded ? "Roll up" : `Show all (${tunnels.length})`}</button>
      </div>
      ${shown.length ? `<div class="col" style="gap:8px">
        ${shown.map(t => {
          const isDef = t.id === def;
          const badge = t.running && t.url
            ? `<span class="pill good">Running</span>`
            : t.available
              ? `<span class="pill">Ready</span>`
              : `<span class="pill warn">Not installed</span>`;
          const isLhr = t.id === "localhostrun";
          return `<div class="row" style="justify-content:space-between;align-items:center;gap:10px;padding:8px 10px;background:var(--bg);border:1px solid var(--line);border-radius:9px;flex-wrap:wrap">
            <div class="col" style="gap:2px;min-width:180px">
              <div class="row" style="gap:8px">
                <b>${esc(t.name)}</b>
                ${isDef ? `<span class="pill acc">Default</span>` : ""}
                ${isLhr ? `<span class="pill warn">Slow fallback</span>` : ""}
                ${badge}
              </div>
              ${isLhr ? `<span class="xs muted">Not recommended: free tier is heavily throttled and capped at 192 KB chunks. Prefer Cloudflare Quick Tunnel.</span>` : ""}
            </div>
            <div class="row grow" style="gap:8px;justify-content:flex-end;flex-wrap:wrap">
              ${t.url ? `<code class="mono xs ell" style="max-width:260px">${esc(t.url)}</code>` : (t.error ? `<span class="xs crit">${esc(t.error)}</span>` : "")}
              ${!t.available && !t.builtIn && cfg.canEdit ? `<button class="btn sm" data-tun-inst="${esc(t.id)}">Install</button>` : ""}
              ${t.running
                ? `<button class="btn sm ghost" data-tun-stop="${esc(t.id)}">Stop</button>`
                : `<button class="btn sm" data-tun-start="${esc(t.id)}">Start</button>`}
            </div>
          </div>`;
        }).join("")}
      </div>` : ""}
    </div>`;
  }

  async function openShareDialog(cfg) {
    const selected = new Map(); // path -> {name, path, isDir, size}
    let curPath = "";
    let browseData = null;

    const d = document.createElement("dialog");
    d.className = "wide";
    document.body.appendChild(d);
    const close = () => { d.close(); d.remove(); };

    d.innerHTML = `
      <div class="dh"><h3>Share Cluster Master Content</h3><button class="btn icon ghost" data-x aria-label="Close">${svg("x")}</button></div>
      <div class="db col" style="gap:12px">
        <div class="col" style="gap:6px">
          <div class="row" style="justify-content:space-between;align-items:center;gap:8px">
            <div class="row nowrap grow" style="gap:6px;min-width:0">
              <button type="button" class="btn sm ghost" id="shUp" disabled title="Up">${svg("up", 14)}</button>
              <b class="small ell" id="shWhere">Cluster Master</b>
            </div>
            <span class="xs muted" id="shSelCount">0 items selected</span>
          </div>
          <div id="shList" class="col fplist" style="gap:2px;max-height:220px;overflow:auto;border:1px solid var(--line);border-radius:9px;padding:6px;background:var(--bg)">
            <p class="empty small">Loading Cluster Master files…</p>
          </div>
        </div>
        <div id="shSelBar" class="row hide" style="gap:6px;flex-wrap:wrap"></div>
        <div class="row" style="gap:10px;flex-wrap:wrap">
          <label class="f grow" style="min-width:200px">Share title (optional)
            <input type="text" id="shTitle" placeholder="e.g. Project Deliverable">
          </label>
          <label class="f" style="min-width:160px">Expires after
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
        </div>
        <div class="row" style="gap:14px;align-items:center;flex-wrap:wrap">
          <label class="chk"><input type="checkbox" id="shUseTun" ${cfg.tunnelByDefault !== false ? "checked" : ""}><span>Use zero-account tunnel</span></label>
          <label class="f" style="min-width:200px">Tunnel provider
            <select id="shTunProv">
              ${TUNNEL_OPTS.map(([v, l]) => `<option value="${esc(v)}" ${(cfg.defaultTunnel || "cloudflare") === v ? "selected" : ""}>${esc(l)}</option>`).join("")}
            </select>
          </label>
        </div>
        <p class="crit small hide" id="shErr"></p>
      </div>
      <div class="df">
        <button type="button" class="btn" data-x>Cancel</button>
        <button type="button" class="btn pri" id="shCreate">Generate Share Link</button>
      </div>`;

    d.querySelectorAll("[data-x]").forEach(b => b.onclick = close);
    const maxUsesSel = d.querySelector("#shMaxUses");
    const customWrap = d.querySelector("#shCustomUsesWrap");
    maxUsesSel.onchange = () => customWrap.classList.toggle("hide", maxUsesSel.value !== "custom");

    function updateSelUI() {
      d.querySelector("#shSelCount").textContent = `${selected.size} item${selected.size === 1 ? "" : "s"} selected`;
      const bar = d.querySelector("#shSelBar");
      if (!selected.size) {
        bar.classList.add("hide");
        bar.innerHTML = "";
        return;
      }
      bar.classList.remove("hide");
      bar.innerHTML = Array.from(selected.values()).map(it =>
        `<span class="pill acc" style="gap:5px">${esc(it.name)} <button type="button" data-rm="${esc(it.path)}" style="background:none;border:0;color:inherit;cursor:pointer;padding:0;font-weight:700">×</button></span>`
      ).join("");
      bar.querySelectorAll("[data-rm]").forEach(b => b.onclick = () => {
        selected.delete(b.dataset.rm);
        renderList();
        updateSelUI();
      });
    }

    function renderList() {
      const list = d.querySelector("#shList");
      const entries = (browseData && browseData.entries) || [];
      d.querySelector("#shWhere").textContent = curPath || "Cluster Master Drives & Folders";
      d.querySelector("#shUp").disabled = !curPath;
      if (!entries.length) {
        list.innerHTML = `<p class="empty small">No files or folders here.</p>`;
        return;
      }
      list.innerHTML = entries.map((e, i) => `
        <div class="row nowrap" style="gap:8px;padding:4px 6px;border-radius:6px">
          ${browseData.roots ? "" : `<input type="checkbox" data-chk="${i}" ${selected.has(e.path) ? "checked" : ""}>`}
          <button type="button" class="btn ghost sm grow" style="justify-content:flex-start;min-width:0" data-open="${i}">
            ${svg(e.isDir ? "folder" : "file", 15)}
            <span class="ell">${esc(e.name)}</span>
          </button>
          ${!e.isDir ? `<span class="xs muted">${bytes(e.size || 0)}</span>` : ""}
        </div>`).join("");

      list.querySelectorAll("[data-chk]").forEach(cb => cb.onchange = () => {
        const it = entries[+cb.dataset.chk];
        if (cb.checked) selected.set(it.path, it);
        else selected.delete(it.path);
        updateSelUI();
      });
      list.querySelectorAll("[data-open]").forEach(btn => btn.onclick = () => {
        const it = entries[+btn.dataset.open];
        if (it.isDir) loadDir(it.path);
        else {
          if (selected.has(it.path)) selected.delete(it.path);
          else selected.set(it.path, it);
          renderList();
          updateSelUI();
        }
      });
    }

    async function loadDir(p) {
      curPath = p || "";
      try {
        browseData = await api("/api/drop/browse?path=" + encodeURIComponent(curPath));
        curPath = browseData.path || "";
        renderList();
      } catch (e) {
        d.querySelector("#shList").innerHTML = `<p class="crit small">${esc(e.message)}</p>`;
      }
    }

    d.querySelector("#shUp").onclick = () => loadDir((browseData && browseData.parent) || "");

    const createBtn = d.querySelector("#shCreate");
    createBtn.onclick = async () => {
      const errEl = d.querySelector("#shErr");
      errEl.classList.add("hide");
      if (!selected.size) {
        errEl.textContent = "Please select at least one file or folder to share.";
        errEl.classList.remove("hide");
        return;
      }
      const maxUses = maxUsesSel.value === "custom" ? (+d.querySelector("#shCustomUses").value || 1) : (+maxUsesSel.value || 0);
      createBtn.disabled = true;
      createBtn.classList.add("busy");
      try {
        const res = await api("/api/drop/share", "POST", {
          paths: Array.from(selected.keys()),
          title: d.querySelector("#shTitle").value.trim(),
          hours: +d.querySelector("#shHours").value,
          maxUses,
          useTunnel: d.querySelector("#shUseTun").checked,
          tunnelProvider: d.querySelector("#shTunProv").value
        });
        close();
        await load();
        showLinkDialog(res, "Cluster Share Link Created");
      } catch (e) {
        errEl.textContent = e.message;
        errEl.classList.remove("hide");
      } finally {
        createBtn.disabled = false;
        createBtn.classList.remove("busy");
      }
    };

    d.showModal();
    await loadDir("");
  }

  function render() {
    if (!state) {
      V.innerHTML = `${head("File Drop", "Files & Backups / File Drop")}<div class="card"><p class="muted">Loading File Drop…</p></div>`;
      return;
    }
    const cfg = state.config || {};
    const inc = state.incomplete || [];
    const comp = state.completed || [];
    const shares = state.shares || [];
    const tunnels = state.tunnels || [];

    V.innerHTML = `
      ${head("File Drop", "Files & Backups / File Drop")}
      <div class="card" style="padding:16px">
        <div class="row" style="justify-content:space-between;align-items:center;gap:14px;flex-wrap:wrap">
          <div class="col" style="gap:4px;min-width:220px">
            <span class="xs muted">Upload Save Location (Cluster Master)</span>
            <div class="row" style="gap:8px;flex-wrap:wrap">
              <code class="mono small" style="padding:5px 9px;background:var(--bg);border:1px solid var(--line);border-radius:7px">${esc(cfg.saveDir || "")}</code>
              ${cfg.canEdit ? `<button class="btn sm" id="dropPickDir">${svg("folder", 14)} Change Folder</button>` : ""}
            </div>
          </div>
          <div class="col" style="gap:4px">
            <span class="xs muted">Direct Endpoint</span>
            <div class="row" style="gap:8px">
              <span class="small">${svg("link", 14)} Port <b>${esc(cfg.port || 47116)}</b> · Proxy: <b>/${esc(cfg.proxyName || "drop")}</b></span>
              ${cfg.canEdit ? `<button class="btn sm ghost" id="dropEditNet" title="Configure port, proxy name, and default tunnel">${svg("edit", 14)}</button>` : ""}
            </div>
          </div>
          <div class="row" style="gap:8px;flex-wrap:wrap">
            <button class="btn pri" id="dropShareContent">${svg("folder", 16)} Share Cluster Content</button>
            <button class="btn" id="dropNewLink">${svg("plus", 16)} Create Upload Link</button>
          </div>
        </div>
      </div>

      ${tunnelsCardHTML(cfg, tunnels)}

      <div class="row" style="gap:8px;margin:20px 0 10px">
        <h3 style="margin:0">Shared Content Links</h3>
        <span class="pill">${shares.length}</span>
      </div>
      <div class="col" style="gap:10px">
        ${shares.length ? shares.map(shareCardHTML).join("") : `<div class="card"><p class="small muted" style="margin:0">No shared Cluster Master content links yet.</p></div>`}
      </div>

      <div class="row" style="gap:8px;margin:20px 0 10px">
        <h3 style="margin:0">Incomplete Upload Jobs</h3>
        <span class="pill">${inc.length}</span>
      </div>
      <div class="col" style="gap:10px">
        ${inc.length ? inc.map(j => jobCardHTML(j, false)).join("") : `<div class="card"><p class="small muted" style="margin:0">No incomplete guest upload jobs.</p></div>`}
      </div>

      <div class="row" style="gap:8px;margin:22px 0 10px">
        <h3 style="margin:0">Completed Upload Jobs</h3>
        <span class="pill">${comp.length}</span>
      </div>
      <div class="col" style="gap:10px">
        ${comp.length ? comp.map(j => jobCardHTML(j, true)).join("") : `<div class="card"><p class="small muted" style="margin:0">No completed guest upload jobs yet.</p></div>`}
      </div>
    `;

    const shareBtn = V.querySelector("#dropShareContent");
    if (shareBtn) shareBtn.onclick = () => openShareDialog(cfg);

    const newBtn = V.querySelector("#dropNewLink");
    if (newBtn) newBtn.onclick = async () => {
      await dialog({
        title: "Create Guest Upload Link",
        ok: "Create Link",
        body: `<p class="small muted">Create a shareable, AES-256-GCM end-to-end encrypted link for someone without Action Tunnel access to upload files to the Cluster Master.</p>`,
        fields: [
          { key: "label", label: "Link label (optional)", placeholder: "e.g. Client Video Assets", wide: true },
          { key: "hours", label: "Expires after (hours)", type: "number", value: 72, min: 1, max: 720 },
          { key: "useTunnel", label: "Use zero-account tunnel", type: "check", value: cfg.tunnelByDefault !== false },
          { key: "tunnelProvider", label: "Tunnel provider", type: "select", value: cfg.defaultTunnel || "cloudflare", options: TUNNEL_OPTS }
        ],
        onOk: async v => {
          const res = await api("/api/drop/link", "POST", {
            label: v.label || "",
            hours: +v.hours || 72,
            useTunnel: !!v.useTunnel,
            tunnelProvider: v.tunnelProvider || "cloudflare"
          });
          await load();
          showLinkDialog(res, "Guest Upload Link Created");
        }
      });
    };

    const pickBtn = V.querySelector("#dropPickDir");
    if (pickBtn) pickBtn.onclick = () => {
      const dummy = { value: cfg.saveDir || "" };
      const proxyInp = {
        get value() { return dummy.value; },
        set value(v) {
          dummy.value = v;
          api("/api/drop/config", "POST", { saveDir: v }).then(() => {
            toast("Save location updated");
            load();
          }).catch(e => toast(e.message));
        }
      };
      folderPick(proxyInp, { abs: 1, node: cfg.masterNodeId || S.node });
    };

    const netBtn = V.querySelector("#dropEditNet");
    if (netBtn) netBtn.onclick = async () => {
      await dialog({
        title: "File Drop & Tunnel Settings",
        ok: "Save",
        fields: [
          { key: "port", label: "Dedicated Port", type: "number", value: cfg.port || 47116, min: 1024, max: 65535 },
          { key: "proxyName", label: "Default Reverse Proxy Name", value: cfg.proxyName || "drop", placeholder: "drop" },
          { key: "defaultTunnel", label: "Default Zero-Account Tunnel", type: "select", value: cfg.defaultTunnel || "cloudflare", options: TUNNEL_OPTS },
          { key: "tunnelByDefault", label: "Offer & enable tunnel by default when generating links", type: "check", value: cfg.tunnelByDefault !== false }
        ],
        onOk: async v => {
          await api("/api/drop/config", "POST", {
            port: +v.port,
            proxyName: v.proxyName,
            defaultTunnel: v.defaultTunnel,
            tunnelByDefault: !!v.tunnelByDefault
          });
          toast("File Drop settings saved");
          await load();
        }
      });
    };

    const tunToggle = V.querySelector("#dropTunToggle");
    if (tunToggle) tunToggle.onclick = () => { tunnelsExpanded = !tunnelsExpanded; render(); };

    V.querySelectorAll("[data-tun-start]").forEach(b => b.onclick = async () => {
      const p = b.dataset.tunStart;
      b.disabled = true;
      toast("Starting " + tunnelName(p) + " tunnel…");
      try {
        await api("/api/drop/tunnel/start", "POST", { provider: p });
        toast(tunnelName(p) + " tunnel started");
        await load();
      } catch (e) {
        toast(e.message);
        await load();
      }
    });

    V.querySelectorAll("[data-tun-stop]").forEach(b => b.onclick = async () => {
      const p = b.dataset.tunStop;
      try {
        await api("/api/drop/tunnel/stop", "POST", { provider: p });
        toast(tunnelName(p) + " tunnel stopped");
        await load();
      } catch (e) { toast(e.message); }
    });

    V.querySelectorAll("[data-tun-inst]").forEach(b => b.onclick = async () => {
      const p = b.dataset.tunInst;
      b.disabled = true;
      toast("Installing " + tunnelName(p) + "…");
      try {
        await api("/api/drop/tunnel/install", "POST", { provider: p });
        toast(tunnelName(p) + " installed");
        await load();
      } catch (e) { toast(e.message); b.disabled = false; }
    });

    V.querySelectorAll("[data-share-files]").forEach(b => b.onclick = () => {
      const id = b.dataset.shareFiles;
      if (expandedShares.has(id)) expandedShares.delete(id); else expandedShares.add(id);
      render();
    });

    V.querySelectorAll("[data-share-del]").forEach(b => b.onclick = async () => {
      const id = b.dataset.shareDel;
      if (!await confirmDo("Revoke and remove this share link? Files on the Cluster Master are not deleted.", "Remove")) return;
      try {
        await api("/api/drop/share?id=" + encodeURIComponent(id), "DELETE");
        toast("Share link removed");
        await load();
      } catch (e) { toast(e.message); }
    });

    V.querySelectorAll("[data-drop-files]").forEach(b => b.onclick = () => {
      const id = b.dataset.dropFiles;
      if (expanded.has(id)) expanded.delete(id); else expanded.add(id);
      render();
    });

    V.querySelectorAll("[data-drop-regen]").forEach(b => b.onclick = async () => {
      const id = b.dataset.dropRegen;
      await dialog({
        title: "Generate Link Again",
        ok: "Generate Link",
        fields: [
          { key: "hours", label: "Expires after (hours)", type: "number", value: 72, min: 1, max: 720 },
          { key: "useTunnel", label: "Use zero-account tunnel", type: "check", value: cfg.tunnelByDefault !== false },
          { key: "tunnelProvider", label: "Tunnel provider", type: "select", value: cfg.defaultTunnel || "cloudflare", options: TUNNEL_OPTS }
        ],
        onOk: async v => {
          const res = await api("/api/drop/regen", "POST", {
            jobId: id,
            hours: +v.hours || 72,
            useTunnel: !!v.useTunnel,
            tunnelProvider: v.tunnelProvider || "cloudflare"
          });
          await load();
          showLinkDialog(res, "New Link Generated for Incomplete Job");
        }
      });
    });

    V.querySelectorAll("[data-drop-del]").forEach(b => b.onclick = async () => {
      const id = b.dataset.dropDel;
      if (!await confirmDo("Remove this guest upload job from the list? Uploaded files on disk are kept.", "Remove")) return;
      try {
        await api("/api/drop/job?id=" + encodeURIComponent(id), "DELETE");
        toast("Job removed");
        await load();
      } catch (e) { toast(e.message); }
    });
  }

  async function load() {
    try {
      state = await api("/api/drop/admin");
      if (S.view === "drop") render();
    } catch (e) {
      if (S.view === "drop") {
        V.innerHTML = `${head("File Drop", "Files & Backups / File Drop")}<div class="banner crit">${esc(e.message)}</div>`;
      }
    }
  }

  render();
  every(3000, load);
  every(1000, () => tickCountdowns(V));
};
