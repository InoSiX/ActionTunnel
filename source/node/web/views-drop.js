"use strict";
// ---------- Guest Uploads (Files & Backups > Guest Uploads) ----------
// Matches the Guest File Drop feature: Cluster Master save location, port & reverse proxy
// settings, link generation, Incomplete Jobs (with Generate Link Again), and Completed Jobs.

VIEWS.drop = function (V) {
  let state = null;
  const expanded = new Set();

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

  function showLinkDialog(res, titleText) {
    const url = res.url || "";
    const d = document.createElement("dialog");
    d.innerHTML = `
      <div class="dh"><h3>${esc(titleText)}</h3><button class="btn icon ghost" data-x aria-label="Close">${svg("x")}</button></div>
      <div class="db col" style="gap:10px">
        ${res.warn ? `<div class="banner warn small">${svg("warn", 16)}<span>${esc(res.warn)}</span></div>` : ""}
        <p class="small muted">Send this link to the external user. It remains valid until ${esc(when(res.expiresAt))}.</p>
        <div class="row nowrap" style="gap:6px">
          <input type="text" readonly value="${esc(url || ("Token: " + res.token))}" id="dropLinkOut">
          <button type="button" class="btn pri sm" id="dropCopyBtn">${svg("copy", 14)} Copy</button>
        </div>
      </div>
      <div class="df"><button class="btn" data-x>Done</button></div>`;
    document.body.appendChild(d);
    d.querySelectorAll("[data-x]").forEach(b => b.onclick = () => { d.close(); d.remove(); });
    const cp = d.querySelector("#dropCopyBtn");
    if (cp) cp.onclick = async () => {
      const val = d.querySelector("#dropLinkOut").value;
      try { await navigator.clipboard.writeText(val); toast("Link copied to clipboard"); }
      catch (_) { d.querySelector("#dropLinkOut").select(); document.execCommand("copy"); toast("Link copied"); }
    };
    d.showModal();
  }

  function render() {
    if (!state) {
      V.innerHTML = `${head("Guest Uploads", "Files & Backups / Guest Uploads")}<div class="card"><p class="muted">Loading guest upload jobs…</p></div>`;
      return;
    }
    const cfg = state.config || {};
    const inc = state.incomplete || [];
    const comp = state.completed || [];

    V.innerHTML = `
      ${head("Guest Uploads", "Files & Backups / Guest Uploads")}
      <div class="card" style="padding:16px">
        <div class="row" style="justify-content:space-between;align-items:center;gap:14px;flex-wrap:wrap">
          <div class="col" style="gap:4px;min-width:220px">
            <span class="xs muted">Save Location (Cluster Master)</span>
            <div class="row" style="gap:8px;flex-wrap:wrap">
              <code class="mono small" style="padding:5px 9px;background:var(--bg);border:1px solid var(--line);border-radius:7px">${esc(cfg.saveDir || "")}</code>
              ${cfg.canEdit ? `<button class="btn sm" id="dropPickDir">${svg("folder", 14)} Change Folder</button>` : ""}
            </div>
          </div>
          <div class="col" style="gap:4px">
            <span class="xs muted">Endpoint</span>
            <div class="row" style="gap:8px">
              <span class="small">${svg("link", 14)} Port <b>${esc(cfg.port || 47116)}</b> · Reverse Proxy: <b>/${esc(cfg.proxyName || "drop")}</b></span>
              ${cfg.canEdit ? `<button class="btn sm ghost" id="dropEditNet" title="Configure port and proxy name">${svg("edit", 14)}</button>` : ""}
            </div>
          </div>
          <button class="btn pri" id="dropNewLink">${svg("plus", 16)} Create Upload Link</button>
        </div>
      </div>

      <div class="row" style="gap:8px;margin:18px 0 10px">
        <h3 style="margin:0">Incomplete Jobs</h3>
        <span class="pill">${inc.length}</span>
      </div>
      <div class="col" style="gap:10px">
        ${inc.length ? inc.map(j => jobCardHTML(j, false)).join("") : `<div class="card"><p class="small muted" style="margin:0">No incomplete guest upload jobs.</p></div>`}
      </div>

      <div class="row" style="gap:8px;margin:22px 0 10px">
        <h3 style="margin:0">Completed Jobs</h3>
        <span class="pill">${comp.length}</span>
      </div>
      <div class="col" style="gap:10px">
        ${comp.length ? comp.map(j => jobCardHTML(j, true)).join("") : `<div class="card"><p class="small muted" style="margin:0">No completed guest upload jobs yet.</p></div>`}
      </div>
    `;

    const newBtn = V.querySelector("#dropNewLink");
    if (newBtn) newBtn.onclick = async () => {
      await dialog({
        title: "Create Guest Upload Link",
        ok: "Create Link",
        body: `<p class="small muted">Create a shareable link for someone without Action Tunnel access to upload files to the Cluster Master.</p>`,
        fields: [
          { key: "label", label: "Link label (optional)", placeholder: "e.g. Client Video Assets", wide: true },
          { key: "hours", label: "Expires after (hours)", type: "number", value: 72, min: 1, max: 720 }
        ],
        onOk: async v => {
          const res = await api("/api/drop/link", "POST", { label: v.label || "", hours: +v.hours || 72 });
          await load();
          showLinkDialog(res, "Guest Upload Link Created");
        }
      });
    };

    const pickBtn = V.querySelector("#dropPickDir");
    if (pickBtn) pickBtn.onclick = () => {
      const dummy = { value: cfg.saveDir || "" };
      const origSet = Object.getOwnPropertyDescriptor(Object.prototype, "value");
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
        title: "Guest Drop Network Settings",
        ok: "Save",
        fields: [
          { key: "port", label: "Dedicated Port", type: "number", value: cfg.port || 47116, min: 1024, max: 65535 },
          { key: "proxyName", label: "Default Reverse Proxy Name", value: cfg.proxyName || "drop", placeholder: "drop" }
        ],
        onOk: async v => {
          await api("/api/drop/config", "POST", { port: +v.port, proxyName: v.proxyName });
          toast("Guest Drop settings saved");
          await load();
        }
      });
    };

    V.querySelectorAll("[data-drop-files]").forEach(b => b.onclick = () => {
      const id = b.dataset.dropFiles;
      if (expanded.has(id)) expanded.delete(id); else expanded.add(id);
      render();
    });

    V.querySelectorAll("[data-drop-regen]").forEach(b => b.onclick = async () => {
      const id = b.dataset.dropRegen;
      try {
        const res = await api("/api/drop/regen", "POST", { jobId: id, hours: 72 });
        await load();
        showLinkDialog(res, "New Link Generated for Incomplete Job");
      } catch (e) { toast(e.message); }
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
        V.innerHTML = `${head("Guest Uploads", "Files & Backups / Guest Uploads")}<div class="banner crit">${esc(e.message)}</div>`;
      }
    }
  }

  render();
  every(3000, load);
};
