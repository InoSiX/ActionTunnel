"use strict";
// ---------- File Drop (Files & Backups > Guest Uploads / File Drop) ----------
// Supports:
//   - External Guest Upload Links (resumable chunked uploads to Cluster Master)
//   - Cluster Master Content Sharing (select files/folders, expiry & max uses, resumable Range downloads)
//   - 2 HTTPS Zero-Account Tunnels: Cloudflare Quick Tunnel (default), localhost.run (Built-in SSH)

VIEWS.drop = function (V) {
  let state = null;
  let tunnelsExpanded = false;
  const expandedShares = new Set();
  const expandedJobs = new Set();
  let jobFilter = "all";
  let jobQuery = "";
  let jobView = (() => { try { return localStorage.getItem("at_drop_view") === "tiles" ? "tiles" : "table"; } catch (e) { return "table"; } })();

  const TUNNEL_OPTS = [
    ["cloudflare", "Cloudflare Quick Tunnel (Recommended)"],
    ["localhostrun", "localhost.run (Not recommended — slow/throttled fallback)"]
  ];

  // a Send job's progress is what the recipient's page holds; without that (Direct Save), what was sent
  const fileGot = f => f.have || f.received || 0;
  const jobGot = j => isSend(j) && j.haveBytes ? (j.files || []).reduce((a, f) => a + fileGot(f), 0) : (j.receivedBytes || 0);

  function jobBarHTML(j) {
    const tot = j.totalBytes || 0;
    const rec = jobGot(j);
    const p = j.status === "completed" ? 100 : (tot > 0 ? Math.min(100, Math.round((rec / tot) * 100)) : 0);
    const done = j.status === "completed";
    const meta = done
      ? `${p}% (${bytes(tot)} · ${(j.files || []).length} file${(j.files || []).length === 1 ? "" : "s"})`
      : tot > 0
        ? `${p}% (${bytes(rec)} / ${bytes(tot)}${j.rateBps > 0 ? " · " + rate(j.rateBps) : ""})`
        : j.status === "awaiting"
          ? (isSend(j) ? "Waiting for the download to start" : "Waiting for sender to start")
          : "0%";
    // the filing scientist, while files move and for the transfer just watched to its end
    const moving = !done && j.status === "transferring";
    const scene = moving || (done && xsSeen("drop:" + j.id))
      ? xsHTML("drop:" + j.id, tot > 0 ? rec / tot : 0, j.rateBps, tot, done ? "done" : "run") : "";
    return `
      ${scene}
      <div style="height:7px;background:var(--bg);border:1px solid var(--line);border-radius:999px;overflow:hidden;margin:10px 0 6px">
        <div style="height:100%;width:${p}%;background:${done ? "var(--good,#22c55e)" : "var(--accent)"};border-radius:999px;transition:width .2s"></div>
      </div>
      <div class="xs muted">${esc(meta)}</div>`;
  }

  // Send jobs: how sure the arrival is
  const PROOF = {
    sent: ["Sent", "Every byte left this device. Waiting to hear that it arrived."],
    received: ["Received", "The recipient's page has every file. Their browser saves it from there."],
    saved: ["Saved", "The recipient's browser wrote every file to disk."],
    assumed: ["Assumed received", "Every byte was sent and nothing went wrong since, but the recipient's browser could not confirm it."]
  };

  function statusPill(st, kind, proof) {
    switch (st) {
      case "completed": {
        const p = PROOF[proof];
        return p ? `<span class="pill ${proof === "sent" ? "acc" : "good"}" title="${esc(p[1])}">${p[0]}</span>` : `<span class="pill good">Completed</span>`;
      }
      case "transferring": return `<span class="pill acc">${kind === "send" ? "Sending" : "Receiving"}</span>`;
      case "disconnected": return `<span class="pill warn">Disconnected${kind === "send" ? "" : " (Resumable)"}</span>`;
      case "expired": return `<span class="pill crit">Expired</span>`;
      default: return `<span class="pill">${kind === "send" ? "Opened, not started" : "Awaiting files"}</span>`;
    }
  }
  // after 1.0.1: every job says which way it went
  const isSend = j => j.kind === "send";
  function kindPill(j) {
    return isSend(j)
      ? `<span class="pill acc" title="Files sent from the Cluster Master with a Send link">${svg("up", 12)} Send</span>`
      : `<span class="pill" title="Files someone sent you with a Receive link">${svg("down", 12)} Receive</span>`;
  }

  function jobPct(j) {
    const tot = j.totalBytes || 0;
    return j.status === "completed" ? 100 : (tot > 0 ? Math.min(100, Math.round((jobGot(j) / tot) * 100)) : 0);
  }

  // 0.9.8: jobs are small squares with the essentials; a double click opens the full details
  function jobTileHTML(j) {
    const p = jobPct(j);
    const done = j.status === "completed";
    const n = (j.files || []).length;
    const sub = done
      ? `${n} file${n === 1 ? "" : "s"} · ${bytes(j.totalBytes || 0)}`
      : j.status === "awaiting" ? (isSend(j) ? "Not started" : "Waiting for sender")
        : `${bytes(jobGot(j))} / ${bytes(j.totalBytes || 0)}`;
    const rateTxt = j.status === "transferring" && j.rateBps > 0 ? " · " + rate(j.rateBps) : "";
    return `<div class="droptile${done ? " done" : ""}" tabindex="0" role="button" data-drop-tile="${esc(j.id)}" title="${esc(j.title || "File Drop")}${j.remoteIp ? " · " + esc(j.remoteIp) : ""}: double-click for details" aria-label="${isSend(j) ? "Send" : "Receive"}: ${esc(j.title || "File Drop")}, ${esc(j.status)}. Double-click for details">
      <div>${statusPill(j.status, j.kind, j.proof)}</div>
      <span class="xs dtk ell"><b>${svg(isSend(j) ? "up" : "down", 12)} ${isSend(j) ? "Send" : "Receive"}</b>${j.remoteIp ? ` <span class="muted">· ${esc(j.remoteIp)}</span>` : ""}</span>
      <b class="dtt">${esc(j.title || "File Drop")}</b>
      <div class="dtp">${p}%</div>
      <div class="dtbar"><div style="width:${p}%"></div></div>
      <span class="xs muted ell">${esc(sub + rateTxt)}</span>
    </div>`;
  }

  const TILE_CSS = `<style>
    .dropgrid{display:grid;grid-template-columns:repeat(auto-fill,minmax(168px,1fr));gap:10px}
    .droptile{aspect-ratio:1;display:flex;flex-direction:column;gap:6px;padding:12px;border:1px solid var(--line);border-radius:12px;background:var(--card,var(--bg));cursor:default;user-select:none;min-width:0;overflow:hidden}
    .droptile:hover,.droptile:focus-visible{border-color:var(--accent);outline:none}
    .droptile .pill{max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;flex:0 1 auto;min-width:0}
    .droptile .dtk svg{vertical-align:-2px}
    .droptile .dtt{font-size:13px;line-height:1.25;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;word-break:break-word}
    .droptile .dtp{font-size:24px;font-weight:700;margin-top:auto;line-height:1}
    .droptile .dtbar{height:6px;background:var(--bg);border:1px solid var(--line);border-radius:999px;overflow:hidden}
    .droptile .dtbar>div{height:100%;background:var(--accent);border-radius:999px;transition:width .2s}
    .droptile.done .dtbar>div{background:var(--good,#22c55e)}
    .droptbl{width:100%;border-collapse:collapse;font-size:13px}
    .droptbl th{text-align:left;padding:8px 10px;border-bottom:1px solid var(--line);color:var(--muted);font-size:12px;font-weight:600;white-space:nowrap}
    .droptbl td{padding:9px 10px;border-bottom:1px solid var(--line);vertical-align:middle}
    .droptbl tr.droprow{cursor:pointer}
    .droptbl tr.droprow:hover td{background:color-mix(in srgb,var(--text) 4%,transparent)}
    .droptbl .dbar{height:5px;background:var(--bg);border:1px solid var(--line);border-radius:999px;overflow:hidden;min-width:80px}
    .droptbl .dbar>div{height:100%;background:var(--accent);transition:width .2s}
    .droptbl .dbar.done>div{background:var(--good,#22c55e)}
    .droptbl tr.dropexp td{background:var(--bg);padding:10px 18px}
    .dropfilterbar{display:flex;flex-wrap:wrap;gap:8px;align-items:center;justify-content:space-between;margin:18px 0 10px}
  </style>`;

  function filterJobs(list) {
    const q = jobQuery.trim().toLowerCase();
    return list.filter(j => {
      if (jobFilter === "active" && j.status === "completed") return false;
      if (jobFilter === "completed" && j.status !== "completed") return false;
      if (jobFilter === "receive" && isSend(j)) return false;
      if (jobFilter === "send" && !isSend(j)) return false;
      if (q) {
        const hay = `${j.title || ""} ${j.linkLabel || ""} ${j.createdBy || ""} ${j.remoteIp || ""}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }

  function jobsTableHTML(list) {
    if (!list.length) return `<div class="card"><p class="small muted" style="margin:0">No matching Send or Receive jobs.</p></div>`;
    return `<div class="card tight"><div class="scroll"><table class="droptbl">
      <thead><tr><th>Job</th><th>Direction</th><th>Status</th><th>Progress</th><th>IP</th><th class="r">Actions</th></tr></thead>
      <tbody>${list.map(j => {
        const p = jobPct(j), done = j.status === "completed", send = isSend(j), exp = expandedJobs.has(j.id);
        const files = j.files || [];
        return `<tr class="droprow" data-drop-row="${esc(j.id)}">
          <td><b>${exp ? "▾" : "▸"} ${esc(j.title || "File Drop")}</b><div class="xs muted">by ${esc(j.createdBy || "unknown")}${j.linkLabel ? " · " + esc(j.linkLabel) : ""} · ${esc(ago(j.updatedAt))}</div></td>
          <td style="white-space:nowrap">${kindPill(j)}</td>
          <td style="white-space:nowrap">${statusPill(j.status, j.kind, j.proof)}</td>
          <td style="min-width:140px">
            <div class="row nowrap" style="gap:8px;align-items:center"><div class="dbar grow${done ? " done" : ""}"><div style="width:${p}%"></div></div><span class="xs mono">${p}%</span></div>
            <div class="xs muted">${bytes(done ? j.totalBytes || 0 : jobGot(j))} / ${bytes(j.totalBytes || 0)}${!done && j.rateBps > 0 ? " · " + rate(j.rateBps) : ""}</div>
          </td>
          <td class="xs mono muted">${j.remoteIp ? esc(j.remoteIp) : "—"}</td>
          <td class="r" style="white-space:nowrap">
            ${!done && !send ? `<button class="btn sm" data-drop-regen="${esc(j.id)}" title="Generate a fresh link for this incomplete job">Regen</button> ` : ""}
            ${done && j.openLoc ? `<button class="btn sm" data-drop-open="${esc(j.openLoc)}" title="Open folder">Open</button> ` : ""}
            <button class="btn sm ghost" data-drop-detail="${esc(j.id)}" title="Full details">Details</button>
          </td>
        </tr>${exp ? `<tr class="dropexp"><td colspan="6">${files.length ? `<div class="col" style="gap:6px">${files.map(f => {
          const fp = f.size > 0 ? Math.min(100, Math.round((fileGot(f) / f.size) * 100)) : (f.status === "completed" ? 100 : 0);
          return `<div class="row xs" style="gap:10px;align-items:center"><span class="ell" style="width:220px;max-width:45vw">${esc(f.name)}</span><div class="dbar grow${f.status === "completed" ? " done" : ""}"><div style="width:${fp}%"></div></div><span class="mono muted">${fp}%</span><span class="muted">${bytes(fileGot(f))} / ${bytes(f.size || 0)}</span></div>`;
        }).join("")}</div>` : `<span class="xs muted">No files yet.</span>`}</td></tr>` : ""}`;
      }).join("")}</tbody></table></div></div>`;
  }

  let detailId = null;
  function jobDetailBody(j) {
    const p = jobPct(j);
    const done = j.status === "completed";
    const files = j.files || [];
    const tun = j.tunnelProvider ? tunnelName(j.tunnelProvider) + " tunnel" : "Direct link";
    const send = isSend(j);
    return `
      <div class="row" style="gap:8px;flex-wrap:wrap;align-items:center">${kindPill(j)}${statusPill(j.status, j.kind, j.proof)}${j.comment ? `<span class="small">${esc(j.comment)}</span>` : ""}</div>
      ${!done && !send ? expiryBannerHTML(j.expiresAt, j.tunnelProvider) : ""}
      ${jobBarHTML(j)}
      <dl class="kv">
        <dt>Type</dt><dd>${send ? "Send: a guest downloaded files from the Cluster Master" : "Receive: a guest sent files to the Cluster Master"}</dd>
        <dt>Link made by</dt><dd>${esc(j.createdBy || "unknown")}</dd>
        <dt>${send ? "Sent to" : "Sent from"}</dt><dd class="mono small">${j.remoteIp ? `${esc(j.remoteIp)} <button type="button" class="btn sm ghost" data-copy-ip="${esc(j.remoteIp)}" title="Copy the address" aria-label="Copy the address">${svg("copy", 12)}</button>` : `<span class="muted">${send ? "Not recorded" : "Not recorded (before the files started)"}</span>`}</dd>
        ${j.linkLabel ? `<dt>Link label</dt><dd>${esc(j.linkLabel)}</dd>` : ""}
        <dt>Link</dt><dd>${esc(tun)}</dd>
        <dt>${send ? "Opened" : "Created"}</dt><dd>${esc(when(j.createdAt))}</dd>
        <dt>Last activity</dt><dd>${esc(when(j.updatedAt))} (${esc(ago(j.updatedAt))})</dd>
        ${!done && j.expiresAt ? `<dt>Link expires</dt><dd>${esc(when(j.expiresAt))}</dd>` : ""}
        <dt>${send ? "Progress" : "Received"}</dt><dd>${p}% · ${bytes(done ? j.receivedBytes || 0 : jobGot(j))} of ${bytes(j.totalBytes || 0)}${j.rateBps > 0 && !done ? " · " + rate(j.rateBps) : ""}</dd>
        ${done && PROOF[j.proof] ? `<dt>Arrival</dt><dd>${esc(PROOF[j.proof][1])}</dd>` : ""}
        ${j.saveSubdir ? `<dt>Saved in</dt><dd class="mono small">${esc(((state && state.config && state.config.saveDir) || "") + "/" + j.saveSubdir)}</dd>` : ""}
      </dl>
      <h4 class="lbl" style="margin:6px 0 0">Files (${files.length})</h4>
      ${files.length ? `<div class="col" style="gap:6px;max-height:260px;overflow:auto">
        ${files.map(f => {
          const fp = f.size > 0 ? Math.min(100, Math.round((fileGot(f) / f.size) * 100)) : (f.status === "completed" ? 100 : 0);
          return `<div class="row xs" style="justify-content:space-between;gap:8px">
            <span class="ell grow">${esc(f.name)}</span>
            <span class="muted">${fp}% · ${bytes(fileGot(f))} / ${bytes(f.size || 0)}${f.rateBps > 0 ? " · " + rate(f.rateBps) : ""}</span>
          </div>`;
        }).join("")}
      </div>` : `<p class="small muted">No files yet.</p>`}`;
  }

  function findJob(id) {
    if (!state) return null;
    return (state.incomplete || []).concat(state.completed || []).find(j => j.id === id) || null;
  }

  function openJobDetails(id) {
    const j = findJob(id);
    if (!j) return;
    const cfg = (state && state.config) || {};
    const done = j.status === "completed";
    const canDel = S.me && (S.me.master || j.createdBy === S.me.user || can("devices.config", "*"));
    const old = document.getElementById("dropJobDlg");
    if (old) { old.close(); old.remove(); }
    const d = document.createElement("dialog");
    d.id = "dropJobDlg";
    d.className = "wide";
    d.innerHTML = `
      <div class="dh"><h3 class="ell">${esc(j.title || "File Drop")}</h3><button class="btn icon ghost" data-x aria-label="Close">${svg("x")}</button></div>
      <div class="db col" style="gap:10px" id="dropJobBody">${jobDetailBody(j)}</div>
      <div class="df">
        ${canDel ? `<button class="btn ghost" data-del>${svg("trash", 14)} Remove</button>` : ""}
        <button class="btn" data-x>Close</button>
        ${done
          ? (j.openLoc ? `<button class="btn pri" data-open title="Open the folder in a window of its own">${svg("popout", 14)} Open Folder</button>` : "")
          : !isSend(j) ? `<button class="btn pri" data-regen>${svg("link", 14)} Generate Link Again</button>` : ""}
      </div>`;
    document.body.appendChild(d);
    detailId = id;
    const close = () => { detailId = null; d.close(); d.remove(); };
    d.addEventListener("close", () => { detailId = null; if (d.isConnected) d.remove(); });
    d.querySelectorAll("[data-x]").forEach(b => b.onclick = close);
    const ob = d.querySelector("[data-open]");
    if (ob) ob.onclick = () => { close(); dropOpenFolder(j.openLoc); };
    d.addEventListener("click", async e => {
      const b = e.target.closest("[data-copy-ip]");
      if (!b) return;
      try { await clipWrite(b.dataset.copyIp); toast("Address copied"); } catch (err) { toast(err.message); }
    });
    const rb = d.querySelector("[data-regen]");
    if (rb) rb.onclick = () => { close(); regenJob(cfg, id); };
    const db = d.querySelector("[data-del]");
    if (db) db.onclick = async () => {
      if (!await confirmDo(isSend(j) ? "Remove this Send job from the list? The Send link and its files are not changed." : "Remove this Receive job from the list? Files already received stay on disk." + (done ? "" : " Its link stops working."), "Remove")) return;
      try {
        await api("/api/drop/job?id=" + encodeURIComponent(id), "DELETE");
        toast("Job removed");
        close();
        await load();
      } catch (e) { toast(e.message); }
    };
    d.showModal();
  }

  async function regenJob(cfg, id) {
    await dialog({
      title: "Generate Link Again",
      ok: "Generate Link",
      body: linkRowHTML(cfg, 72) + `<div style="margin-top:10px">${linkWarnHTML(linkDefault(cfg) === "direct")}</div>`,
      init: d => wireLinkType(d),
      onOk: async v => {
        const res = await api("/api/drop/regen", "POST", Object.assign({
          jobId: id,
          hours: +v.hours || 72
        }, linkBody(cfg, v.linkType)));
        await load();
        showLinkDialog(res, "New Link Generated for Incomplete Job");
      }
    });
  }

  function shareStatusPill(s) {
    if (s.closed) return `<span class="pill good">Completed</span>`;
    const now = Math.floor(Date.now() / 1000);
    if (s.expiresAt > 0 && now > s.expiresAt) return `<span class="pill crit">Expired</span>`;
    if (s.maxUses > 0 && s.uses >= s.maxUses) return `<span class="pill warn">Limit Reached</span>`;
    return `<span class="pill good">Active</span>`;
  }

  // Guests whose browser can only use Direct Save can ask for a Direct link (no tunnel service).
  function directReqsHTML(s) {
    const reqs = (s.directReqs || []).filter(q => q.status === "pending" || q.status === "approved");
    if (!reqs.length) return "";
    return reqs.map(q => q.status === "pending"
      ? `<div class="banner warn small" style="margin-top:10px;flex-wrap:wrap">${svg("warn", 16)}<span class="grow"><b>Direct link requested</b> ${esc(when(q.at))}. A guest's browser can only save these files with Direct Save, which isn't end-to-end encrypted through ${esc(tunnelName(s.tunnel))}. Approve to send them a Direct link (your DDNS address, no tunnel service, one use). They get it on their page right away.</span>
          ${q.canAnswer ? `<span class="row" style="gap:6px"><button class="btn sm pri" data-dreq-ok="${esc(s.id)}" data-dreq-s="${esc(q.session)}">Approve</button><button class="btn sm" data-dreq-no="${esc(s.id)}" data-dreq-s="${esc(q.session)}">Decline</button></span>` : ""}</div>`
      : q.url ? `<div class="banner info small" style="margin-top:10px;flex-wrap:wrap">${svg("check", 16)}<span class="grow"><b>Direct link sent</b> to the guest's page. You can copy it too.</span><button class="btn sm" data-dreq-copy="${esc(q.url)}">Copy Direct Link</button></div>` : "").join("");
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
      ${!s.closed ? expiryBannerHTML(s.expiresAt, s.tunnel) : ""}
      ${s.fromShare ? `<div class="xs muted" style="margin-top:6px">Direct link made for a guest who asked for one (no tunnel service, one use).</div>` : ""}
      ${directReqsHTML(s)}
      <div class="row" style="justify-content:space-between;align-items:center;margin-top:10px;gap:8px;flex-wrap:wrap">
        <button class="btn sm ghost" data-share-files="${esc(s.id)}">${isExp ? "Hide files" : `Files (${(s.files || []).length})`}</button>
        ${canDel ? `<button class="btn sm ghost" data-share-del="${esc(s.id)}" title="Revoke & remove share" aria-label="Remove share">${svg("trash", 14)}</button>` : ""}
      </div>
      ${isExp && s.files && s.files.length ? `<div class="col" style="gap:5px;margin-top:10px;padding-top:10px;border-top:1px solid var(--line)">
        ${s.files.map(f => `<div class="row xs" style="justify-content:space-between;gap:8px"><span class="ell grow">${esc(f.name)}</span><span class="muted">${bytes(f.size || 0)}</span></div>`).join("")}
      </div>` : ""}
    </div>`;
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
        <button type="button" class="btn sm ghost" id="dropTunToggle" style="${tunnelsExpanded ? "font-size:18px;font-weight:700;min-width:34px;justify-content:center" : ""}" title="${tunnelsExpanded ? "Roll up" : "Show all tunnels"}" aria-label="${tunnelsExpanded ? "Roll up" : "Show all tunnels"}">${tunnelsExpanded ? "^" : `Show all (${tunnels.length})`}</button>
      </div>
      ${shown.length ? `<div class="row" style="gap:8px;flex-wrap:wrap">
        ${shown.map(t => {
          const isDef = t.id === def;
          const badge = t.running && t.url
            ? `<span class="pill good">Running</span>`
            : t.available
              ? `<span class="pill">Ready</span>`
              : `<span class="pill warn">Not installed</span>`;
          const tip = t.url || t.error || "";
          return `<div class="row nowrap" style="gap:6px;align-items:center;padding:4px 6px 4px 10px;background:var(--bg);border:1px solid var(--line);border-radius:999px" ${tip ? `title="${esc(tip)}"` : ""}>
            <b class="small">${esc(t.name)}</b>
            ${isDef ? `<span class="pill acc">Default</span>` : ""}
            ${t.id === "localhostrun" ? `<span class="pill warn" title="Not recommended: free tier is heavily throttled and capped at 192 KB chunks. Prefer Cloudflare Quick Tunnel.">Slow fallback</span>` : ""}
            ${badge}
            ${t.error && !t.running ? `<span class="xs crit" style="max-width:180px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(t.error)}</span>` : ""}
            ${!t.available && !t.builtIn && cfg.canEdit ? `<button class="btn sm" data-tun-inst="${esc(t.id)}">Install</button>` : ""}
            ${t.running ? `<button class="btn sm ghost" data-tun-stop="${esc(t.id)}">Stop</button>` : ""}
          </div>`;
        }).join("")}
      </div>` : ""}
    </div>`;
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
            <span class="xs muted">Receive Save Location (a shared folder on the Cluster Master)</span>
            <div class="row" style="gap:8px;flex-wrap:wrap;align-items:center">
              ${cfg.saveDirChosen && cfg.saveLoc
                ? `<button type="button" class="btn sm ghost" id="dropOpenSave" title="${esc(cfg.saveDir || "")}: open in a window of its own" style="padding:5px 9px;background:var(--bg);border:1px solid var(--line);border-radius:7px">${svg("folder", 14)} <b>${esc(locNice(cfg.saveLoc))}</b></button><span class="xs muted mono">${esc(cfg.saveDir || "")}</span>`
                : `<code class="mono small" style="padding:5px 9px;background:var(--bg);border:1px solid var(--line);border-radius:7px">${esc(cfg.saveDirChosen ? (cfg.saveDir || "") : "Not chosen yet")}</code>`}
              ${cfg.saveDirChosen && cfg.saveDirFree > 0 ? `<span class="pill good">${bytes(cfg.saveDirFree)} free</span>` : ""}
              ${cfg.canEdit ? `<button class="btn sm" id="dropPickDir">${svg("folder", 14)} ${cfg.saveDirChosen ? "Change Folder" : "Choose Folder"}</button>` : ""}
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
            <button class="btn pri" id="dropShareContent" title="Send files from a shared folder or the Cluster Master to someone with a link">${svg("up", 16)} Send</button>
            <button class="btn" id="dropNewLink" title="Make a link someone can use to send files to the Cluster Master">${svg("down", 16)} Receive</button>
          </div>
        </div>
        ${cfg.saveDirChosen && cfg.saveDirError ? `<div class="banner crit small" style="margin-top:12px">${svg("folder", 16)}<span><b>Guests can't upload right now.</b> ${esc(cfg.saveDirError)}</span></div>` : ""}
        ${!cfg.saveDirChosen ? `<div class="banner warn small" style="margin-top:12px">${svg("folder", 16)}<span>${cfg.canEdit ? "Choose the folder where File Drop saves the files people send you before you send or receive." : "An admin has to choose File Drop's save folder before files can be received."}</span></div>` : ""}
      </div>

      ${tunnelsCardHTML(cfg, tunnels)}

      <div class="row" style="gap:8px;margin:20px 0 10px">
        <h3 style="margin:0">Shared Content Links</h3>
        <span class="pill">${shares.length}</span>
      </div>
      <div class="col" style="gap:10px">
        ${shares.length ? shares.map(shareCardHTML).join("") : `<div class="card"><p class="small muted" style="margin:0">No shared Cluster Master content links yet.</p></div>`}
      </div>

      ${TILE_CSS}
      ${(() => {
        const allJobs = inc.concat(comp);
        const fInc = filterJobs(inc), fComp = filterJobs(comp), fAll = filterJobs(allJobs);
        const pills = [["all", `All (${allJobs.length})`], ["active", `Active (${inc.length})`], ["receive", "Receive"], ["send", "Send"], ["completed", `Completed (${comp.length})`]];
        const bar = `<div class="dropfilterbar">
          <div class="row" style="gap:6px;flex-wrap:wrap;align-items:center">
            <input type="search" id="dropJobSearch" placeholder="Filter jobs (title, label, IP)…" value="${esc(jobQuery)}" style="width:220px;min-height:32px">
            ${pills.map(([k, lbl]) => `<button type="button" class="btn sm ${jobFilter === k ? "on" : ""}" data-drop-filter="${k}" aria-pressed="${jobFilter === k}">${esc(lbl)}</button>`).join("")}
          </div>
          <div class="row" style="gap:6px;align-items:center">
            <button type="button" class="btn sm ${jobView === "table" ? "on" : ""}" data-drop-view="table" aria-pressed="${jobView === "table"}">${svg("list", 14)} Table</button>
            <button type="button" class="btn sm ${jobView === "tiles" ? "on" : ""}" data-drop-view="tiles" aria-pressed="${jobView === "tiles"}">${svg("grid", 14)} Tiles</button>
          </div>
        </div>`;
        if (jobView === "table") {
          return bar + `
            <div class="row" style="gap:8px;margin:8px 0 10px;align-items:center">
              <h3 style="margin:0">Send &amp; Receive Jobs</h3>
              <span class="pill">${fAll.length}</span>
              <span class="xs muted grow">Click a row to expand files</span>
              ${inc.length ? `<button class="btn sm ghost" data-drop-clear="incomplete" title="Remove incomplete jobs from the list">${svg("trash", 14)} Clear Incomplete</button>` : ""}
              ${comp.length ? `<button class="btn sm ghost" data-drop-clear="completed" title="Remove completed jobs from the list">${svg("trash", 14)} Clear Completed</button>` : ""}
            </div>` + jobsTableHTML(fAll);
        }
        return bar + `
          <div class="row" style="gap:8px;margin:8px 0 10px;align-items:center">
            <h3 style="margin:0">Incomplete Send &amp; Receive Jobs</h3>
            <span class="pill">${fInc.length}</span>
            ${fInc.length || fComp.length ? `<span class="xs muted grow">Double-click a job for its details</span>` : `<span class="grow"></span>`}
            ${inc.length ? `<button class="btn sm ghost" data-drop-clear="incomplete" title="Remove the incomplete jobs from the list">${svg("trash", 14)} Clear</button>` : ""}
          </div>
          ${fInc.length ? `<div class="dropgrid">${fInc.map(jobTileHTML).join("")}</div>` : `<div class="card"><p class="small muted" style="margin:0">No incomplete Send or Receive jobs.</p></div>`}
          <div class="row" style="gap:8px;margin:22px 0 10px;align-items:center">
            <h3 style="margin:0">Completed Send &amp; Receive Jobs</h3>
            <span class="pill">${fComp.length}</span>
            <span class="grow"></span>
            ${comp.length ? `<button class="btn sm ghost" data-drop-clear="completed" title="Remove the completed jobs from the list (files stay where they are)">${svg("trash", 14)} Clear</button>` : ""}
          </div>
          ${fComp.length ? `<div class="dropgrid">${fComp.map(jobTileHTML).join("")}</div>` : `<div class="card"><p class="small muted" style="margin:0">No completed Send or Receive jobs yet.</p></div>`}`;
      })()}
    `;

    const shareBtn = V.querySelector("#dropShareContent");
    if (shareBtn) shareBtn.onclick = () => needFolder(cfg, () => dropSend({ cfg, browse: true, done: load }));

    const newBtn = V.querySelector("#dropNewLink");
    if (newBtn) newBtn.onclick = () => needFolder(cfg, async () => {
      await dialog({
        title: "Receive files",
        ok: "Create Link",
        body: `<p class="small muted" style="margin-top:0">Create a shareable, AES-256-GCM end-to-end encrypted link for someone without Action Tunnel access to send files to the Cluster Master.</p>
          <label class="f" style="margin:0">Link label (optional)<input type="text" name="label" maxlength="60" placeholder="e.g. Client Video Assets" autocomplete="off"></label>
          ${linkRowHTML(cfg, 72)}
          <div style="margin-top:10px">${linkWarnHTML(linkDefault(cfg) === "direct")}</div>`,
        init: d => wireLinkType(d),
        onOk: async v => {
          const res = await api("/api/drop/link", "POST", Object.assign({
            label: v.label || "",
            hours: +v.hours || 72
          }, linkBody(cfg, v.linkType)));
          await load();
          showLinkDialog(res, "Receive Link Created");
        }
      });
    });

    const pickBtn = V.querySelector("#dropPickDir");
    if (pickBtn) pickBtn.onclick = () => pickSaveDir(cfg);
    const openSave = V.querySelector("#dropOpenSave");
    if (openSave) openSave.onclick = () => dropOpenFolder(cfg.saveLoc);

    V.querySelectorAll("[data-drop-clear]").forEach(b => b.onclick = async () => {
      const which = b.dataset.dropClear;
      const msg = which === "completed"
        ? "Clear the completed Send and Receive jobs from the list? Files that were received stay in the save folder."
        : "Clear the incomplete Send and Receive jobs from the list? Jobs transferring right now are kept. A cleared Receive job's link stops working; files already received stay on disk.";
      if (!await confirmDo(msg, "Clear")) return;
      try {
        const r = await api("/api/drop/jobs/clear", "POST", { which });
        toast(`${r.cleared || 0} job${r.cleared === 1 ? "" : "s"} cleared${r.kept ? ` · ${r.kept} still transferring kept` : ""}`);
        await load();
      } catch (e) { toast(e.message); }
    });

    const netBtn = V.querySelector("#dropEditNet");
    if (netBtn) netBtn.onclick = async () => {
      await dialog({
        title: "File Drop & Tunnel Settings",
        ok: "Save",
        fields: [
          { key: "port", label: "Dedicated Port", type: "number", value: cfg.port || 47116, min: 1024, max: 65535 },
          { key: "proxyName", label: "Default Reverse Proxy Name", value: cfg.proxyName || "drop", placeholder: "drop" },
          { key: "defaultTunnel", label: "Default Zero-Account Tunnel", type: "select", value: cfg.defaultTunnel || "cloudflare", options: TUNNEL_OPTS },
          { key: "tunnelByDefault", label: "Offer & enable tunnel by default when generating links", type: "check", value: cfg.tunnelByDefault !== false },
          { key: "dlStreams", label: "Parallel downloads per file for Send links (1 to 16; more is faster on slow or far-away connections)", type: "number", value: cfg.dlStreams || 6, min: 1, max: 16 }
        ],
        onOk: async v => {
          await api("/api/drop/config", "POST", {
            port: +v.port,
            proxyName: v.proxyName,
            defaultTunnel: v.defaultTunnel,
            tunnelByDefault: !!v.tunnelByDefault,
            dlStreams: +v.dlStreams || 6
          });
          toast("File Drop settings saved");
          await load();
        }
      });
    };

    const tunToggle = V.querySelector("#dropTunToggle");
    if (tunToggle) tunToggle.onclick = () => { tunnelsExpanded = !tunnelsExpanded; render(); };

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

    const answerReq = async (b, approve) => {
      b.disabled = true;
      try {
        const r = await api("/api/drop/share/direct/answer", "POST", { id: b.dataset.dreqOk || b.dataset.dreqNo, session: b.dataset.dreqS, approve });
        toast(approve ? "Direct link sent to the guest" : "Request declined");
        if (approve && r.url) { try { await clipWrite(r.url); toast("Direct link sent to the guest and copied"); } catch (_) {} }
        await load();
      } catch (e) { b.disabled = false; toast(e.message); }
    };
    V.querySelectorAll("[data-dreq-ok]").forEach(b => b.onclick = () => answerReq(b, true));
    V.querySelectorAll("[data-dreq-no]").forEach(b => b.onclick = () => answerReq(b, false));
    V.querySelectorAll("[data-dreq-copy]").forEach(b => b.onclick = async () => {
      try { await clipWrite(b.dataset.dreqCopy); toast("Direct link copied"); } catch (e) { toast(e.message); }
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

    V.querySelectorAll("[data-drop-tile]").forEach(t => {
      t.ondblclick = () => openJobDetails(t.dataset.dropTile);
      t.onkeydown = e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); openJobDetails(t.dataset.dropTile); } };
    });

    const js = V.querySelector("#dropJobSearch");
    if (js) js.oninput = e => {
      const pos = e.target.selectionStart || 0;
      jobQuery = e.target.value;
      render();
      const next = V.querySelector("#dropJobSearch");
      if (next) { next.focus(); try { next.setSelectionRange(pos, pos); } catch (_) {} }
    };
    V.querySelectorAll("[data-drop-filter]").forEach(b => b.onclick = () => { jobFilter = b.dataset.dropFilter; render(); });
    V.querySelectorAll("[data-drop-view]").forEach(b => b.onclick = () => {
      jobView = b.dataset.dropView;
      try { localStorage.setItem("at_drop_view", jobView); } catch (_) {}
      render();
    });
    V.querySelectorAll("[data-drop-row]").forEach(tr => tr.onclick = e => {
      if (e.target.closest("button")) return;
      const id = tr.dataset.dropRow;
      if (expandedJobs.has(id)) expandedJobs.delete(id); else expandedJobs.add(id);
      render();
    });
    V.querySelectorAll("[data-drop-regen]").forEach(b => b.onclick = e => { e.stopPropagation(); regenJob(cfg, b.dataset.dropRegen); });
    V.querySelectorAll("[data-drop-open]").forEach(b => b.onclick = e => { e.stopPropagation(); dropOpenFolder(b.dataset.dropOpen); });
    V.querySelectorAll("[data-drop-detail]").forEach(b => b.onclick = e => { e.stopPropagation(); openJobDetails(b.dataset.dropDetail); });

  }

  // "n/<device>/Folder/a/b" -> "Folder › a › b"
  function locNice(loc) {
    return String(loc || "").split("/").slice(2).join(" › ");
  }

  async function saveSaveLoc(loc, then) {
    try {
      const r = await api("/api/drop/config", "POST", { saveLoc: loc });
      toast(r.published ? "Save location updated and published as a shared folder" : "Save location updated");
      await load();
      if (then && state && state.config && state.config.saveDirChosen) then(state.config);
    } catch (e) { toast(e.message, 6000); }
  }

  // after 1.0.1: the save folder is chosen in the Cluster Master's shared (published) folders,
  // in a single-pane browser in the look of the Files tab. An admin can still pick any folder
  // on the Cluster Master ("Another folder…"); the server then publishes it as "File Drop".
  async function pickSaveDir(cfg, then) {
    let fr;
    try { fr = await api("/api/fs/roots"); } catch (e) { toast(e.message, 6000); return; }
    if (S.view !== "drop") return; // left File Drop while it was loading
    const mid = cfg.masterNodeId || fr.self || S.node;
    const node = (fr.nodes || []).find(n => n.id === mid);
    const devName = (node && node.name) || nodeName(mid);
    const folders = (node && node.folders) || [];
    const home = "n/" + mid;
    let loc = cfg.saveLoc && cfg.saveLoc.startsWith(home + "/") ? cfg.saveLoc : (folders.length ? home + "/" + folders[0] : home);
    let ents = [], hist = [], fwd = [], filter = "", loading = false, err = "", gen = 0;
    const isRoot = l => l.split("/").length >= 3;
    const picked = () => isRoot(loc) ? loc : "";
    const r = await dialog({
      title: cfg.saveDirChosen ? "Choose the Receive save folder" : "Choose where File Drop saves files",
      ok: "Save Here",
      wide: true,
      extra: `<button type="button" class="btn ghost" id="dpOther" title="Any folder on ${esc(devName)}: it is published as a shared folder named File Drop">Another folder…</button>`,
      body: `<p class="small muted" style="margin:0 0 8px">Files people send you are saved in a folder of their own inside this folder. It has to be in one of ${esc(devName)}'s shared folders, so you can open what arrives in Files.${folders.length ? "" : " No folder is published on it yet: use <b>Another folder…</b> and it is published for you."}</p>
        <div class="xw wtpick-xw" id="dpxw" style="--z:64px">
          <div class="xtop">
            <button type="button" class="xb" data-dp="back" title="Back" aria-label="Back">${svg("back", 16)}</button>
            <button type="button" class="xb" data-dp="fwd" title="Forward" aria-label="Forward">${svg("fwd", 16)}</button>
            <button type="button" class="xb" data-dp="up" title="Up" aria-label="Up">${svg("upw", 16)}</button>
            <label class="xsearch">${svg("search", 14)}<input type="search" id="dpq" placeholder="Filter this folder…" aria-label="Filter folder"></label>
            <button type="button" class="xb" data-dp="mk" title="New folder in here" aria-label="New folder">${svg("folderplus", 16)}</button>
            <button type="button" class="xb" data-dp="refresh" title="Refresh" aria-label="Refresh">${svg("refresh", 16)}</button>
          </div>
          <div class="row nowrap hide" id="dpmk" style="gap:6px;padding:6px 10px;border-bottom:1px solid var(--xline)">
            <input type="text" id="dpmkname" maxlength="120" placeholder="New folder name" autocomplete="off" style="flex:1">
            <button type="button" class="btn sm pri" data-dp="mkok">Create</button><button type="button" class="btn sm" data-dp="mkno">Cancel</button>
          </div>
          <div class="xmid">
            <nav class="xside" id="dpside" aria-label="Shared folders"></nav>
            <div class="xpanes"><section class="xpane act">
              <div class="xph"><div class="xcrumbs" id="dpcr"></div></div>
              <div class="xbody" id="dpbody" tabindex="0"></div>
            </section></div>
          </div>
          <div class="xstat" id="dpstat"></div>
        </div>`,
      init: d => {
        d.classList.add("wtpick-dlg");
        const xw = d.querySelector("#dpxw"), side = d.querySelector("#dpside"), cr = d.querySelector("#dpcr"), body = d.querySelector("#dpbody"), stat = d.querySelector("#dpstat"), q = d.querySelector("#dpq");
        const vis = () => ents.filter(e => !filter || e.name.toLowerCase().includes(filter.toLowerCase()));
        const draw = () => {
          const it = (l, ic, lbl) => `<button type="button" class="xsi${loc === l || loc.startsWith(l + "/") ? " on" : ""}" data-dpgo="${esc(l)}" title="${esc(lbl)}">${ic}<span class="ell">${esc(lbl)}</span></button>`;
          side.innerHTML = `<div class="xsh">${esc(devName)}</div>` + folders.map(f => it(home + "/" + f, `<span class="xsic">${xfFolder(16, isSysRoot(node, f) ? "#8a93a0" : "#4a9eef")}</span>`, f)).join("");
          const p = loc.split("/"), c = [[home, devName]];
          let a = home;
          p.slice(2).forEach(x => { a += "/" + x; c.push([a, x]); });
          cr.innerHTML = c.map(([l, t], k) => `${k ? `<span class="xcs">${svg("fwd", 12)}</span>` : ""}<button type="button" class="xcrumb" data-dpgo="${esc(l)}">${k ? "" : svg(devIcon(nodeById(mid) || { os: "" }), 14)}${esc(t)}</button>`).join("");
          const pk = picked();
          stat.innerHTML = `<span>${vis().length} folder${vis().length === 1 ? "" : "s"}</span><span class="xsep"></span><span class="ell">${pk ? `Saves in: <b>${esc(locNice(pk))}</b>` : "Open a shared folder"}</span>`;
          d.querySelector("#dok").disabled = !pk;
          d.querySelector("[data-dp=mk]").disabled = !pk;
          if (loading) { body.innerHTML = '<p class="empty">Loading…</p>'; return; }
          if (err) { body.innerHTML = `<p class="empty">${esc(err)}</p>`; return; }
          const items = vis();
          if (!items.length) { body.innerHTML = `<p class="empty">${ents.length ? "Nothing matches the filter" : isRoot(loc) ? "No folders in here. Files are saved right here, or make a new folder." : "No shared folders on " + esc(devName) + "."}</p>`; return; }
          body.innerHTML = items.map(e => `<div class="xtile xt" data-dpit="${esc(e.loc)}" title="${esc(e.name)}"><span class="xic" style="height:64px">${xfFolder(64, e.share ? (e.sys ? "#8a93a0" : "#4a9eef") : undefined)}</span><span class="xnm">${esc(e.name)}</span></div>`).join("");
        };
        const loadDir = async () => {
          const my = ++gen, myLoc = loc;
          err = "";
          if (!isRoot(myLoc)) {
            loading = false;
            ents = folders.map(f => ({ name: f, loc: home + "/" + f, share: 1, sys: isSysRoot(node, f) }));
            draw();
            return;
          }
          loading = true; ents = []; draw();
          try {
            const res = await api("/api/fs/list?loc=" + encodeURIComponent(myLoc));
            if (my !== gen) return;
            ents = (res.entries || []).filter(x => x.dir).filter(sysFilter(locNas(myLoc)))
              .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: "base" }))
              .map(x => ({ name: x.name, loc: joinLoc(myLoc, x.name) }));
          } catch (x) { if (my !== gen) return; err = x.message || "Could not open the folder"; ents = []; }
          loading = false;
          draw();
        };
        const goLoc = (next, noHist) => {
          if (next !== loc && !noHist) { hist.push(loc); fwd = []; }
          loc = next; filter = ""; q.value = ""; loadDir();
        };
        xw.addEventListener("click", async e => {
          const b = e.target.closest("[data-dp]");
          if (b && !b.disabled) {
            e.preventDefault();
            const k = b.dataset.dp;
            if (k === "back") { if (hist.length) { fwd.push(loc); goLoc(hist.pop(), true); } }
            else if (k === "fwd") { if (fwd.length) { hist.push(loc); goLoc(fwd.pop(), true); } }
            else if (k === "up") { const p = loc.split("/"); if (p.length > 2) goLoc(p.slice(0, -1).join("/")); }
            else if (k === "refresh") loadDir();
            else if (k === "mk") { d.querySelector("#dpmk").classList.remove("hide"); d.querySelector("#dpmkname").focus(); }
            else if (k === "mkno") d.querySelector("#dpmk").classList.add("hide");
            else if (k === "mkok") {
              const name = d.querySelector("#dpmkname").value.trim();
              if (!name) return;
              try {
                await api("/api/fs/op", "POST", { op: "mkdir", loc, name });
                d.querySelector("#dpmk").classList.add("hide");
                d.querySelector("#dpmkname").value = "";
                goLoc(joinLoc(loc, name));
              } catch (x) { toast(x.message, 6000); }
            }
            return;
          }
          const g = e.target.closest("[data-dpgo]");
          if (g) { e.preventDefault(); goLoc(g.dataset.dpgo); return; }
          const t = e.target.closest("[data-dpit]");
          if (t) { e.preventDefault(); body.querySelectorAll(".xt.sel").forEach(x => x.classList.remove("sel")); t.classList.add("sel"); }
        });
        xw.addEventListener("dblclick", e => {
          const t = e.target.closest("[data-dpit]");
          if (t) { e.preventDefault(); goLoc(t.dataset.dpit); }
        });
        d.querySelector("#dpmkname").addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); xw.querySelector("[data-dp=mkok]").click(); } });
        q.addEventListener("input", () => { filter = q.value; draw(); });
        d.querySelector("#dpOther").onclick = e => { e.preventDefault(); d.close(); pickSaveDirAbs(cfg, then); };
        loadDir();
      },
      onOk: () => {
        const pk = picked();
        if (!pk) { toast("Open a shared folder first"); return false; }
        return { loc: pk };
      }
    });
    if (r && r.loc) await saveSaveLoc(r.loc, then);
  }

  // any folder on the Cluster Master (the server publishes it as "File Drop")
  function pickSaveDirAbs(cfg, then) {
    // folderPick fills in .value and fires change: saving happens then
    const inp = {
      value: cfg.saveDirChosen ? (cfg.saveDir || "") : "",
      dispatchEvent(ev) {
        if (ev.type !== "change" || !this.value) return;
        api("/api/drop/config", "POST", { saveDir: this.value }).then(async r => {
          toast(r && r.published ? "Save location updated and published as a shared folder" : "Save location updated");
          await load();
          if (then && state && state.config && state.config.saveDirChosen) then(state.config);
        }).catch(e => toast(e.message, 6000));
      }
    };
    folderPick(inp, {
      abs: 1,
      node: cfg.masterNodeId || S.node,
      title: cfg.saveDirChosen ? "Choose a folder" : "Choose where File Drop saves files",
      intro: cfg.saveDirChosen ? "" : "Pick the folder on the Cluster Master where files people send you are saved. You can make a new one here, and change it later."
    });
  }

  function needFolder(cfg, fn) {
    if (cfg.saveDirChosen) return fn();
    if (!cfg.canEdit) { toast("An admin has to choose File Drop's save folder first", 6000); return; }
    pickSaveDir(cfg, c => fn(c));
  }

  async function loadState() {
    try {
      state = await api("/api/drop/admin");
      DROP.tunnels = state.tunnels || [];
      if (S.view === "drop") render();
    } catch (e) {
      if (S.view === "drop") {
        V.innerHTML = `${head("File Drop", "Files & Backups / File Drop")}<div class="banner crit">${esc(e.message)}</div>`;
      }
    }
  }

  let asked = false;
  async function load() {
    await loadState();
    const cfg = state && state.config;
    if (cfg && !asked && S.view === "drop" && !cfg.saveDirChosen && cfg.canEdit) { asked = true; pickSaveDir(cfg); }
    if (detailId && S.view === "drop") {
      const j = findJob(detailId), b = document.getElementById("dropJobBody");
      if (j && b) b.innerHTML = jobDetailBody(j);
    }
  }
  render();
  every(3000, load);
  every(1000, () => tickCountdowns(V));
};
