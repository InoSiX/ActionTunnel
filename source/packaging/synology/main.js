// Action Tunnel as a DSM application (0.7.1): a DSM window of its own, with the Action Tunnel
// screens inside it (through index.cgi, which relays to the agent on this NAS), and a button
// in the window's title bar that opens the agent's full web interface in a browser tab.
Ext.namespace("SYNO.SDS.ActionTunnel");

Ext.define("SYNO.SDS._ThirdParty.App.ActionTunnel", {
    extend: "SYNO.SDS.AppInstance",
    appWindowName: "SYNO.SDS.ActionTunnel.MainWindow",
    constructor: function() {
        this.callParent(arguments);
    }
});

SYNO.SDS.ActionTunnel.BASE = "/webman/3rdparty/ActionTunnel/index.cgi";

Ext.define("SYNO.SDS.ActionTunnel.MainWindow", {
    extend: "SYNO.SDS.AppWindow",

    constructor: function(a) {
        this.appInstance = a.appInstance;
        SYNO.SDS.ActionTunnel.MainWindow.superclass.constructor.call(this, Ext.apply({
            layout: "fit",
            resizable: true,
            cls: "syno-app-win actiontunnel-win",
            maximizable: true,
            minimizable: true,
            showHelp: false,
            width: 1180,
            height: 780,
            minWidth: 720,
            minHeight: 480,
            html: '<iframe class="actiontunnel-frame" src="' + SYNO.SDS.ActionTunnel.BASE + '" style="width:100%;height:100%;border:0;display:block" allow="clipboard-read; clipboard-write; microphone; fullscreen" allowfullscreen></iframe>',
            listeners: { afterrender: { fn: this.onAfterRender, scope: this } }
        }, a));
    },

    // the agent's own web interface: https://<this NAS>:<its port>/ (port.txt, through the relay)
    openFull: function() {
        var w = window.open("about:blank", "_blank");
        Ext.Ajax.request({
            url: SYNO.SDS.ActionTunnel.BASE,
            method: "GET",
            params: { p: "/api/status" },
            success: function(r) {
                var port = 47110;
                try { var s = Ext.decode(r.responseText); if (s && s.port) { port = s.port; } } catch (e) {}
                var u = "https://" + window.location.hostname + ":" + port + "/";
                if (w) { w.location.href = u; } else { window.open(u, "_blank"); }
            },
            failure: function() {
                var u = "https://" + window.location.hostname + ":47110/";
                if (w) { w.location.href = u; } else { window.open(u, "_blank"); }
            }
        });
    },

    onAfterRender: function() {
        var me = this;
        // the button in the title bar, before DSM's own minimise, maximise and close buttons
        try {
            var head = me.header ? me.header.dom : (me.el && me.el.dom.querySelector(".x-window-header"));
            if (head) {
                var b = document.createElement("div");
                b.className = "actiontunnel-full";
                b.title = (typeof _TT === "function" ? _TT("SYNO.SDS._ThirdParty.App.ActionTunnel", "app", "open_full") : "") || "Open the full web interface in a browser tab";
                b.setAttribute("role", "button");
                b.setAttribute("tabindex", "0");
                b.innerHTML = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M14 4h6v6M20 4l-8 8"/><path d="M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/></svg><span>Web interface</span>';
                b.style.cssText = "position:absolute;top:50%;transform:translateY(-50%);right:160px;z-index:10;display:flex;align-items:center;gap:5px;padding:3px 9px;border-radius:6px;font-size:12px;cursor:pointer;color:inherit;background:rgba(127,127,127,.14);user-select:none;white-space:nowrap";
                if (getComputedStyle(head).position === "static") { head.style.position = "relative"; }
                b.onmousedown = function(e) { e.stopPropagation(); };
                b.onclick = function(e) { e.stopPropagation(); me.openFull(); };
                b.onkeydown = function(e) { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); me.openFull(); } };
                head.appendChild(b);
                // 0.8.9: sit just left of DSM's own window buttons (minimise, maximise, close),
                // wherever DSM nests them. Before, only buttons placed directly in the header were
                // measured; DSM 7 nests them, so the button stayed at a fixed 120px and covered them.
                var place = function() {
                    var hr = head.getBoundingClientRect();
                    if (!hr.width) { return; }
                    var left = hr.right;
                    var all = head.querySelectorAll(".x-tool, [class*='x-tool-'], [class*='window-tool'], [class*='-tbar-btn'], button, [role='button']");
                    for (var i = 0; i < all.length; i++) {
                        var t = all[i];
                        if (t === b || b.contains(t) || t.contains(b)) { continue; }
                        var r = t.getBoundingClientRect();
                        // only DSM's controls at the right end of the header
                        if (r.width > 0 && r.height > 0 && r.left > hr.left + hr.width / 2 && r.left < left) { left = r.left; }
                    }
                    var right = left < hr.right ? hr.right - left + 8 : 160;
                    b.style.right = right + "px";
                    // too narrow to fit next to the title: show the icon only
                    var lbl = b.querySelector("span");
                    if (lbl) { lbl.style.display = hr.width - right < 380 ? "none" : ""; }
                };
                place();
                setTimeout(place, 0);
                setTimeout(place, 400);
                setTimeout(place, 1500);
                me.on("resize", place);
                me.on("maximize", function() { setTimeout(place, 50); });
                me.on("restore", function() { setTimeout(place, 50); });
                me.on("show", function() { setTimeout(place, 50); });
                if (window.ResizeObserver) {
                    me._resizeObserver = new ResizeObserver(place);
                    me._resizeObserver.observe(head);
                    me.on("destroy", function() {
                        if (me._resizeObserver) {
                            me._resizeObserver.disconnect();
                            me._resizeObserver = null;
                        }
                    });
                }
            }
        } catch (e) {}
        // DSM's desktop keeps the right-click menu for itself: not over Action Tunnel
        Ext.fly(me.body.dom).on("contextmenu", function(ev) { ev.stopPropagation(); });
    }
});
