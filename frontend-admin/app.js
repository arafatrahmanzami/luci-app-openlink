(() => {
  "use strict";

  const root = document.getElementById("app");
  const requestedInitialPage = new URLSearchParams(window.location.search).get("page") === "payments"
    ? "payments" : "dashboard";
  const state = {
    authenticated: false,
    mustChangePassword: false,
    page: "dashboard",
    brand: "OpenLink",
    theme: "default",
    stats: null,
    system: null,
    notifications: null,
    notificationUnreadCount: 0,
    identityReviews: null,
    identityReviewPopupDismissed: false,
    identityReviewTimer: null,
    identityReviewPolling: false,
    telegram: null,
    reports: null,
    trafficSamples: [],
    trafficTimer: null,
    trafficRequestInFlight: false,
    trafficCounterReset: false,
    sessionTrafficRates: {},
    sessionTrafficTimer: null,
    sessionTrafficRequestInFlight: false,
    sessionTrafficReset: false,
    vouchers: [],
    sessions: null,
    devices: null,
    editingDevice: null,
    allowlist: null,
    editingAllowlist: null,
    blocked: null,
    editingBlocked: null,
    audit: [],
    providerHistory: [],
    paymentPlans: [],
    paymentOrders: [],
    manualPaymentRequests: [],
    manualPaymentArchive: { requests: [], total: 0, redacted: 0 },
    manualPaymentArchiveVisible: false,
    providerCapabilities: null,
    providerStatus: null,
    brokerStatus: null,
    settings: {},
    editingVoucher: null,
    busy: false,
    hotspotToolTab: "summary"
  };

  const navigation = [
    { group: "Overview" },
    { id: "dashboard", label: "Dashboard", icon: "▦" },
    { id: "vouchers", label: "Vouchers", icon: "▤" },
    { id: "devices", label: "Connected devices", icon: "▧" },
    { id: "sessions", label: "Live sessions", icon: "◉" },
    { id: "allowlist", label: "MAC allowlist", icon: "⌘" },
    { id: "blocked", label: "Blocked devices", icon: "⊘" },
    { id: "system", label: "Router profile", icon: "▣" },
    { id: "notifications", label: "Notifications", icon: "♢" },
    { id: "identity-review", label: "Identity review", icon: "◎" },
    { id: "telegram", label: "Telegram", icon: "◌" },
    { group: "Operations" },
    { id: "hotspot-tools", label: "Hotspot Tools", icon: "▣" },
    { id: "data", label: "Data & reports", icon: "▥" },
    { id: "payments", label: "Payments", icon: "৳" },
    { id: "audit", label: "Voucher audit", icon: "⌁" },
    { id: "provider-pass", label: "Provider Pass", icon: "✦" },
    { group: "Administration" },
    { id: "settings", label: "Settings", icon: "⚙" }
  ];

  const titles = {
    dashboard: ["Overview", "Your hotspot at a glance"],
    vouchers: ["Voucher management", "Create, edit and review access vouchers"],
    devices: ["Connected devices", "Saved device labels joined with a fresh OpenNDS snapshot"],
    sessions: ["Live sessions", "A request-scoped snapshot from OpenNDS"],
    allowlist: ["Device allowlist", "Optional persistent OpenNDS pre-emptive access"],
    blocked: ["Blocked devices", "Persistent guest-bridge-port deny policy"],
    system: ["Router profile & traffic", "Router-local identity and OpenNDS gateway interface counters"],
    notifications: ["Notifications", "A bounded local event feed, separate from permanent audit history"],
    "identity-review": ["Device identity review", "Manual inspection of unresolved or conflicting identity signals"],
    telegram: ["Telegram remote status", "Optional outbound, read-only administrator commands"],
    data: ["Data & reports", "Voucher lifetime counters and settled recurring quota usage"],
    "hotspot-tools": ["Hotspot Tools", "Seven connected views backed by the existing OpenLink services"],
    payments: ["Payment operations", "Read-only view of provider-backed payment records"],
    audit: ["Voucher audit", "History, integrity verification and protected export"],
    "provider-pass": ["Provider Pass", "Claim history and ledger integrity"],
    settings: ["Settings", "Branding and administrator account"]
  };

  const esc = value => String(value == null ? "" : value).replace(/[&<>"']/g, ch => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"
  })[ch]);

  const number = value => Number.isFinite(Number(value)) ? Number(value) : 0;
  const money = value => "BDT " + number(value).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  const moneyMinor = value => money(number(value) / 100);
  const dateTime = value => {
    if (!value) return "—";
    const d = new Date(value);
    return Number.isNaN(d.getTime()) ? "—" : d.toLocaleString();
  };
  const duration = seconds => {
    const n = Math.max(0, number(seconds));
    const days = Math.floor(n / 86400);
    const hours = Math.floor((n % 86400) / 3600);
    const mins = Math.floor((n % 3600) / 60);
    if (days) return days + "d " + hours + "h";
    if (hours) return hours + "h " + mins + "m";
    if (mins) return mins + "m";
    return n + "s";
  };
  const bytes = value => {
    let n = Math.max(0, number(value));
    const units = ["B", "KB", "MB", "GB", "TB"];
    let i = 0;
    while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
    return n.toFixed(i === 0 ? 0 : 1) + " " + units[i];
  };
  const statusPill = value => {
    const s = String(value || "unknown").toLowerCase();
    let cls = "pill";
    if (["verified", "authenticated", "refunded", "success", "claimed"].includes(s)) cls += " ok";
    else if (["pending", "processing", "preauthenticated", "initiating", "unknown"].includes(s)) cls += " warn";
    else if (["failed", "rejected", "expired", "authblocked", "corrupt", "cancelled"].includes(s)) cls += " bad";
    else cls += " info";
    return '<span class="' + cls + '">' + esc(value || "unknown") + "</span>";
  };
  const button = (label, action, kind, extra) =>
    '<button class="btn ' + esc(kind || "") + '" type="button" data-action="' + esc(action) + '" ' + (extra || "") + ">" + label + "</button>";
  const notice = (message, kind) => '<div class="notice ' + esc(kind || "") + '">' + esc(message) + "</div>";

  async function api(path, options) {
    const opts = Object.assign({ method: "GET", credentials: "same-origin", cache: "no-store", headers: {} }, options || {});
    if (opts.body && typeof opts.body !== "string") {
      opts.body = JSON.stringify(opts.body);
      opts.headers["Content-Type"] = "application/json";
    } else if (opts.body) {
      opts.headers["Content-Type"] = "application/json";
    }
    const response = await fetch(path, opts);
    const text = await response.text();
    let data = null;
    if (text) {
      try { data = JSON.parse(text); }
      catch (_) { data = { error: text.slice(0, 240) }; }
    }
    if (!response.ok) {
      const error = new Error(data && data.error ? data.error : ("Request failed (" + response.status + ")"));
      error.status = response.status;
      error.code = data && data.code;
      if (response.status === 401) {
        state.authenticated = false;
        renderLogin();
      } else if (response.status === 403 && error.code === "password_change_required") {
        state.mustChangePassword = true;
        state.page = "settings";
        render();
      }
      throw error;
    }
    return data;
  }

  async function download(path, filename) {
    const response = await fetch(path, { credentials: "same-origin", cache: "no-store" });
    if (!response.ok) {
      let msg = "Export failed";
      try { msg = (await response.json()).error || msg; } catch (_) {}
      throw new Error(msg);
    }
    const blob = await response.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  }

  function showToast(message, kind) {
    let el = document.querySelector(".toast");
    if (!el) {
      el = document.createElement("div");
      el.className = "toast";
      document.body.appendChild(el);
    }
    el.className = "toast " + (kind || "");
    el.textContent = message;
    window.clearTimeout(showToast.timer);
    showToast.timer = window.setTimeout(() => el.remove(), 3600);
  }

  function renderLogin(message) {
    stopIdentityReviewPolling();
    state.authenticated = false;
    root.innerHTML =
      '<main class="login-page"><section class="login-card">' +
        '<div class="brand-mark">O</div>' +
        '<h1>OpenLink Admin</h1>' +
        '<p>Secure administration for your hotspot zone.</p>' +
        (message ? notice(message, "error") : "") +
        '<form data-form="login">' +
          '<div class="field"><label for="admin-password">Administrator password</label>' +
          '<input id="admin-password" name="password" type="password" autocomplete="current-password" required autofocus></div>' +
          '<div class="form-actions"><button class="btn primary" type="submit">Sign in securely</button></div>' +
        '</form>' +
        '<div class="login-foot">Management access is restricted by the router’s administrator network policy.</div>' +
      '</section></main>';
  }

  function pageIntro(title, description, actions) {
    return '<div class="page-intro"><div><div class="topbar-kicker">' + esc(state.brand) + " / Admin</div><h2>" +
      esc(title) + "</h2><p>" + esc(description) + '</p></div><div class="page-actions">' + (actions || "") + "</div></div>";
  }

  function renderShell(content) {
    const title = titles[state.page] || titles.dashboard;
    const nav = navigation.map(item => {
      if (item.group) return '<div class="nav-group">' + esc(item.group) + "</div>";
      return '<button class="nav-item ' + (state.page === item.id ? "active" : "") +
        '" type="button" data-nav="' + esc(item.id) + '"><span class="nav-icon">' + esc(item.icon) +
        "</span><span>" + esc(item.label) + "</span>" +
        (item.id === "identity-review" && number(state.identityReviews && state.identityReviews.pending_count) ?
          '<span class="nav-count">' + esc(number(state.identityReviews.pending_count)) + "</span>" : "") +
        "</button>";
    }).join("");
    root.innerHTML =
      '<div class="app-shell">' +
        '<aside class="sidebar" id="sidebar">' +
          '<div class="brand-row"><div class="brand-mark">O</div><div><div class="brand-name">OpenLink</div><div class="brand-sub">Access console</div></div></div>' +
          '<nav class="nav-list">' + nav + "</nav>" +
          '<div class="sidebar-bottom"><div class="sidebar-note"><strong>OpenNDS powered</strong><br>Live client data is requested when you open or refresh Sessions. No admin polling service is started.</div></div>' +
        "</aside>" +
        '<div class="mobile-scrim" id="mobile-scrim"></div>' +
        '<section class="main-area">' +
          '<header class="topbar"><div class="topbar-left">' +
            '<button class="btn icon-btn mobile-menu" type="button" data-action="menu" aria-label="Open navigation">☰</button>' +
            '<div><div class="topbar-kicker">OpenLink console</div><h1>' + esc(title[0]) + "</h1></div>" +
          '</div><div class="top-actions">' +
            '<button class="btn icon-btn" type="button" data-action="toggle-theme" aria-label="Toggle theme">◐</button>' +
            '<button class="btn soft" type="button" data-action="logout">Sign out</button>' +
          "</div></header>" +
          '<main class="content">' + (state.mustChangePassword ? notice("A password change is required before other administrator functions can be used.", "warn") : "") + content + "</main>" +
        "</section>" +
      "</div>" + renderIdentityReviewPopup();
  }

  function renderLoading(title) {
    renderShell(pageIntro(title || "Loading", "Fetching a fresh server-side snapshot…") + '<div class="card loading-row">Loading…</div>');
  }


  async function loadHotspotToolTab(tab) {
    const allowed = ["summary", "requests", "users", "vouchers", "blocked", "data", "settings"];
    if (!allowed.includes(tab)) throw new Error("Unknown Hotspot Tools tab.");
    state.hotspotToolTab = tab;
    if (tab === "summary") {
      const items = await Promise.all([api("/admin/stats"), api("/admin/system")]);
      state.stats = items[0];
      state.system = items[1];
    } else if (tab === "requests") {
      const items = await Promise.all([
        api("/admin/payments/plans"),
        api("/admin/payments/orders"),
        api("/admin/payments/providers"),
        api("/admin/payments/provider-config"),
        api("/admin/payments/broker-config"),
        api("/admin/payments/manual-requests"),
        api("/admin/payments/manual-requests?view=archive")
      ]);
      state.paymentPlans = Array.isArray(items[0]) ? items[0] : [];
      state.paymentOrders = Array.isArray(items[1]) ? items[1] : [];
      state.providerCapabilities = items[2];
      state.providerStatus = items[3];
      state.brokerStatus = items[4];
      state.manualPaymentRequests = Array.isArray(items[5]) ? items[5] : [];
      state.manualPaymentArchive = items[6] && Array.isArray(items[6].requests) ? items[6] : { requests: [], total: 0, redacted: 0 };
    } else if (tab === "users") {
      state.sessions = await api("/admin/sessions");
    } else if (tab === "vouchers") {
      state.vouchers = await api("/admin/vouchers");
    } else if (tab === "blocked") {
      state.blocked = await api("/admin/blocked");
    } else if (tab === "data") {
      state.reports = await api("/admin/reports");
    } else if (tab === "settings") {
      state.settings = await api("/admin/settings");
      state.brand = state.settings.brand_name || "OpenLink";
      state.theme = state.settings.active_theme || "default";
    }
  }

  async function loadPage(page) {
    stopTrafficSampling();
    stopSessionTrafficSampling();
    state.page = page;
    if (page === "identity-review") state.identityReviewPopupDismissed = true;
    state.editingVoucher = null;
    state.editingDevice = null;
    state.editingAllowlist = null;
    state.editingBlocked = null;
    renderLoading((titles[page] || titles.dashboard)[0]);
    try {
      // Read the review queue during page navigation; no polling daemon is used.
      state.identityReviews = await api("/admin/device-identity/reviews");
      if (page === "dashboard") {
        const items = await Promise.all([api("/admin/stats"), api("/admin/system")]);
        state.stats = items[0];
        state.system = items[1];
      } else if (page === "system") {
        state.system = await api("/admin/system");
      } else if (page === "notifications") {
        state.notifications = await api("/admin/notifications");
        state.notificationUnreadCount = number(state.notifications.unread_count);
      } else if (page === "identity-review") {
        // The shared page snapshot above already loaded the queue.
      } else if (page === "telegram") {
        state.telegram = await api("/admin/telegram/status");
      } else if (page === "data") {
        state.reports = await api("/admin/reports");
      } else if (page === "hotspot-tools") {
        await loadHotspotToolTab(state.hotspotToolTab || "summary");
      } else if (page === "vouchers") {
        state.vouchers = await api("/admin/vouchers");
      } else if (page === "sessions") {
        state.sessions = await api("/admin/sessions");
      } else if (page === "devices") {
        state.devices = await api("/admin/devices");
      } else if (page === "allowlist") {
        state.allowlist = await api("/admin/allowlist");
      } else if (page === "blocked") {
        state.blocked = await api("/admin/blocked");
      } else if (page === "payments") {
        const items = await Promise.all([
          api("/admin/payments/plans"),
          api("/admin/payments/orders"),
          api("/admin/payments/providers"),
          api("/admin/payments/provider-config"),
          api("/admin/payments/broker-config"),
          api("/admin/payments/manual-requests"),
          api("/admin/payments/manual-requests?view=archive")
        ]);
        state.paymentPlans = Array.isArray(items[0]) ? items[0] : [];
        state.paymentOrders = Array.isArray(items[1]) ? items[1] : [];
        state.providerCapabilities = items[2];
        state.providerStatus = items[3];
        state.brokerStatus = items[4];
        state.manualPaymentRequests = Array.isArray(items[5]) ? items[5] : [];
      } else if (page === "audit") {
        state.audit = await api("/admin/audit?limit=100");
      } else if (page === "provider-pass") {
        state.providerHistory = await api("/admin/provider-pass/history?limit=100");
      } else if (page === "settings") {
        state.settings = await api("/admin/settings");
        state.brand = state.settings.brand_name || "OpenLink";
        state.theme = state.settings.active_theme || "default";
      }
      render();
      startIdentityReviewPolling();
      if (page === "dashboard") startTrafficSampling();
      if (page === "sessions" || page === "devices" ||
          (page === "hotspot-tools" && state.hotspotToolTab === "users")) startSessionTrafficSampling();
    } catch (error) {
      if (error.status === 401 || error.code === "password_change_required") return;
      renderShell(pageIntro((titles[page] || titles.dashboard)[0], (titles[page] || titles.dashboard)[1]) +
        notice(error.message || "The requested data is currently unavailable.", "error") +
        '<div class="card"><button class="btn primary" data-action="refresh-page" type="button">Try again</button></div>');
    }
  }

  function metric(label, value, foot, icon, color) {
    return '<article class="card metric-card"><div><div class="metric-label">' + esc(label) +
      '</div><div class="metric-value">' + esc(value) + '</div><div class="metric-foot">' +
      esc(foot || "") + '</div></div><div class="metric-icon" style="background:' + esc(color || "var(--brand-soft)") + '">' +
      esc(icon || "•") + "</div></article>";
  }


  function stopTrafficSampling() {
    if (state.trafficTimer !== null) {
      window.clearInterval(state.trafficTimer);
      state.trafficTimer = null;
    }
  }

  function renderTrafficMonitor() {
    const traffic = state.system && state.system.traffic;
    const samples = state.trafficSamples || [];
    if (!traffic || !traffic.available) {
      return '<section class="card traffic-monitor" id="traffic-monitor"><div class="card-head"><div><h3>Gateway interface traffic</h3><p class="card-desc">On-demand snapshots while the dashboard is open.</p></div>' +
        statusPill("unavailable") + "</div>" +
        notice((traffic && traffic.reason) || "OpenNDS gateway interface counters are unavailable.", "warn") +
        '<p class="subtle">The traffic source is the configured OpenNDS gateway interface. No per-device usage is inferred.</p></section>';
    }
    const rates = samples.map(sample => Math.max(sample.rxMbps, sample.txMbps));
    const scale = Math.max(0.1, ...rates) * 1.15;
    const graph = samples.map(sample => {
      const rxHeight = Math.max(1, Math.min(100, sample.rxMbps / scale * 100));
      const txHeight = Math.max(1, Math.min(100, sample.txMbps / scale * 100));
      const label = new Date(sample.capturedAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
      return '<div class="traffic-sample" title="' + esc(label) + '">' +
        '<div class="traffic-bars"><span class="traffic-bar rx" style="height:' + rxHeight.toFixed(1) + '%"></span>' +
        '<span class="traffic-bar tx" style="height:' + txHeight.toFixed(1) + '%"></span></div>' +
        '<span class="traffic-time">' + esc(label.slice(-5)) + "</span></div>";
    }).join("");
    const latest = samples.length ? samples[samples.length - 1] : null;
    const resetNotice = state.trafficCounterReset ?
      notice("The interface counters decreased or the interface changed. The rate history was reset.", "warn") : "";
    return '<section class="card traffic-monitor" id="traffic-monitor"><div class="card-head"><div><h3>Gateway interface traffic</h3><p class="card-desc">Interface ' + esc(traffic.interface) + ' · 10-second sampling while this dashboard is open</p></div>' +
      statusPill("on-demand") + "</div>" + resetNotice +
      '<div class="grid two-col traffic-totals">' +
        '<div><div class="metric-label">RX total</div><div class="metric-value">' + esc(bytes(traffic.rx_bytes)) + '</div><div class="metric-foot">Received by interface</div></div>' +
        '<div><div class="metric-label">TX total</div><div class="metric-value">' + esc(bytes(traffic.tx_bytes)) + '</div><div class="metric-foot">Transmitted by interface</div></div>' +
      "</div>" +
      '<div class="traffic-current"><span><i class="traffic-dot rx-dot"></i> RX ' + esc(latest ? latest.rxMbps.toFixed(2) + " Mbps" : "—") + '</span>' +
      '<span><i class="traffic-dot tx-dot"></i> TX ' + esc(latest ? latest.txMbps.toFixed(2) + " Mbps" : "—") + "</span></div>" +
      '<div class="traffic-chart">' + (graph || '<div class="traffic-empty">Collecting the first interval…</div>') + "</div>" +
      '<p class="subtle">Scale 0–' + esc(scale.toFixed(2)) + ' Mbps · RX/TX are directions relative to the Linux interface, not labelled as client upload/download.</p>' +
      '<p class="subtle">Counters are kernel interface totals. They are not per-device usage and may reset if the interface is recreated or its counters reset. No router-side polling daemon is used.</p>' +
    "</section>";
  }

  async function sampleDashboardTraffic() {
    if (state.page !== "dashboard" || !state.authenticated || state.trafficRequestInFlight) return;
    state.trafficRequestInFlight = true;
    const previous = state.system;
    try {
      const current = await api("/admin/system");
      if (state.page !== "dashboard" || !state.authenticated) return;
      const before = previous && previous.traffic;
      const after = current && current.traffic;
      state.trafficCounterReset = false;
      if (!before || !before.available || !after || !after.available || before.interface !== after.interface) {
        if (state.trafficSamples.length) state.trafficCounterReset = true;
        state.trafficSamples = [];
      } else {
        const beforeTime = Date.parse(before.captured_at);
        const afterTime = Date.parse(after.captured_at);
        const elapsed = (afterTime - beforeTime) / 1000;
        if (elapsed > 0 && after.rx_bytes >= before.rx_bytes && after.tx_bytes >= before.tx_bytes) {
          const rxMbps = ((after.rx_bytes - before.rx_bytes) * 8) / elapsed / 1000000;
          const txMbps = ((after.tx_bytes - before.tx_bytes) * 8) / elapsed / 1000000;
          if (Number.isFinite(rxMbps) && Number.isFinite(txMbps)) {
            state.trafficSamples.push({ capturedAt: after.captured_at, rxMbps, txMbps });
            if (state.trafficSamples.length > 18) state.trafficSamples.shift();
          }
        } else {
          state.trafficSamples = [];
          state.trafficCounterReset = true;
        }
      }
      state.system = current;
      const monitor = document.getElementById("traffic-monitor");
      if (monitor && state.page === "dashboard") monitor.outerHTML = renderTrafficMonitor();
    } catch (error) {
      if (error.status === 401) {
        stopTrafficSampling();
        state.authenticated = false;
        renderLogin("Administrator session expired. Sign in again.");
      }
    } finally {
      state.trafficRequestInFlight = false;
    }
  }

  function startTrafficSampling() {
    stopTrafficSampling();
    if (state.page !== "dashboard" || !state.authenticated) return;
    state.trafficTimer = window.setInterval(sampleDashboardTraffic, 10000);
  }


  function stopSessionTrafficSampling() {
    if (state.sessionTrafficTimer !== null) {
      window.clearInterval(state.sessionTrafficTimer);
      state.sessionTrafficTimer = null;
    }
    state.sessionTrafficRates = {};
    state.sessionTrafficReset = false;
  }

  function activeSessionTrafficSource() {
    if (state.page === "sessions") return "sessions";
    if (state.page === "devices") return "devices";
    if (state.page === "hotspot-tools" && state.hotspotToolTab === "users") return "sessions";
    return "";
  }

  function sessionTrafficKey(client) {
    if (!client || !client.session_started_at || !client.mac || !client.ip) return "";
    const started = Date.parse(client.session_started_at);
    if (!Number.isFinite(started)) return "";
    return String(client.mac).toLowerCase() + "|" + client.ip + "|" + String(started);
  }

  function sessionTrafficClients(source, snapshot) {
    if (source === "sessions") return Array.isArray(snapshot.clients) ? snapshot.clients : [];
    return ((snapshot && Array.isArray(snapshot.devices)) ? snapshot.devices : [])
      .filter(device => device.online_state === "online");
  }

  function formatSessionKbps(value) {
    if (value == null || !Number.isFinite(Number(value))) return "—";
    const rate = Number(value);
    return rate >= 1000 ? (rate / 1000).toFixed(2) + " Mbit/s" : rate.toFixed(1) + " kbit/s";
  }

  function sessionUsageText(client) {
    if (!client || !client.session_usage_available) return "Session usage unavailable";
    return "↓ " + bytes(number(client.session_download_kb) * 1024) +
      " · ↑ " + bytes(number(client.session_upload_kb) * 1024);
  }

  function sessionAverageText(client) {
    if (!client || !client.session_usage_available) return "—";
    const down = client.session_download_average_kbps == null ? "—" : formatSessionKbps(client.session_download_average_kbps);
    const up = client.session_upload_average_kbps == null ? "—" : formatSessionKbps(client.session_upload_average_kbps);
    return "↓ " + down + " · ↑ " + up;
  }

  function sessionIntervalText(client) {
    const key = sessionTrafficKey(client);
    const rate = key ? state.sessionTrafficRates[key] : null;
    if (!rate) return "Interval rate: sampling…";
    return "Interval ↓ " + formatSessionKbps(rate.downloadKbps) +
      " · ↑ " + formatSessionKbps(rate.uploadKbps);
  }

  function sessionPolicyText(client) {
    const down = client.download_rate_limit_kbps == null ? "no download limit reported" :
      "download " + formatSessionKbps(client.download_rate_limit_kbps);
    const up = client.upload_rate_limit_kbps == null ? "no upload limit reported" :
      "upload " + formatSessionKbps(client.upload_rate_limit_kbps);
    const quotas = [];
    if (client.download_quota_kb != null) quotas.push("↓ quota " + bytes(number(client.download_quota_kb) * 1024));
    if (client.upload_quota_kb != null) quotas.push("↑ quota " + bytes(number(client.upload_quota_kb) * 1024));
    return down + " · " + up + (quotas.length ? " · " + quotas.join(" · ") : "");
  }

  async function sampleSessionTraffic() {
    const source = activeSessionTrafficSource();
    if (!source || !state.authenticated || state.sessionTrafficRequestInFlight) return;
    const previous = source === "sessions" ? state.sessions : state.devices;
    if (!previous || !previous.captured_at) return;
    state.sessionTrafficRequestInFlight = true;
    try {
      const current = await api(source === "sessions" ? "/admin/sessions" : "/admin/devices");
      if (activeSessionTrafficSource() !== source || !state.authenticated) return;
      const beforeTime = Date.parse(previous.captured_at);
      const afterTime = Date.parse(current.captured_at);
      const elapsed = (afterTime - beforeTime) / 1000;
      const beforeByKey = new Map();
      for (const client of sessionTrafficClients(source, previous)) {
        const key = sessionTrafficKey(client);
        if (key && client.session_usage_available) beforeByKey.set(key, client);
      }
      const rates = {};
      let counterReset = false;
      if (elapsed > 0) {
        for (const client of sessionTrafficClients(source, current)) {
          if (!client.session_usage_available) continue;
          const key = sessionTrafficKey(client);
          const old = key ? beforeByKey.get(key) : null;
          if (!old) continue;
          const nextDown = number(client.session_download_kb);
          const nextUp = number(client.session_upload_kb);
          const oldDown = number(old.session_download_kb);
          const oldUp = number(old.session_upload_kb);
          if (nextDown < oldDown || nextUp < oldUp) {
            counterReset = true;
            continue;
          }
          const downloadKbps = ((nextDown - oldDown) * 1024 * 8) / elapsed / 1000;
          const uploadKbps = ((nextUp - oldUp) * 1024 * 8) / elapsed / 1000;
          if (Number.isFinite(downloadKbps) && Number.isFinite(uploadKbps)) {
            rates[key] = { downloadKbps, uploadKbps, elapsedSeconds: elapsed };
          }
        }
      } else {
        counterReset = true;
      }
      state.sessionTrafficRates = rates;
      state.sessionTrafficReset = counterReset;
      if (source === "sessions") state.sessions = current;
      else state.devices = current;
      if (source === "sessions") {
        const body = document.getElementById("session-rows");
        if (body) body.innerHTML = renderSessionsRows(current.clients || []);
      } else {
        const body = document.getElementById("device-rows");
        if (body) body.innerHTML = renderDevicesRows(current.devices || []);
      }
      const warning = document.getElementById("session-traffic-reset");
      if (warning) warning.hidden = !counterReset;
    } catch (error) {
      if (error.status === 401) {
        stopSessionTrafficSampling();
        state.authenticated = false;
        renderLogin("Administrator session expired. Sign in again.");
      }
    } finally {
      state.sessionTrafficRequestInFlight = false;
    }
  }

  function startSessionTrafficSampling() {
    stopSessionTrafficSampling();
    if (!activeSessionTrafficSource() || !state.authenticated) return;
    state.sessionTrafficTimer = window.setInterval(sampleSessionTraffic, 15000);
  }


  function renderDashboard() {
    const s = state.stats || {};
    const count = s.live_users_available ? String(number(s.live_users)) : "—";
    const sales = s.sales_stats || { labels: [], data: [] };
    const vals = Array.isArray(sales.data) ? sales.data : [];
    const max = Math.max(1, ...vals.map(number));
    const chart = (sales.labels || []).map((label, i) => {
      const val = number(vals[i]);
      const height = Math.max(3, (val / max) * 100);
      return '<div class="chart-col"><span class="chart-value">' + esc(val.toFixed(0)) +
        '</span><div class="chart-bar-wrap"><div class="chart-bar" style="height:' + height + '%"></div></div><span class="chart-month">' + esc(label) + "</span></div>";
    }).join("");
    const voucherStatus = s.voucher_status || {};
    const deviceSummary = s.device_summary || {};
    const onlineDevices = deviceSummary.opennds_available ? number(deviceSummary.opennds_client_count) : "—";
    const onlineFoot = deviceSummary.opennds_available ?
      "Authenticated " + number(deviceSummary.authenticated_clients) + " · portal " + number(deviceSummary.preauthenticated_clients) :
      "OpenNDS client snapshot unavailable";
    const allowedEntries = deviceSummary.allowlist_available ? number(deviceSummary.allowlist_saved_count) : "—";
    const allowedFoot = !deviceSummary.allowlist_available ? "Allowlist state unavailable" :
      (!deviceSummary.allowlist_enabled ? "Policy disabled · saved entries retained" :
        (deviceSummary.allowlist_pending_restart ? "Apply pending · policy not current" :
          "Applied " + number(deviceSummary.allowlist_applied_count) + " · connected " + number(deviceSummary.allowlisted_online_count)));
    const blockedEntries = deviceSummary.blocked_state_available ? number(deviceSummary.blocked_saved_count) : "—";
    const blockedFoot = !deviceSummary.blocked_state_available ? "Blocked-device state unavailable" :
      (!deviceSummary.blocked_enabled ? "Policy disabled · saved entries retained" :
        (deviceSummary.blocked_pending_apply ? "Apply required · entries not confirmed active" :
          (deviceSummary.blocked_apply_recorded ? "Last Apply recorded · verify live rule in Blocked Devices" : "No applied policy recorded")));
    const top = Array.isArray(s.top_plans) ? s.top_plans.slice().sort((a, b) => number(b.sales) - number(a.sales)).slice(0, 6) : [];
    const zones = s.traffic_by_zone || { labels: [], data: [] };
    const zoneRows = (zones.labels || []).map((zone, i) =>
      '<div class="kv"><span>' + esc(zone) + "</span><strong>" + esc(zones.data && zones.data[i] || 0) + " redeemed</strong></div>"
    ).join("");
    return pageIntro("Dashboard", "Live operational snapshot from OpenLink and OpenNDS.",
      button("Refresh", "refresh-page", "primary")) +
      '<div class="grid metrics-grid">' +
        metric("Voucher face value", money(s.total_revenue), "Not the same as provider-confirmed cash receipts", "৳") +
        metric("Active voucher records", number(s.active_vouchers), "Voucher lifecycle count", "▤", "var(--teal-soft)") +
        metric("Authenticated clients", count, s.live_users_available ? "Current OpenNDS snapshot" : "OpenNDS count unavailable", "◉", "var(--blue-soft)") +
        metric("Expired / unused", number(voucherStatus.expired) + " / " + number(voucherStatus.unused), "Separate voucher states", "⌛", "var(--amber-soft)") +
      '</div>' +
      '<div class="grid metrics-grid" style="margin-top:14px">' +
        metric("Online devices", onlineDevices, onlineFoot, "◉", "var(--blue-soft)") +
        metric("Allowed-list entries", allowedEntries, allowedFoot, "⌘", "var(--teal-soft)") +
        metric("Blocked-list entries", blockedEntries, blockedFoot, "⊘", "var(--amber-soft)") +
      "</div>" + renderTrafficMonitor() +
      '<div class="grid two-col" style="margin-top:16px">' +
        '<section class="card"><div class="card-head"><div><h3>Voucher value by month</h3><p class="card-desc">Six-month voucher creation summary</p></div><span class="pill info">BDT</span></div>' +
        (chart ? '<div class="chart">' + chart + "</div>" : '<div class="empty">No monthly voucher data yet.</div>') +
        '<p class="subtle">These figures come from voucher records and are not a settlement report.</p></section>' +
        '<section class="card"><div class="card-head"><div><h3>Voucher status</h3><p class="card-desc">Current record categories</p></div></div>' +
          '<div class="kv-list">' +
            '<div class="kv"><span>Active</span><strong>' + esc(number(voucherStatus.active)) + "</strong></div>" +
            '<div class="kv"><span>Expired</span><strong>' + esc(number(voucherStatus.expired)) + "</strong></div>" +
            '<div class="kv"><span>Unused</span><strong>' + esc(number(voucherStatus.unused)) + "</strong></div>" +
          "</div></section>" +
      '</div><div class="grid two-col" style="margin-top:16px">' +
        '<section class="card"><div class="card-head"><div><h3>Popular voucher plans</h3><p class="card-desc">By number of voucher records</p></div><button class="btn small" data-nav="vouchers" type="button">Manage vouchers</button></div>' +
        (top.length ? '<div class="kv-list">' + top.map(p => '<div class="kv"><span>' + esc(p.name) + "</span><strong>" + esc(number(p.sales)) + "</strong></div>").join("") + "</div>" : '<div class="empty">No plan activity yet.</div>') +
        "</section>" +
        '<section class="card"><div class="card-head"><div><h3>Redeemed client subnets</h3><p class="card-desc">Voucher redemption subnet summary</p></div></div>' +
        (zoneRows ? '<div class="kv-list">' + zoneRows + "</div>" : '<div class="empty">No subnet history yet.</div>') + "</section>" +
      "</div>";
  }

  function voucherForm(v) {
    const x = v || {};
    const editing = !!v;
    const field = (label, name, value, type, attrs) =>
      '<div class="field"><label for="v-' + name + '">' + esc(label) + '</label><input id="v-' + name +
      '" name="' + name + '" type="' + (type || "number") + '" value="' + esc(value == null ? "" : value) +
      '" ' + (attrs || "") + "></div>";
    return '<section class="card"><div class="card-head"><div><h3>' + (editing ? "Edit voucher #" + esc(x.id) : "Create vouchers") +
      '</h3><p class="card-desc">Zero means unlimited or disabled where the policy permits it.</p></div>' +
      (editing ? button("Cancel edit", "cancel-edit", "soft small") : '<span class="pill info">BDT accounting</span>') + '</div>' +
      '<form data-form="' + (editing ? "voucher-edit" : "voucher-create") + '" data-id="' + esc(x.id || "") + '">' +
      '<div class="form-grid">' +
      (editing ? field("Voucher code", "code", x.code, "text", "required") : field("Voucher code (optional)", "code", "", "text", 'placeholder="Auto-generate"')) +
      field("Plan name", "name", x.name || "", "text", 'maxlength="128" required') +
      field("Duration (minutes)", "duration", x.duration == null ? 60 : x.duration, "number", 'min="1" required') +
      field("Price (BDT)", "price", x.price == null ? 0 : x.price, "number", 'min="0" step="0.01" required') +
      field("Lifetime data limit (MB)", "data_limit", x.data_limit || 0, "number", 'min="0"') +
      (!editing ? field("Voucher expiry (optional)", "expiration", "", "datetime-local", "") : "") +
      field("Upload speed (kbit/s)", "upload_limit", x.upload_limit || 0, "number", 'min="0"') +
      field("Download speed (kbit/s)", "download_limit", x.download_limit || 0, "number", 'min="0"') +
      field("Idle timeout (minutes)", "idle_timeout", x.idle_timeout || 0, "number", 'min="0"') +
      field("Maximum devices", "max_devices", x.max_devices || 1, "number", 'min="1" max="16"') +
      field("Daily upload quota (MB)", "daily_upload_limit_mb", x.daily_upload_limit_mb || 0, "number", 'min="0"') +
      field("Daily download quota (MB)", "daily_download_limit_mb", x.daily_download_limit_mb || 0, "number", 'min="0"') +
      field("Monthly upload quota (MB)", "monthly_upload_limit_mb", x.monthly_upload_limit_mb || 0, "number", 'min="0"') +
      field("Monthly download quota (MB)", "monthly_download_limit_mb", x.monthly_download_limit_mb || 0, "number", 'min="0"') +
      field("Quota timezone (IANA)", "quota_timezone", x.quota_timezone || "Asia/Dhaka", "text", 'maxlength="64"') +
      '<div class="checkbox-row"><input id="v-is_reusable" name="is_reusable" type="checkbox" ' + (x.is_reusable ? "checked" : "") + '><label for="v-is_reusable">Reusable voucher</label></div>' +
      (!editing ? '<div class="field"><label for="v-count">Batch count</label><input id="v-count" name="count" type="number" min="1" max="100" value="1" required></div>' : "") +
      "</div><div class=\"form-actions\"><button class=\"btn primary\" type=\"submit\">" + (editing ? "Save voucher changes" : "Create voucher batch") + "</button></div>" +
      "</form></section>";
  }

  function renderVouchers() {
    const list = Array.isArray(state.vouchers) ? state.vouchers.slice().sort((a, b) => number(b.id) - number(a.id)) : [];
    const rows = list.map(v => {
      const active = v.is_used && (!v.duration || (new Date(v.start_time).getTime() + number(v.duration) * 60000) > Date.now());
      const st = !v.is_used ? "Unused" : (active ? "Active" : "Expired");
      return '<tr data-voucher-row="' + esc(v.id) + '">' +
        '<td><span class="table-primary">#' + esc(v.id) + " · " + esc(v.name || "Voucher") + '</span><span class="table-secondary">' + esc(v.code || "") + "</span></td>" +
        "<td>" + esc(v.duration || 0) + " min</td><td>" + esc(money(v.price)) + "</td>" +
        "<td>" + esc(v.data_used_bytes ? bytes(v.data_used_bytes) : "0 B") + (v.data_limit ? '<span class="table-secondary">of ' + esc(v.data_limit) + " MB</span>" : "") + "</td>" +
        "<td>" + statusPill(st) + "</td>" +
        '<td><div class="action-cell"><button class="btn small" data-action="edit-voucher" data-id="' + esc(v.id) + '" type="button">Edit</button>' +
        '<button class="btn small danger" data-action="delete-voucher" data-id="' + esc(v.id) + '" type="button">Delete</button></div></td></tr>';
    }).join("");
    const form = voucherForm(state.editingVoucher);
    return pageIntro("Vouchers", "Manage voucher lifecycle, access limits and recurring quotas.", button("Export CSV", "export-vouchers", "soft")) +
      '<div class="split-form">' + form +
      '<section class="card"><div class="card-head"><div><h3>Policy notes</h3><p class="card-desc">The backend validates these limits before saving.</p></div></div>' +
      '<div class="kv-list">' +
        '<div class="kv"><span>Daily and monthly quotas</span><strong>Independent upload / download</strong></div>' +
        '<div class="kv"><span>Quota timezone</span><strong>IANA timezone</strong></div>' +
        '<div class="kv"><span>Concurrent devices</span><strong>Up to 16 for reusable vouchers</strong></div>' +
        '<div class="kv"><span>Zero quota</span><strong>Disabled / unlimited</strong></div>' +
      '</div><p class="subtle" style="margin-top:15px">Do not change quota timezone while the voucher has active sessions or usage in the current quota period.</p></section></div>' +
      '<section class="card" style="margin-top:16px"><div class="toolbar"><div><h3 style="margin:0">Voucher records <span class="pill">' + list.length + "</span></h3><p class=\"card-desc\">Search applies to the current server response.</p></div><input class=\"search\" id=\"voucher-search\" placeholder=\"Search code or plan…\" aria-label=\"Search vouchers\"></div>" +
      '<div class="table-wrap"><table><thead><tr><th>Voucher</th><th>Duration</th><th>Price</th><th>Data used</th><th>Status</th><th>Actions</th></tr></thead><tbody>' +
      (rows || '<tr><td colspan="6"><div class="empty">No vouchers created yet.</div></td></tr>') +
      "</tbody></table></div></section>";
  }

  function renderSessionsRows(clients) {
    return (clients || []).map(c => {
      const name = c.device_name || (c.voucher_linked ? c.voucher_name : "") || "Unnamed device";
      const identity = '<span class="table-secondary mono">' + esc(c.mac) + " · " + esc(c.ip || "IP unavailable") + "</span>";
      const clientType = c.client_interface ? '<span class="table-secondary">' + esc(c.client_interface) + "</span>" : "";
      const access = c.allowlisted ?
        '<span class="pill info">Allowlisted device</span><span class="table-secondary">OpenNDS preemptive access</span>' :
        (c.voucher_linked ?
          '<span class="table-primary">#' + esc(c.voucher_id) + " · " + esc(c.voucher_name || "Voucher") + "</span>" :
          '<span class="subtle">No verified voucher link</span>');
      const usage = c.session_usage_available ?
        '<span class="table-primary">' + esc(sessionUsageText(c)) + "</span>" +
        '<span class="table-secondary">Session average ' + esc(sessionAverageText(c)) + "</span>" +
        '<span class="table-secondary">' + esc(sessionIntervalText(c)) + "</span>" :
        '<span class="subtle">OpenNDS session counters unavailable</span>';
      const policy = '<span class="table-secondary">' + esc(sessionPolicyText(c)) + "</span>";
      const started = c.session_started_at ? dateTime(c.session_started_at) : "—";
      const expiry = c.expires_at ?
        (c.remaining_seconds > 0 ? duration(c.remaining_seconds) + " left" : "Expired") :
        "No time expiry recorded";
      return "<tr><td><span class=\"table-primary\">" + esc(name) + "</span>" + identity + clientType + "</td>" +
        "<td>" + statusPill(c.state) + "</td><td>" + access + "</td>" +
        "<td>" + usage + "</td><td>" + policy + "</td>" +
        "<td>" + esc(started) + "</td><td>" + esc(expiry) + "</td>" +
        "<td>" + (c.authorized ?
          '<button class="btn small danger" data-action="disconnect-session" data-mac="' + esc(c.mac) + '" type="button">Disconnect</button>' :
          '<span class="subtle">—</span>') + "</td></tr>";
    }).join("");
  }

  function renderSessionsRows(clients) {
    return (clients || []).map(c => {
      const name = c.device_name || (c.voucher_linked ? c.voucher_name : "") || "Unnamed device";
      const identity = '<span class="table-secondary mono">' + esc(c.mac) + " · " + esc(c.ip || "IP unavailable") + "</span>";
      const clientType = c.client_interface ? '<span class="table-secondary">Interface ' + esc(c.client_interface) + "</span>" : "";
      const access = c.allowlisted ?
        '<span class="pill info">Allowlisted device</span><span class="table-secondary">OpenNDS preemptive access</span>' :
        (c.voucher_linked ?
          '<span class="table-primary">#' + esc(c.voucher_id) + " · " + esc(c.voucher_name || "Voucher") + "</span>" :
          '<span class="subtle">No verified voucher link</span>');
      const usage = c.session_usage_available ?
        '<span class="table-primary">' + esc(sessionUsageText(c)) + "</span>" +
        '<span class="table-secondary">Session average ' + esc(sessionAverageText(c)) + "</span>" +
        '<span class="table-secondary">' + esc(sessionIntervalText(c)) + "</span>" :
        '<span class="subtle">OpenNDS session counters unavailable</span>';
      const policy = '<span class="table-secondary">' + esc(sessionPolicyText(c)) + "</span>";
      const started = c.session_started_at ? dateTime(c.session_started_at) : "—";
      const expiry = c.expires_at ?
        (c.remaining_seconds > 0 ? duration(c.remaining_seconds) + " left" : "Expired") :
        "No time expiry recorded";
      return "<tr><td><span class=\"table-primary\">" + esc(name) + "</span>" + identity + clientType + "</td>" +
        "<td>" + statusPill(c.state) + "</td><td>" + access + "</td>" +
        "<td>" + usage + "</td><td>" + policy + "</td>" +
        "<td>" + esc(started) + "</td><td>" + esc(expiry) + "</td>" +
        "<td>" + (c.authorized ?
          '<button class="btn small danger" data-action="disconnect-session" data-mac="' + esc(c.mac) + '" type="button">Disconnect</button>' :
          '<span class="subtle">—</span>') + "</td></tr>";
    }).join("");
  }

  function renderSessions() {
    const data = state.sessions || {};
    const clients = Array.isArray(data.clients) ? data.clients : [];
    const rows = renderSessionsRows(clients);
    return pageIntro("Live sessions", "OpenNDS session counters and policy values. This view refreshes every 15 seconds while open; use Refresh for an immediate snapshot.",
      button("Refresh snapshot", "refresh-page", "primary")) +
      (data.allowlist_state_available === false ? notice("MAC allowlist state could not be read; session type labels may be incomplete.", "warn") : "") +
      '<div id="session-traffic-reset" hidden>' + notice("A session counter decreased or a session changed; interval-rate baselines were reset.", "warn") + "</div>" +
      '<div class="grid metrics-grid">' +
        metric("Authenticated", number(data.authenticated_count), "Internet-authorized clients", "◉", "var(--teal-soft)") +
        metric("Preauthenticated", number(data.preauthenticated_count), "Portal not yet completed", "⌁", "var(--amber-soft)") +
      '</div><section class="card" style="margin-top:16px"><div class="card-head"><div><h3>OpenNDS clients</h3><p class="card-desc">Session usage is reported in kB by OpenNDS. Session average is since authentication; interval rate is calculated from successive snapshots. Voucher linkage requires the exact token, MAC and IP match.</p></div><span class="pill info">' + esc(data.source || "OpenNDS") + "</span></div>" +
      (rows ? '<div class="table-wrap"><table><thead><tr><th>Device</th><th>State</th><th>Access</th><th>Session usage / rates</th><th>Rate / quota policy</th><th>Started</th><th>Expiry</th><th>Action</th></tr></thead><tbody id="session-rows">' + rows + "</tbody></table></div>" :
        '<div class="empty"><strong>No OpenNDS clients found</strong><span>The snapshot contained no client records.</span></div>') +
      '<p class="subtle">Configured rate thresholds shown here are values reported for the current OpenNDS session. They are not instantaneous link speed or Wi-Fi PHY rate. Interval rate is a 15-second average over counter differences.</p>' +
      "</section>";
  }


  function renderDevicesRows(devices) {
    return (devices || []).map(device => {
      const address = device.ip || device.last_known_ip || "Address unavailable";
      const status = device.online_state || "unknown";
      const usage = device.session_usage_available ?
        '<span class="table-primary">Current session: ' + esc(sessionUsageText(device)) + "</span>" +
        '<span class="table-secondary">Session average ' + esc(sessionAverageText(device)) + "</span>" +
        '<span class="table-secondary">' + esc(sessionIntervalText(device)) + "</span>" :
        '<span class="subtle">No active session counters</span>';
      const history = device.lifetime_usage_available ?
        '<span class="table-primary">Recorded lifetime: ↓ ' + esc(device.lifetime_download_label || "0 B") + " · ↑ " + esc(device.lifetime_upload_label || "0 B") + "</span>" +
        '<span class="table-secondary">' + esc(number(device.recorded_sessions)) + " completed sessions" +
          (device.last_recorded_session_at ? " · Last " + esc(dateTime(device.last_recorded_session_at)) : "") + "</span>" :
        '<span class="subtle">Historical usage unavailable</span>';
      const recentHistory = Array.isArray(device.recent_usage_sessions) ?
        device.recent_usage_sessions.slice().reverse().slice(0, 3).map(session =>
          '<span class="table-secondary">' +
          (session.ended_at ? esc(dateTime(session.ended_at)) + " · " : "") +
          (session.counters_available ?
            "↓ " + esc(session.download_label || "—") + " · ↑ " + esc(session.upload_label || "—") :
            "Final counters unavailable") +
          " · " + esc(session.deauth_reason || "deauthenticated") + "</span>"
        ).join("") : "";
      const policy = device.session_usage_available ? sessionPolicyText(device) : "—";
      const nextUp = number(device.next_session_upload_rate_kbps);
      const nextDown = number(device.next_session_download_rate_kbps);
      const nextPolicy = (nextUp > 0 ? "↑ " + nextUp + " kbit/s" : "↑ inherit") + " · " + (nextDown > 0 ? "↓ " + nextDown + " kbit/s" : "↓ inherit");
      return "<tr><td><span class=\"table-primary\">" + esc(device.name || "Unnamed device") + "</span>" +
        "<span class=\"table-secondary mono\">" + esc(device.mac) + "</span>" +
        (device.registered ? '<span class="pill info">Saved label</span>' : '<span class="pill">Live only</span>') +
        (device.client_interface ? '<span class="table-secondary">Interface ' + esc(device.client_interface) + "</span>" : "") + "</td>" +
        "<td>" + esc(address) + "</td>" +
        "<td>" + statusPill(status) + (device.state ? '<span class="table-secondary">' + esc(device.state) + "</span>" : "") + "</td>" +
        "<td>" + usage + history + recentHistory + "</td><td>" + esc(policy) + '<span class="table-secondary">Next auth: ' + esc(nextPolicy) + "</span></td>" +
        "<td>" + esc(device.last_active_at ? dateTime(device.last_active_at) : (device.last_seen_at ? dateTime(device.last_seen_at) : "—")) + "</td>" +
        '<td><button class="btn small" data-action="edit-device" data-mac="' + esc(device.mac) + '" type="button">' +
        (device.registered ? "Edit label" : "Add label") + "</button> " +
        (device.registered ? '<button class="btn small danger" data-action="remove-device-label" data-mac="' + esc(device.mac) + '" type="button">Remove label</button>' : "") +
        "</td></tr>";
    }).join("");
  }

  function renderDevices() {
    const data = state.devices || {};
    const devices = Array.isArray(data.devices) ? data.devices : [];
    const editing = state.editingDevice;
    const x = editing || {};
    const rows = renderDevicesRows(devices);
    const form = '<section class="card"><div class="card-head"><div><h3>' + (editing ? "Edit saved device" : "Add a saved device") +
      '</h3><p class="card-desc">Store a friendly name, optional note and next-session upload/download caps.</p></div>' +
      (editing ? button("Cancel edit", "cancel-device-edit", "soft small") : "") + "</div>" +
      '<form data-form="device-entry"><div class="form-grid">' +
      '<div class="field"><label for="device-name">Device name</label><input id="device-name" name="name" maxlength="64" value="' + esc(x.name || "") + '" required></div>' +
      '<div class="field"><label for="device-mac">MAC address</label><input id="device-mac" name="mac" value="' + esc(x.mac || "") + '" ' + (editing ? "readonly" : "") + ' placeholder="02:11:22:33:44:55" required></div>' +
      '<div class="field full"><label for="device-notes">Notes (optional)</label><input id="device-notes" name="notes" maxlength="160" value="' + esc(x.notes || "") + '" placeholder="Optional identifying note"></div>' +
      '<div class="field"><label for="device-up-cap">Next-session upload cap (kbit/s)</label><input id="device-up-cap" name="next_session_upload_rate_kbps" type="number" min="0" max="2147483647" step="1" value="' + esc(number(x.next_session_upload_rate_kbps)) + '" inputmode="numeric"></div>' +
      '<div class="field"><label for="device-down-cap">Next-session download cap (kbit/s)</label><input id="device-down-cap" name="next_session_download_rate_kbps" type="number" min="0" max="2147483647" step="1" value="' + esc(number(x.next_session_download_rate_kbps)) + '" inputmode="numeric"></div>' +
      '</div><p class="subtle">Zero means inherit existing rates. The lower of a saved cap and an existing voucher/global/OpenNDS rate applies. Changes take effect on the next voucher, Free Trial or Provider Pass authorization; an already-connected session is unchanged.</p><div class="form-actions"><button class="btn primary" type="submit">' + (editing ? "Save device policy" : "Add device") + "</button></div></form></section>";
    return pageIntro("Connected devices", "Live clients come from OpenNDS. Saved names remain visible when a device is offline. Current-session counters and recorded usage from completed sessions are shown separately.",
      button("Refresh snapshot", "refresh-page", "primary")) +
      (data.online_status_available === false ? notice("OpenNDS status is currently unavailable. Devices are marked unknown rather than incorrectly shown as offline.", "warn") : "") +
      '<div id="session-traffic-reset" hidden>' + notice("A session counter decreased or a session changed; interval-rate baselines were reset.", "warn") + "</div>" +
      notice("Device names and notes are descriptive. Saved speed caps apply only on the next OpenNDS authorization; saving does not change or disconnect an already-authenticated session.", "info") +
      notice("Recorded totals start when this version is installed and depend on an OpenNDS deauthentication callback. Older sessions are not reconstructed. A session without final counters is counted as a session but does not add guessed bytes. MAC randomization can split one physical device across separate records.", "info") +
      '<div class="grid metrics-grid">' +
        metric("Online", number(data.online_count), "Present in the OpenNDS snapshot", "◉", "var(--teal-soft)") +
        metric("Offline", number(data.offline_count), "Saved devices not in the snapshot", "○", "var(--amber-soft)") +
        metric("Saved labels", number(data.registered_count), "Persistent device directory", "▧") +
      "</div>" + form +
      '<section class="card" style="margin-top:16px"><div class="card-head"><div><h3>Device directory</h3><p class="card-desc">Up to 128 saved labels. Unnamed live clients are shown only in the current snapshot. Session rates are 15-second averages.</p></div><span class="pill">' +
      devices.length + " visible</span></div>" +
      (rows ? '<div class="table-wrap"><table><thead><tr><th>Device</th><th>Current / last IP</th><th>Presence</th><th>Current / lifetime usage</th><th>Current / next-session rate policy</th><th>Last active / seen</th><th>Actions</th></tr></thead><tbody id="device-rows">' + rows + "</tbody></table></div>" :
        '<div class="empty"><strong>No devices in this snapshot</strong><span>Saved labels will remain here when added.</span></div>') +
      "</section>";
  }


  function renderBlockedDevices() {
    const data = state.blocked || { enabled: false, devices: [], pending_apply: false, enforcement: "disabled", max_devices: 128 };
    const devices = Array.isArray(data.devices) ? data.devices : [];
    const editing = state.editingBlocked;
    const x = editing || {};
    const pending = !!data.pending_apply;
    const rows = devices.map(device =>
      "<tr><td><span class=\"table-primary\">" + esc(device.name || "Unnamed device") + "</span>" +
      "<span class=\"table-secondary mono\">" + esc(device.mac) + "</span></td>" +
      "<td>" + esc(device.reason || "—") + "</td>" +
      "<td>" + esc(device.created_at ? dateTime(device.created_at) : "—") + "</td>" +
      '<td><button class="btn small" data-action="edit-blocked" data-mac="' + esc(device.mac) + '" type="button">Edit</button> ' +
      '<button class="btn small danger" data-action="remove-blocked" data-mac="' + esc(device.mac) + '" type="button">Unblock</button></td></tr>'
    ).join("");
    const form = '<section class="card"><div class="card-head"><div><h3>' + (editing ? "Edit blocked device" : "Block a device") +
      '</h3><p class="card-desc">Up to ' + esc(data.max_devices || 128) + ' MAC entries. Save first, then Apply the firewall policy.</p></div>' +
      (editing ? button("Cancel edit", "cancel-blocked-edit", "soft small") : '<span class="pill info">Guest bridge ports only</span>') + "</div>" +
      '<form data-form="blocked-device" data-mac="' + esc(x.mac || "") + '"><div class="form-grid">' +
      '<div class="field"><label for="blocked-mac">Device MAC address</label><input id="blocked-mac" name="mac" value="' + esc(x.mac || "") + '" ' + (editing ? "readonly" : "") + ' placeholder="02:11:22:33:44:55" required></div>' +
      '<div class="field"><label for="blocked-name">Device name (optional)</label><input id="blocked-name" name="name" maxlength="64" value="' + esc(x.name || "") + '"></div>' +
      '<div class="field full"><label for="blocked-reason">Reason / note (optional)</label><input id="blocked-reason" name="reason" maxlength="160" value="' + esc(x.reason || "") + '"></div>' +
      '</div><div class="form-actions"><button class="btn primary" type="submit">' + (editing ? "Save blocked entry" : "Save device to blocked list") + "</button></div></form></section>";
    const enforcementMessage = data.enforcement_message ? notice(data.enforcement_message, data.enforcement === "unverified" ? "warn" : "info") : "";
    return pageIntro("Blocked devices", "Persistent MAC deny policy for the ports attached to the configured OpenNDS guest bridge.",
      '<button class="btn primary" data-action="apply-blocked" type="button" ' + (pending ? "" : "disabled") + '>Apply firewall policy</button>') +
      '<div class="grid metrics-grid">' +
        metric("Saved entries", devices.length, "Persistent denylist records", "⊘", "var(--amber-soft)") +
        metric("Enforcement", data.active ? "Active" : (data.enforcement || "disabled"), "Verified from the live nftables table", "▣") +
        metric("Guest bridge", data.applied_bridge || "Not applied", (data.applied_ports && data.applied_ports.length ? data.applied_ports.join(", ") : "Ports not applied"), "⌁") +
      "</div>" +
      statusPill(pending ? "pending apply" : (data.active ? "active" : (data.enforcement || "disabled"))) +
      enforcementMessage +
      notice("The policy uses an OpenLink-owned nftables bridge-prerouting rule matching current member ports of the verified OpenNDS guest bridge. It is not a global LAN block. Applying changes reloads firewall4 and may briefly interrupt guest traffic.", "warn") +
      notice("MAC addresses can be randomized or spoofed. Blocking is a network convenience control, not proof of device identity. A device using a different MAC may not match this entry.", "warn") +
      notice("Saving an entry does not block it. It becomes active only after Apply succeeds and the active nftables table is verified. If bridge filtering or the kernel module is unavailable, Apply fails without claiming success.", "info") +
      '<section class="card"><form data-form="blocked-policy"><div class="card-head"><div><h3>Block policy</h3><p class="card-desc">Keep entries saved while the enforcement switch is off.</p></div>' +
      statusPill(data.active ? "active" : (pending ? "pending" : (data.enabled ? "enabled, not applied" : "disabled"))) + "</div>" +
      '<div class="form-grid"><div class="field full"><label class="check-label"><input name="blocked_enabled" type="checkbox"' + (data.enabled ? " checked" : "") + '> Enable persistent guest-device blocking</label></div></div>' +
      '<div class="form-actions"><button class="btn primary" type="submit">Save block policy</button></div></form></section>' +
      form +
      '<section class="card" style="margin-top:16px"><div class="card-head"><div><h3>Blocked device list</h3><p class="card-desc">A blocked frame is dropped only when its source MAC arrives through a port currently attached to the configured guest bridge.</p></div><span class="pill">' +
      devices.length + " / " + esc(data.max_devices || 128) + " entries</span></div>" +
      (rows ? '<div class="table-wrap"><table><thead><tr><th>Device</th><th>Reason</th><th>Added</th><th>Actions</th></tr></thead><tbody>' + rows + "</tbody></table></div>" :
      '<div class="empty"><strong>No blocked devices</strong><span>Add a MAC address to prepare a persistent guest-network deny entry.</span></div>') +
      "</section>";
  }

  function renderAllowlist() {
    const data = state.allowlist || { enabled: false, devices: [], pending_restart: false, max_devices: 32 };
    const devices = Array.isArray(data.devices) ? data.devices : [];
    const editing = state.editingAllowlist;
    const rows = devices.map(d =>
      "<tr><td><span class=\"table-primary\">" + esc(d.name) + "</span><span class=\"table-secondary mono\">" + esc(d.mac) + "</span></td>" +
      "<td>" + statusPill(d.enabled ? "enabled" : "disabled") + "</td>" +
      "<td>" + esc(d.session_timeout_minutes || "Global") + (d.session_timeout_minutes ? " min" : "") + "</td>" +
      "<td>" + esc(d.upload_rate_kbps || "Global") + " / " + esc(d.download_rate_kbps || "Global") + "</td>" +
      "<td>" + esc(d.upload_quota_kb || "Global") + " / " + esc(d.download_quota_kb || "Global") + "</td>" +
      '<td><button class="btn small" data-action="edit-allowlist" data-mac="' + esc(d.mac) + '" type="button">Edit</button> ' +
      '<button class="btn small danger" data-action="remove-allowlist" data-mac="' + esc(d.mac) + '" type="button">Remove</button></td></tr>'
    ).join("");
    const x = editing || {};
    const pending = !!data.pending_restart;
    const entryForm = '<section class="card"><div class="card-head"><div><h3>' + (editing ? "Edit device" : "Add a device") +
      '</h3><p class="card-desc">Up to ' + esc(data.max_devices || 32) + ' devices. Zero inherits the OpenNDS gateway default.</p></div>' +
      (editing ? button("Cancel edit", "cancel-allowlist-edit", "soft small") : '<span class="pill info">Pre-emptive client</span>') + '</div>' +
      '<form data-form="allowlist-device" data-mac="' + esc(x.mac || "") + '"><div class="form-grid">' +
      '<div class="field"><label for="allow-name">Device name</label><input id="allow-name" name="name" maxlength="64" value="' + esc(x.name || "") + '" required></div>' +
      '<div class="field"><label for="allow-mac">MAC address</label><input id="allow-mac" name="mac" value="' + esc(x.mac || "") + '" ' + (editing ? "readonly" : "") + ' placeholder="02:11:22:33:44:55" required></div>' +
      '<div class="field"><label for="allow-timeout">Session timeout (minutes)</label><input id="allow-timeout" name="session_timeout_minutes" type="number" min="0" max="10080" value="' + esc(number(x.session_timeout_minutes)) + '"></div>' +
      '<div class="field"><label for="allow-up-rate">Upload rate (kbit/s)</label><input id="allow-up-rate" name="upload_rate_kbps" type="number" min="0" max="10000000" value="' + esc(number(x.upload_rate_kbps)) + '"></div>' +
      '<div class="field"><label for="allow-down-rate">Download rate (kbit/s)</label><input id="allow-down-rate" name="download_rate_kbps" type="number" min="0" max="10000000" value="' + esc(number(x.download_rate_kbps)) + '"></div>' +
      '<div class="field"><label for="allow-up-quota">Upload quota (kB per session)</label><input id="allow-up-quota" name="upload_quota_kb" type="number" min="0" max="2147483647" value="' + esc(number(x.upload_quota_kb)) + '"></div>' +
      '<div class="field"><label for="allow-down-quota">Download quota (kB per session)</label><input id="allow-down-quota" name="download_quota_kb" type="number" min="0" max="2147483647" value="' + esc(number(x.download_quota_kb)) + '"></div>' +
      '<div class="field full"><label class="check-label"><input name="device_enabled" type="checkbox"' + (x.enabled === false ? "" : " checked") + '> Allow this device</label></div>' +
      '</div><div class="form-actions"><button class="btn primary" type="submit">' + (editing ? "Save device" : "Add device") + '</button></div></form></section>';
    return pageIntro("Device allowlist", "Optional saved-device access without voucher entry.",
      '<button class="btn primary" data-action="apply-allowlist" type="button" ' + (pending ? "" : "disabled") + '>Apply changes and restart OpenNDS</button>') +
      notice("This uses OpenNDS preemptivemac, not trustedmac. OpenNDS still monitors these clients and applies the configured per-device time, rate and quota policy. Other devices continue through voucher authentication. Allowlisted traffic is not recorded as a voucher redemption.", "info") +
      (pending ? notice("Changes are saved but are not active yet. Apply restarts OpenNDS and may briefly interrupt all guest sessions; active allowlisted devices whose policy changed will be disconnected so the new policy takes effect.", "warn") : "") +
      notice("MAC addresses can be randomized or spoofed. A device may stop matching after its private MAC changes. This is a convenience allowlist, not proof of identity or a substitute for voucher/device-binding security.", "warn") +
      '<section class="card"><form data-form="allowlist-policy"><div class="card-head"><div><h3>Allowlist policy</h3><p class="card-desc">The feature is off until explicitly enabled and applied.</p></div>' +
      statusPill(pending ? "pending apply" : (data.enabled ? "enabled" : "disabled")) + '</div><div class="form-grid"><div class="field full"><label class="check-label"><input name="allowlist_enabled" type="checkbox"' +
      (data.enabled ? " checked" : "") + '> Enable persistent MAC allowlist</label></div></div><div class="form-actions"><button class="btn primary" type="submit">Save allowlist policy</button></div></form></section>' +
      entryForm +
      '<section class="card" style="margin-top:16px"><div class="card-head"><div><h3>Saved devices</h3><p class="card-desc">A zero value inherits the OpenNDS gateway default.</p></div><span class="pill">' +
      devices.length + " / " + esc(data.max_devices || 32) + " devices</span></div>" +
      (rows ? '<div class="table-wrap"><table><thead><tr><th>Device</th><th>Entry</th><th>Session timeout</th><th>Upload / download rate</th><th>Upload / download quota per session</th><th>Actions</th></tr></thead><tbody>' + rows + "</tbody></table></div>" :
      '<div class="empty">No devices are on the allowlist. The normal voucher portal remains in effect.</div>') +
      "</section>";
  }

  function renderAudit() {
    const rows = (state.audit || []).slice().reverse().map(event =>
      "<tr><td>" + esc(dateTime(event.timestamp)) + "</td><td>" + statusPill(event.action) +
      '</td><td>#' + esc(event.voucher_id) + '</td><td><span class="mono">' + esc(event.event_id || "legacy") +
      "</span></td><td>" + (event.after ? '<details><summary class="subtle">View snapshot</summary><pre class="json">' + esc(JSON.stringify(event.after, null, 2)) + "</pre></details>" : "—") + "</td></tr>"
    ).join("");
    return pageIntro("Voucher audit", "Append-only event history with SHA-256 chain verification.",
      button("Verify integrity", "verify-audit", "primary") + button("Export JSONL", "export-audit", "soft")) +
      '<section class="card"><div class="card-head"><div><h3>Recent events</h3><p class="card-desc">Showing the latest 100 records from the protected ledger.</p></div><span class="pill">' + (state.audit || []).length + " events</span></div>" +
      (rows ? '<div class="table-wrap"><table><thead><tr><th>Time</th><th>Action</th><th>Voucher</th><th>Event ID</th><th>Details</th></tr></thead><tbody>' + rows + "</tbody></table></div>" :
      '<div class="empty">No voucher audit events recorded yet.</div>') + "</section>";
  }

  function renderProviderPass() {
    const rows = (state.providerHistory || []).slice().reverse().map(event =>
      "<tr><td>" + esc(dateTime(event.timestamp)) + "</td><td>" + statusPill(event.action) +
      "</td><td>#" + esc(event.claim_number) + "</td><td>" + esc(event.duration_minutes || 0) + " min</td><td>" +
      esc(event.data_limit_mb || 0) + " MB</td><td>" + esc(event.renewal_policy || "—") + "</td></tr>"
    ).join("");
    return pageIntro("Provider Pass history", "Read-only claim ledger with integrity verification.",
      button("Verify integrity", "verify-provider", "primary") + button("Export JSONL", "export-provider", "soft")) +
      '<section class="card"><div class="card-head"><div><h3>Recent claims</h3><p class="card-desc">Showing the latest 100 entries.</p></div><span class="pill">' + (state.providerHistory || []).length + " events</span></div>" +
      (rows ? '<div class="table-wrap"><table><thead><tr><th>Time</th><th>Action</th><th>Claim</th><th>Duration</th><th>Data limit</th><th>Renewal</th></tr></thead><tbody>' + rows + "</tbody></table></div>" :
      '<div class="empty">No Provider Pass history found.</div>') + "</section>";
  }

  function providerStatusCard(title, status) {
    if (!status) return '<section class="card"><h3>' + esc(title) + '</h3><p class="subtle">Status unavailable.</p></section>';
    return '<section class="card"><div class="card-head"><h3>' + esc(title) + '</h3>' + statusPill(status.enabled ? "enabled" : "disabled") + "</div>" +
      '<div class="kv-list">' +
      '<div class="kv"><span>Configured</span><strong>' + (status.configured ? "Yes" : "No") + "</strong></div>" +
      '<div class="kv"><span>Mode</span><strong>' + esc(status.mode || "Not configured") + "</strong></div>" +
      '<div class="kv"><span>Last credential test</span><strong>' + (status.last_test_ok ? "Passed" : "Not passed") + "</strong></div>" +
      '<div class="kv"><span>Sandbox acceptance</span><strong>' + (status.sandbox_test_accepted ? "Recorded" : "Not accepted") + "</strong></div>" +
      '<div class="kv"><span>Live mode test</span><strong>' + (status.live_last_test_ok ? "Passed" : "Not passed") + "</strong></div>" +
      "</div></section>";
  }


  const paymentProviderFields = {
    sslcommerz: [
      {name:"sslcommerz_store_id",label:"Store ID",secret:false},
      {name:"sslcommerz_store_password",label:"Store password",secret:true},
      {name:"sslcommerz_multi_card_name",label:"Hosted payment channel filter (optional)",secret:false,help:"Use only the exact channel names enabled for this merchant account. Leave blank for the provider default."},
      {name:"sslcommerz_checkout_mode",label:"Checkout method",input:"select",defaultValue:"hosted",options:[{value:"hosted",label:"Hosted redirect checkout"},{value:"invoice",label:"SSLCOMMERZ Invoice / QR checkout"}],help:"Invoice checkout uses the merchant-issued Invoice API refer and displays the provider-generated payment link."},
      {name:"sslcommerz_invoice_refer",label:"Invoice API refer (merchant-issued)",secret:false,help:"Enter the exact refer value issued in the SSLCOMMERZ merchant panel. Use the sandbox refer for sandbox credentials and the production refer for live credentials."},
      {name:"sslcommerz_bangla_qr_enabled",label:"Request Bangla QR",input:"checkbox",help:"Requires Invoice checkout and SSLCOMMERZ Business KAM activation for the production Store ID. A missing provider QR payload will fail closed."}
    ],
    bkash: [
      {name:"bkash_username",label:"Merchant username",secret:false},
      {name:"bkash_password",label:"Merchant password",secret:true},
      {name:"bkash_app_key",label:"App key",secret:true},
      {name:"bkash_app_secret",label:"App secret",secret:true}
    ],
    paystation: [
      {name:"paystation_merchant_id",label:"Merchant ID",secret:false},
      {name:"paystation_password",label:"Merchant password / API key",secret:true}
    ],
    shurjopay: [
      {name:"shurjopay_username",label:"Merchant username",secret:false},
      {name:"shurjopay_password",label:"Merchant password",secret:true},
      {name:"shurjopay_prefix",label:"Merchant prefix",secret:false}
    ],
    portpos: [
      {name:"portpos_app_key",label:"App key",secret:false},
      {name:"portpos_secret_key",label:"Secret key",secret:true}
    ],
    aamarpay: [
      {name:"aamarpay_store_id",label:"Store ID",secret:false},
      {name:"aamarpay_signature_key",label:"Signature key",secret:true}
    ],
    rocketbillpay: [
      {name:"rocket_biller_id",label:"DBBL-issued Biller ID",secret:false},
      {name:"rocket_api_user_id",label:"DBBL API User ID",secret:false},
      {name:"rocket_api_password",label:"DBBL API password",secret:true},
      {name:"rocket_auth_username",label:"DBBL HTTP/body authentication username",secret:false},
      {name:"rocket_auth_password",label:"DBBL HTTP/body authentication password",secret:true},
      {name:"rocket_contract_json",label:"Bank-issued API contract mapping (JSON)",secret:false,multiline:true,help:"Paste only the exact endpoint, field names, response paths and status values from DBBL's merchant integration guide. Do not include passwords, keys or tokens in this JSON."}
    ]
  };

  const paymentProviderLabels = {
    sslcommerz: "SSLCOMMERZ",
    bkash: "bKash",
    paystation: "PayStation",
    shurjopay: "shurjoPay",
    portpos: "PortPos",
    aamarpay: "aamarPay",
    rocketbillpay: "Rocket Bill Pay (TrxID verification)"
  };

  function sslCommerzEnvironmentSettings(status, mode) {
    const prefix = "sslcommerz_" + (mode === "live" ? "live" : "sandbox") + "_";
    return {
      checkoutMode: status[prefix + "checkout_mode"] || "hosted",
      banglaQREnabled: !!status[prefix + "bangla_qr_enabled"],
      invoiceReferConfigured: !!status[prefix + "invoice_refer_configured"],
      multiCardName: status[prefix + "multi_card_name"] || ""
    };
  }

  function syncSSLCommerzEnvironmentFields(form, status) {
    const settings = sslCommerzEnvironmentSettings(status, form.elements.mode.value);
    const checkout = form.elements.namedItem("sslcommerz_checkout_mode");
    const banglaQR = form.elements.namedItem("sslcommerz_bangla_qr_enabled");
    const channel = form.elements.namedItem("sslcommerz_multi_card_name");
    const refer = form.elements.namedItem("sslcommerz_invoice_refer");
    const acceptance = form.querySelector("[data-sandbox-acceptance]");
    const accepted = form.elements.namedItem("sandbox_test_accepted");
    if (checkout) checkout.value = settings.checkoutMode;
    if (banglaQR) banglaQR.checked = settings.banglaQREnabled;
    if (channel) channel.value = settings.multiCardName;
    if (refer) refer.placeholder = settings.invoiceReferConfigured
      ? "Saved for this environment; leave blank to keep it"
      : "Enter the merchant-issued refer for this environment";
    if (acceptance) acceptance.hidden = form.elements.mode.value !== "sandbox";
    if (accepted) accepted.checked = !!status.sandbox_test_accepted;
  }

  function providerConfigurationForm(status) {
    const provider = String(status && status.provider || "");
    const fields = paymentProviderFields[provider];
    if (!fields) return "";
    const mode = status.mode === "live" ? "live" : "sandbox";
    const sslSettings = provider === "sslcommerz"
      ? sslCommerzEnvironmentSettings(status, mode) : null;
    const fieldHTML = fields.map(field => {
      const id = 'pay-' + esc(provider) + '-' + esc(field.name);
      let control;
      if (field.multiline) {
        control = '<textarea id="' + id + '" name="' + esc(field.name) + '" data-credential-field="1" rows="8" spellcheck="false" placeholder="Leave blank to keep the saved profile"></textarea>';
      } else if (field.input === "select") {
        const selected = field.name === "sslcommerz_checkout_mode"
          ? (sslSettings ? sslSettings.checkoutMode : (field.defaultValue || "hosted"))
          : (field.defaultValue || "");
        control = '<select id="' + id + '" name="' + esc(field.name) + '" data-credential-field="1">' +
          field.options.map(option => '<option value="' + esc(option.value) + '"' + (selected === option.value ? " selected" : "") + '>' + esc(option.label) + '</option>').join("") +
          '</select>';
      } else if (field.input === "checkbox") {
        const checked = field.name === "sslcommerz_bangla_qr_enabled" && !!(sslSettings && sslSettings.banglaQREnabled);
        control = '<label class="check-row" for="' + id + '"><input id="' + id + '" name="' + esc(field.name) + '" data-credential-field="1" type="checkbox"' + (checked ? " checked" : "") + '> ' + esc(field.label) + '</label>';
      } else {
        const currentValue = field.name === "sslcommerz_multi_card_name" && sslSettings
          ? sslSettings.multiCardName : "";
        const placeholder = field.name === "sslcommerz_invoice_refer" && sslSettings && sslSettings.invoiceReferConfigured
          ? "Saved for this environment; leave blank to keep it"
          : (field.name === "sslcommerz_invoice_refer" ? "Enter the merchant-issued refer for this environment" : "Leave blank to keep the saved value");
        control = '<input id="' + id + '" name="' + esc(field.name) + '" data-credential-field="1" type="' +
          (field.secret ? "password" : "text") + '" autocomplete="new-password" autocapitalize="off" spellcheck="false" value="' +
          esc(currentValue) + '" placeholder="' + esc(placeholder) + '">';
      }
      return '<div class="field' + (field.multiline || field.input === "checkbox" ? ' full' : '') + '">' +
        (field.input === "checkbox" ? "" : '<label for="' + id + '">' + esc(field.label) + '</label>') +
        control + (field.help ? '<small class="subtle">' + esc(field.help) + '</small>' : "") + '</div>';
    }).join("");
    return '<details class="card payment-provider-card"><summary><strong>' + esc(paymentProviderLabels[provider]) + '</strong> ' +
      statusPill(status.enabled ? "enabled" : "disabled") + ' <span class="table-secondary">Sandbox: ' +
      (status.sandbox_configured ? (status.sandbox_last_test_ok ? "tested" : "configured") : "not configured") +
      ' · Live: ' + (status.live_configured ? (status.live_last_test_ok ? "tested" : "configured") : "not configured") +
      '</span></summary>' +
      '<div class="kv-list" style="margin:12px 0">' +
        '<div class="kv"><span>Selected mode</span><strong>' + esc(status.mode || "sandbox") + '</strong></div>' +
        '<div class="kv"><span>Last selected-mode credential test</span><strong>' + (status.last_test_ok ? "Passed" : "Not passed") + '</strong></div>' +
        '<div class="kv"><span>Sandbox checkout accepted</span><strong>' + (status.sandbox_test_accepted ? "Yes" : "No") + '</strong></div>' +
        '<div class="kv"><span>Live credential test</span><strong>' + (status.live_last_test_ok ? "Passed" : "Not passed") + '</strong></div>' +
        (provider === "sslcommerz" ? '<div class="kv"><span>Invoice / QR mode</span><strong>' + esc(status.sslcommerz_checkout_mode || "hosted") + (status.sslcommerz_bangla_qr_enabled ? " · Bangla QR requested" : "") + '</strong></div><div class="kv"><span>Invoice refer</span><strong>' + (status.sslcommerz_invoice_refer_configured ? "Configured" : "Not configured") + '</strong></div>' : '') +
      '</div>' +
      '<form data-form="provider-config" data-provider="' + esc(provider) + '">' +
        '<div class="form-grid">' +
          '<div class="field"><label>Environment</label><select name="mode"><option value="sandbox"' + (mode === "sandbox" ? " selected" : "") + '>Sandbox / test</option><option value="live"' + (mode === "live" ? " selected" : "") + '>Live / production</option></select></div>' +
          '<div class="field"><label class="check-row"><input type="checkbox" name="enabled"' + (status.enabled ? " checked" : "") + '> Enable this provider in the selected environment</label><small class="subtle">Live activation is blocked until the current sandbox credentials have an accepted, broker-verified sandbox checkout.</small></div>' +
          fieldHTML +
        '</div>' +
        '<div data-sandbox-acceptance style="margin:12px 0"' + (mode === "sandbox" ? "" : " hidden") + '><label class="check-row"><input type="checkbox" name="sandbox_test_accepted"' +
          (status.sandbox_test_accepted ? " checked" : "") +
          '> Record sandbox acceptance after completing a real provider sandbox checkout and checking the verified order in OpenLink.</label></div>' +
        '<p class="subtle">Secret fields are write-only. Blank fields preserve existing credentials. Changing sandbox credentials clears prior acceptance; the broker checks the sandbox proof order rather than trusting this checkbox alone.</p>' +
        '<div class="form-actions"><button class="btn primary" type="submit">Save and test ' + esc(paymentProviderLabels[provider]) + '</button></div>' +
      '</form></details>';
  }

  function brokerConnectionForm(broker) {
    const configured = !!(broker && broker.configured);
    const secure = window.location.protocol === "https:";
    return '<section class="card"><div class="card-head"><div><h3>Hosted broker connection</h3><p class="card-desc">Connect this router to the owner-operated HTTPS payment broker.</p></div>' +
      statusPill(configured ? "configured" : "not configured") + '</div>' +
      (!secure ? notice("Open the administrator panel through its configured HTTPS address before saving broker or merchant credentials. The API rejects credential changes over plain HTTP.", "warn") : "") +
      '<form data-form="broker-config"><div class="form-grid">' +
        '<div class="field"><label for="payment-broker-url">Broker HTTPS origin</label><input id="payment-broker-url" name="url" type="url" required value="' + esc(broker && broker.url || "") + '" placeholder="https://payments.example.com" autocomplete="url"></div>' +
        '<div class="field"><label for="payment-broker-site">Site ID</label><input id="payment-broker-site" name="site_id" type="text" required maxlength="64" value="' + esc(broker && broker.site_id || "") + '" placeholder="mir3-lab" autocomplete="off"></div>' +
        '<div class="field full"><label for="payment-broker-key">Site HMAC key (hex, 32–128 random bytes)</label><input id="payment-broker-key" name="site_key_hex" type="password" inputmode="text" autocomplete="new-password" autocapitalize="off" spellcheck="false" placeholder="' + (configured ? "Leave blank to keep the current key" : "Paste the same random hex key configured on the broker") + '"></div>' +
      '</div><p class="subtle">The same site ID and key must be configured on the hosted broker as OPENLINK_SITE_KEYS. The key is never returned by the router API. Keep it in a protected password manager; do not put it in GitHub, source files, CI variables shared with pull requests, or this chat.</p>' +
      '<div class="form-actions"><button class="btn primary" type="submit">Save broker connection</button></div></form></section>';
  }

  function renderPayments() {
    const plans = state.paymentPlans || [];
    const orders = (state.paymentOrders || []).slice().sort((a, b) => new Date(b.created_at) - new Date(a.created_at));
    const planRows = plans.map(p =>
      "<tr><td><span class=\"table-primary\">" + esc(p.name) + '</span><span class="table-secondary">' + esc(p.id) + "</span></td><td>" + esc(p.provider) +
      "</td><td>" + esc(moneyMinor(p.amount_minor)) + "</td><td>" + statusPill(p.enabled ? "enabled" : "disabled") +
      "</td><td>" + esc(p.voucher_spec && p.voucher_spec.duration_minutes || 0) + " min</td></tr>"
    ).join("");
    const orderRows = orders.map(o => {
      const reconcile = o.provider === "rocketbillpay" && o.status === "awaiting_payment"
        ? button("Reconcile TrxID", "payment-order-reconcile", "soft", 'data-id="' + esc(o.id) + '"')
        : "—";
      return "<tr><td><span class=\"mono\">" + esc(String(o.id || "").slice(-10)) + '</span><span class="table-secondary">' + esc(dateTime(o.created_at)) + "</span></td><td>" +
        esc(o.provider) + (o.payment_channel ? '<span class="table-secondary">' + esc(o.payment_channel) + "</span>" : "") +
        "</td><td>" + esc(moneyMinor(o.amount_minor)) + "</td><td>" + statusPill(o.status) + "</td><td>" + statusPill(o.refund_status || "not requested") +
        "</td><td>" + (o.voucher_id ? "#" + esc(o.voucher_id) : "—") + "</td><td>" + reconcile + "</td></tr>";
    }).join("");
    const caps = state.providerCapabilities || {};
    const providerStates = state.providerStatus && state.providerStatus.providers || [];
    const broker = state.brokerStatus || {};
    return pageIntro("Payments", "Inspect provider capabilities, plans and stored order status.",
      button("Refresh", "refresh-page", "primary")) +
      notice("Only an authorised business owner should enter merchant credentials or enable live charging. Credentials are submitted over same-origin HTTPS and stored encrypted by the hosted broker; they are never displayed again. A provider channel label is not proof of settlement.", "warn") +
      '<p class="subtle"><a href="/admin/payment-plans.html">Configure hosted payment plans and manual request channels</a></p>' +
      '<div class="grid three-col">' +
        '<section class="card"><div class="card-head"><h3>Hosted broker</h3>' + statusPill(broker.configured ? "configured" : "not configured") + "</div><div class=\"kv-list\">" +
          '<div class="kv"><span>Broker URL</span><strong>' + esc(broker.url || "Not configured") + "</strong></div>" +
          '<div class="kv"><span>Site ID</span><strong>' + esc(broker.site_id || "—") + "</strong></div>" +
        "</div></section>" +
        '<section class="card"><div class="card-head"><h3>Provider capabilities</h3>' + statusPill(caps.reachable ? "reachable" : "unavailable") + "</div><p class=\"subtle\">" +
          (Array.isArray(caps.providers) && caps.providers.length ? caps.providers.map(esc).join(", ") : "No provider capabilities reported") + "</p></section>" +
        '<section class="card"><div class="card-head"><h3>Provider status</h3><span class="pill info">' + providerStates.length + " records</span></div><div class=\"kv-list\">" +
          providerStates.map(p => '<div class="kv"><span>' + esc(p.provider) + "</span><strong>" + (p.enabled ? "Enabled" : "Disabled") + " · " + (p.last_test_ok ? "Test passed" : "Not tested") + "</strong></div>").join("") +
        "</div></section></div>" +
      '<div class="grid two-col" style="margin-top:16px">' +
        '<section class="card"><div class="card-head"><h3>Payment plans</h3><span class="pill">' + plans.length + " plans</span></div>" +
          (planRows ? '<div class="table-wrap"><table><thead><tr><th>Plan</th><th>Provider</th><th>Amount</th><th>State</th><th>Voucher duration</th></tr></thead><tbody>' + planRows + "</tbody></table></div>" : '<div class="empty">No payment plans configured.</div>') +
        "</section>" +
        '<section class="card"><div class="card-head"><h3>Provider status</h3><span class="pill info">' + providerStates.length + ' records</span></div>' +
          (providerStates.map(p => '<div style="margin-bottom:14px">' + providerStatusCard(p.provider, p) + "</div>").join("") || '<div class="empty">Provider status unavailable.</div>') +
        "</section></div>" +
      brokerConnectionForm(broker) +
      '<section class="card" style="margin-top:16px"><div class="card-head"><div><h3>Manual payment archive backup</h3><p class="card-desc">Replicate an encrypted archive snapshot to the owner-operated broker, or preview a remote restore before applying it.</p></div><span class="pill info">AES-256-GCM</span></div>' +
        '<p class="subtle">The broker stores ciphertext only. The router encrypts and decrypts with a key derived from the site HMAC key. Keep that key protected; rotating it makes historical snapshots unreadable unless you retain the old key.</p>' +
        '<div class="form-actions"><button class="btn primary" data-action="manual-payment-backup">Back up archive now</button><button class="btn soft" data-action="manual-payment-restore">Preview remote restore</button></div>' +
      '</section>' +
      '<section class="card" style="margin-top:16px"><div class="card-head"><div><h3>Merchant credentials and activation</h3><p class="card-desc">Separate sandbox and live credentials. Fields are write-only; blank values preserve the saved secret.</p></div><span class="pill info">7 provider routes</span></div>' +
        (!caps.reachable ? notice("The hosted broker is not reachable. Configure and verify the broker connection first.", "warn") : "") +
        (providerStates.map(p => providerConfigurationForm(p)).join("") || '<div class="empty">Provider configuration status is unavailable.</div>') +
      '</section>' +
      notice("Rocket Bill Pay is a separate TrxID-verification route: customers pay the displayed Biller ID, bill number and exact BDT amount in Rocket, then submit the TrxID for authenticated DBBL verification. It is not the merchant-present Rocket flow or an aggregator wallet channel. The DBBL-issued contract profile and a verified sandbox payment are required before live activation. Direct Nagad remains unavailable pending its own merchant API contract. Manual MFS transfer instructions remain separate; never collect wallet PINs or OTPs.", "info") +
      '<section class="card" style="margin-top:16px"><div class="card-head"><div><h3>Payment orders</h3><p class="card-desc">Provider-reported state stored by the broker. Voucher face value is not collected revenue.</p></div><span class="pill">' + orders.length + " orders</span></div>" +
        (orderRows ? '<div class="table-wrap"><table><thead><tr><th>Order</th><th>Provider / channel</th><th>Amount</th><th>Payment</th><th>Refund</th><th>Voucher</th><th>Action</th></tr></thead><tbody>' + orderRows + "</tbody></table></div>" : '<div class="empty">No payment orders found.</div>') +
      "</section>";
  }





  function renderDataReports() {
    const data = state.reports || {};
    const lifetime = Array.isArray(data.top_lifetime_voucher_usage) ? data.top_lifetime_voucher_usage : [];
    const periods = Array.isArray(data.current_period_voucher_usage) ? data.current_period_voucher_usage : [];
    const lifetimeRows = lifetime.map(item =>
      "<tr><td><span class=\"table-primary\">" + esc(item.plan_name || "Voucher") + "</span><span class=\"table-secondary\">ID #" + esc(item.voucher_id) + "</span></td>" +
      "<td>" + esc(bytes(item.usage_bytes)) + "</td><td>" + esc(bytes(item.limit_bytes)) + "</td>" +
      "<td>" + esc(number(item.usage_percent).toFixed(1)) + "%</td><td>" + statusPill(item.used ? "redeemed" : "unused") + "</td></tr>"
    ).join("");
    const periodRows = periods.map(item => {
      const daily = item.daily_period ?
        "<div><strong>" + esc(item.daily_period) + "</strong><span class=\"table-secondary\">↑ " + esc(bytes(item.daily_upload_used_bytes)) +
        " used / " + esc(bytes(item.daily_upload_reserved_bytes)) + " reserved</span><span class=\"table-secondary\">↓ " +
        esc(bytes(item.daily_download_used_bytes)) + " used / " + esc(bytes(item.daily_download_reserved_bytes)) + " reserved</span></div>" : "—";
      const monthly = item.monthly_period ?
        "<div><strong>" + esc(item.monthly_period) + "</strong><span class=\"table-secondary\">↑ " + esc(bytes(item.monthly_upload_used_bytes)) +
        " used / " + esc(bytes(item.monthly_upload_reserved_bytes)) + " reserved</span><span class=\"table-secondary\">↓ " +
        esc(bytes(item.monthly_download_used_bytes)) + " used / " + esc(bytes(item.monthly_download_reserved_bytes)) + " reserved</span></div>" : "—";
      return "<tr><td><span class=\"table-primary\">" + esc(item.plan_name || "Voucher") + "</span><span class=\"table-secondary\">ID #" + esc(item.voucher_id) + "</span></td>" +
        "<td>" + esc(item.timezone) + "</td><td>" + daily + "</td><td>" + monthly + "</td></tr>";
    }).join("");
    return pageIntro("Data & reports", "Voucher quota records only. Refresh to request the latest persisted accounting snapshot.",
      button("Refresh report", "refresh-page", "primary")) +
      '<div class="grid metrics-grid">' +
        metric("Voucher records", number(data.voucher_record_count), "All stored voucher records", "▤") +
        metric("Lifetime tracked", number(data.lifetime_tracked_voucher_count), "Only vouchers with a configured lifetime quota", "▥") +
        metric("Lifetime recorded", bytes(data.lifetime_tracked_bytes), "Combined nftables quota counters", "↓", "var(--teal-soft)") +
        metric("Daily / monthly policies", number(data.daily_tracked_voucher_count) + " / " + number(data.monthly_tracked_voucher_count), "Vouchers with recurring directional limits", "◷") +
      "</div>" +
      '<p class="subtle">Snapshot: ' + esc(dateTime(data.captured_at)) + ' · Source: ' + esc(data.source || "unavailable") + "</p>" +
      notice("Lifetime bytes are shown only for vouchers with a configured lifetime quota counter. Unlimited vouchers are not treated as zero-usage vouchers.", "info") +
      '<section class="card"><div class="card-head"><div><h3>Top lifetime voucher usage</h3><p class="card-desc">Combined upload and download bytes recorded by each voucher nftables quota object.</p></div><span class="pill">' + lifetime.length + " rows</span></div>" +
      (lifetimeRows ? '<div class="table-wrap"><table><thead><tr><th>Voucher plan</th><th>Recorded usage</th><th>Lifetime limit</th><th>Used</th><th>Voucher state</th></tr></thead><tbody>' + lifetimeRows + "</tbody></table></div>" :
        '<div class="empty"><strong>No lifetime quota counters</strong><span>No vouchers with a configured lifetime data limit have recorded usage yet.</span></div>') +
      "</section>" +
      '<section class="card" style="margin-top:16px"><div class="card-head"><div><h3>Current daily and monthly quota usage</h3><p class="card-desc">Per-voucher local calendar periods, upload and download accounted separately.</p></div><span class="pill">' + periods.length + " rows</span></div>" +
      (data.period_usage_available === false ? notice(data.period_usage_reason || "Recurring quota ledger is unavailable.", "warn") :
        (periodRows ? '<div class="table-wrap"><table><thead><tr><th>Voucher plan</th><th>Timezone</th><th>Daily period</th><th>Monthly period</th></tr></thead><tbody>' + periodRows + "</tbody></table></div>" :
          '<div class="empty"><strong>No recurring quota usage</strong><span>Daily/monthly figures appear for vouchers with those limits configured.</span></div>')) +
      '<p class="subtle">“Used” is settled from OpenNDS deauthentication byte counters. “Reserved” is quota allocated to active sessions and is shown separately, not added to settled consumption. Values are voucher-level, not per-device rankings or router-wide traffic.</p>' +
      "</section>";
  }

  function renderTelegram() {
    const data = state.telegram || { enabled: false, connected: false, admin_count: 0, remote_admin_enabled: false, control_admin_count: 0, commands: [] };
    const enabled = !!data.enabled;
    const connected = !!data.connected;
    const remoteWritesEnabled = !!data.remote_admin_enabled;
    const lastPoll = data.last_poll_at ? dateTime(data.last_poll_at) : "No successful poll yet";
    const commands = Array.isArray(data.commands) ? data.commands : [];
    const descriptions = {
      "/help": "Command list and capability boundaries",
      "/stats": "Voucher, allowed/blocked and OpenNDS count summary",
      "/online": "Current OpenNDS client snapshot, including IP addresses",
      "/list": "Alias for the current user/session list",
      "/users": "Current sessions and verified voucher/allowlist associations",
      "/voucher": "Alias for voucher metadata without redeemable codes",
      "/vouchers": "Voucher status metadata only; redeemable codes are never returned",
      "/banned": "Saved denylist and current guest-bridge enforcement verification",
      "/speed": "Read current session rate/quota policy; no changes",
      "/top": "Daily settled voucher quota usage; not a per-device ranking",
      "/log": "Latest redacted local event messages",
      "/panel": "Show this Telegram account's panel-control permission and command guide",
      "/get": "Read an allowlisted OpenLink admin-panel resource",
      "/post": "Prepare a validated panel mutation; does not execute it",
      "/confirm": "Execute your own prepared action once using its one-time code",
      "/cancel": "Discard your own pending action"
    };
    return pageIntro("Telegram remote administration", "Outbound HTTPS Bot API polling for OpenLink hotspot administration. No public IP or inbound router-management listener is required.",
      button("Refresh status", "refresh-page", "soft")) +
      '<div class="grid metrics-grid">' +
        metric("Remote client", enabled ? "Enabled" : "Disabled", "Configured locally on the router", "◌") +
        metric("Connection", connected ? "Connected" : "Not connected", connected ? "Last poll succeeded" : "No recent successful poll", "↗", connected ? "var(--teal-soft)" : "var(--amber-soft)") +
        metric("Monitoring admins", number(data.admin_count), "Numeric IDs allowed for private-chat monitoring", "♙") +
        metric("Remote writes", remoteWritesEnabled ? "Enabled" : "Disabled", remoteWritesEnabled ? "Only separately allowlisted control admins" : "Disabled by default", "⌘", remoteWritesEnabled ? "var(--teal-soft)" : "var(--amber-soft)") +
        metric("Control admins", number(data.control_admin_count), "Configured IDs with mutation permission", "◆") +
      "</div>" +
      (data.last_error ? notice(data.last_error, "warn") : "") +
      '<section class="card"><div class="card-head"><div><h3>Read-only and remote-control command set</h3><p class="card-desc">Only private chats from explicitly allowlisted numeric administrator IDs are accepted. Remote writes require a second, smaller control-admin allowlist. Groups, forwarded messages and unknown users are ignored.</p></div><span class="pill">' + commands.length + " commands</span></div>" +
      (commands.length ? '<div class="kv-list">' + commands.map(command =>
        '<div class="kv"><strong class="mono">' + esc(command) + "</strong><span>" + esc(descriptions[command] || "OpenLink administrator command") + "</span></div>").join("") + "</div>" : '<div class="empty">No commands are active.</div>') +
      '<div class="kv-list" style="margin-top:14px">' +
        '<div class="kv"><span>Last successful poll</span><strong>' + esc(lastPoll) + "</strong></div>" +
        '<div class="kv"><span>Transport</span><strong>Outbound HTTPS long polling</strong></div>' +
        '<div class="kv"><span>Inbound listener / public IP</span><strong>Not required</strong></div>' +
      "</div></section>" +
      notice("To configure monitoring, create /etc/openlink/telegram-bot.json as a root-owned mode-0600 file with enabled=true, the bot token and admin_user_ids. To enable remote writes, also add remote_admin_enabled=true and control_admin_user_ids containing only trusted numeric IDs already present in admin_user_ids. Keep the bot token private and restart the OpenLink voucher service after editing the file; the token is never shown by this page.", "info") +
      notice("Every mutating /post operation is preview-only until the same private-chat administrator sends /confirm with its one-time code. Prepared changes expire after 90 seconds. This controls allowlisted OpenLink panel functions; it does not provide shell/exec, SSH or password changes, Wi-Fi/WAN/LAN/DHCP/DNS management, firmware, reboot, payment refunds, merchant credentials or unattended manual-payment approval.", "warn") +
      '<p class="subtle">Read-only commands remain available to monitoring admins. Remote writes are granted only to IDs in both allowlists. Local hotspot service and local admin access remain independent of Telegram availability.</p>';
  }

  function renderNotifications() {
    const data = state.notifications || { notifications: [], unread_count: 0, max_entries: 200 };
    const items = Array.isArray(data.notifications) ? data.notifications : [];
    const rows = items.map(item => {
      const tone = item.severity === "warning" ? "warn" : (item.severity === "error" ? "bad" : "info");
      const device = item.mac ? '<div class="table-secondary mono">' + esc(item.mac) + (item.ip ? " · " + esc(item.ip) : "") + "</div>" : "";
      return '<article class="notification-item ' + (item.read ? "read" : "unread") + '">' +
        '<div class="notification-top"><div><span class="pill ' + tone + '">' + esc(item.type.replaceAll("_", " ")) + "</span>" +
        (item.read ? "" : '<span class="pill info">Unread</span>') + "</div>" +
        '<time class="subtle">' + esc(dateTime(item.created_at)) + "</time></div>" +
        '<p class="notification-message">' + esc(item.message) + "</p>" + device +
        '<div class="notification-bottom"><span class="subtle">Source: ' + esc(item.source) + "</span>" +
        (item.read ? "" : '<button class="btn small" data-action="notification-ack" data-id="' + esc(item.id) + '" type="button">Mark read</button>') +
        "</div></article>";
    }).join("");
    return pageIntro("Notifications", "Local operational events. Clearing this feed does not delete voucher or security audit history.",
      button("Refresh", "refresh-page", "soft")) +
      '<div class="grid metrics-grid">' +
        metric("Unread", number(data.unread_count), "New local events", "♢", "var(--amber-soft)") +
        metric("Stored", items.length, "Maximum " + number(data.max_entries || 200) + " feed entries", "▤") +
      "</div>" +
      '<section class="card"><div class="card-head"><div><h3>Event feed</h3><p class="card-desc">Events are generated from successful local snapshots and administrator policy actions.</p></div>' +
      '<div class="action-cell"><button class="btn small" data-action="notifications-ack-all" type="button" ' + (number(data.unread_count) ? "" : "disabled") + '>Mark all read</button>' +
      '<button class="btn small danger" data-action="notifications-clear" type="button" ' + (items.length ? "" : "disabled") + '>Clear feed</button></div></div>' +
      (rows ? '<div class="notification-list">' + rows + "</div>" :
        '<div class="empty"><strong>No notifications</strong><span>New OpenNDS device changes and local admin policy actions will appear here.</span></div>') +
      '<p class="subtle" style="margin-top:12px">Connection changes are detected when OpenLink obtains a fresh OpenNDS snapshot. There is no router-side polling daemon. Payment references are not treated as verified-payment notifications.</p>' +
      "</section>";
  }

  function renderSystem() {
    const data = state.system || {};
    const router = data.router || {};
    const management = data.management || {};
    const traffic = data.traffic || {};
    const info = [
      ["Hostname", router.hostname],
      ["Model", router.model],
      ["Board", router.board_name],
      ["Firmware", router.firmware],
      ["Firmware release", router.firmware_version],
      ["Kernel", router.kernel_version],
      ["Uptime", router.uptime_seconds ? duration(router.uptime_seconds) : "Unavailable"]
    ];
    const infoRows = info.map(item =>
      '<div class="kv"><span>' + esc(item[0]) + '</span><strong>' + esc(item[1] || "Unavailable") + "</strong></div>"
    ).join("");
    return pageIntro("Router profile & traffic", "Values are read locally from the router. Refresh to request a new snapshot.",
      button("Refresh snapshot", "refresh-page", "primary")) +
      '<div class="grid two-col">' +
        '<section class="card"><div class="card-head"><h3>Router identity</h3><span class="pill info">Local system</span></div><div class="kv-list">' + infoRows + "</div></section>" +
        '<section class="card"><div class="card-head"><h3>Management connection</h3><span class="pill">Request-scoped</span></div><div class="kv-list">' +
          '<div class="kv"><span>Administrator client IP</span><strong>' + esc(management.client_ip || "Unavailable") + "</strong></div>" +
          '<div class="kv"><span>Configured LAN address</span><strong>' + esc(management.lan_ip || "Unavailable") + "</strong></div>" +
          '<div class="kv"><span>Browser MAC address</span><strong>Not exposed to web browsers</strong></div>' +
        "</div><p class=\"subtle\" style=\"margin-top:12px\">The client IP comes from the direct request peer. Forwarded headers and guessed client MAC addresses are not used.</p></section>" +
      "</div>" +
      '<section class="card" style="margin-top:16px"><div class="card-head"><div><h3>OpenNDS gateway interface counters</h3><p class="card-desc">Kernel RX/TX byte counters for the configured gateway interface.</p></div>' +
        (traffic.available ? statusPill("available") : statusPill("unavailable")) + "</div>" +
        (traffic.available ?
          '<div class="grid two-col"><div class="metric-card"><div class="metric-label">Interface</div><div class="metric-value">' + esc(traffic.interface) + '</div><div class="metric-foot">OpenNDS gateway interface</div></div>' +
          '<div class="metric-card"><div class="metric-label">Last snapshot</div><div class="metric-value" style="font-size:18px">' + esc(dateTime(traffic.captured_at || data.captured_at)) + '</div><div class="metric-foot">Fetched on request</div></div>' +
          '<div class="metric-card"><div class="metric-label">RX total</div><div class="metric-value">' + esc(bytes(traffic.rx_bytes)) + '</div><div class="metric-foot">Received by this interface</div></div>' +
          '<div class="metric-card"><div class="metric-label">TX total</div><div class="metric-value">' + esc(bytes(traffic.tx_bytes)) + '</div><div class="metric-foot">Transmitted by this interface</div></div></div>' :
          notice(traffic.reason || "Gateway interface counters are unavailable.", "warn")) +
        '<p class="subtle" style="margin-top:12px">' + esc(traffic.scope || "Counters are not per-device usage.") + ' Source: ' + esc(traffic.source || "unavailable") + ".</p>" +
      "</section>";
  }


  function renderHotspotRequests() {
    const orders = (state.paymentOrders || []).slice()
      .sort((a, b) => new Date(b.created_at) - new Date(a.created_at));
    const requests = (state.manualPaymentRequests || []).slice()
      .sort((a, b) => new Date(b.created_at) - new Date(a.created_at));
    const archiveData = state.manualPaymentArchive || { requests: [], total: 0, redacted: 0 };
    const archivedRequests = (archiveData.requests || []).slice()
      .sort((a, b) => new Date(b.archived_at || b.created_at) - new Date(a.archived_at || a.created_at));
    const showingArchive = state.manualPaymentArchiveVisible === true;
    const visibleRequests = showingArchive ? archivedRequests : requests;
    const eligibleCount = requests.filter(request =>
      ["approved", "rejected", "cancelled", "expired"].includes(request.status)
    ).length;
    const rows = orders.slice(0, 30).map(order =>
      "<tr><td><span class=\"table-primary mono\">" + esc(String(order.id || "").slice(-12)) + "</span>" +
      "<span class=\"table-secondary\">" + esc(dateTime(order.created_at)) + "</span></td>" +
      "<td>" + esc(order.provider || "Provider unavailable") +
      (order.payment_channel ? '<span class="table-secondary">' + esc(order.payment_channel) + "</span>" : "") + "</td>" +
      "<td>" + esc(moneyMinor(order.amount_minor)) + "</td>" +
      "<td>" + statusPill(order.status || "unknown") + "</td>" +
      "<td>" + statusPill(order.refund_status || "not requested") + "</td>" +
      "<td>" + (order.voucher_id ? "Voucher #" + esc(order.voucher_id) : "—") + "</td></tr>"
    ).join("");
    const manualRows = visibleRequests.slice(0, 100).map(request => {
      let actions = "";
      if (!showingArchive && request.status === "pending") {
        actions += button("Move to review", "manual-payment-review", "soft small", 'data-id="' + esc(request.id) + '"');
        actions += button("Approve after verification", "manual-payment-approve", "primary small", 'data-id="' + esc(request.id) + '"');
        actions += button("Reject", "manual-payment-reject", "danger small", 'data-id="' + esc(request.id) + '"');
      } else if (!showingArchive && (request.status === "under_review" || request.status === "approving")) {
        actions += button(request.status === "approving" ? "Retry approval / reconcile" : "Approve after verification", "manual-payment-approve", "primary small", 'data-id="' + esc(request.id) + '"');
        actions += button("Reject", "manual-payment-reject", "danger small", 'data-id="' + esc(request.id) + '"');
      }
      const referenceLabel = request.pii_redacted_at
        ? "Redacted after 90-day retention"
        : (request.transaction_reference || "—");
      const payerLabel = request.pii_redacted_at ? "Personal details redacted" :
        ("Payer: " + (request.payer_phone || "—"));
      const locationLabel = request.pii_redacted_at ? "Redacted" :
        ((request.client_mac || "—") + " · " + (request.client_ip || "—"));
      const dateLabel = showingArchive ? dateTime(request.archived_at) : dateTime(request.created_at);
      return "<tr><td><span class=\"table-primary mono\">" + esc(String(request.id || "").slice(-12)) +
        "</span><span class=\"table-secondary\">" + esc(dateLabel) + "</span>" +
        (showingArchive ? '<span class="table-secondary">Archived</span>' : "") + "</td>" +
        "<td>" + esc(request.plan_name || request.plan_id) + "<span class=\"table-secondary\">" + esc(manualPaymentChannelLabelForUI(request.channel)) + "</span></td>" +
        "<td>" + esc(moneyMinor(request.amount_minor)) + "</td>" +
        "<td><span class=\"mono\">" + esc(referenceLabel) + "</span><span class=\"table-secondary\">" + esc(payerLabel) + "</span></td>" +
        "<td><span class=\"mono\">" + esc(locationLabel) + "</span></td>" +
        "<td>" + statusPill(request.status) + (request.voucher_id ? '<span class="table-secondary">Voucher #' + esc(request.voucher_id) + "</span>" : "") +
        (request.pii_redacted_at ? '<span class="table-secondary">PII redacted ' + esc(dateTime(request.pii_redacted_at)) + "</span>" : "") + "</td>" +
        "<td>" + (request.review_note ? esc(request.review_note) : "—") + "</td>" +
        "<td><div class=\"button-row\">" + actions + "</div></td></tr>";
    }).join("");
    const archiveToggle = button(
      showingArchive ? "Show active requests (" + requests.length + ")" : "View archive (" + number(archiveData.total) + ")",
      "manual-payment-archive-toggle", "soft small"
    );
    const archiveAction = !showingArchive && eligibleCount > 0
      ? button("Archive completed (" + eligibleCount + ")", "manual-payment-archive", "soft small")
      : "";
    const archiveExport = showingArchive
      ? button("Download archive JSON", "manual-payment-archive-export", "soft small")
      : "";
    const archiveContext = showingArchive
      ? notice("Archived requests are read-only. Contact details, client IP/MAC, transaction reference, cancellation hash and review note are redacted 90 days after archival. The archive retains amount, channel, plan terms, status, timestamps, voucher link and a transaction-reference digest to prevent reuse.", "info")
      : notice("Only approved, rejected, cancelled and expired requests can be archived. Pending, under-review and approval-in-progress requests remain in the active queue. Archiving preserves the record; it does not delete its audit history.", "info");
    return pageIntro("Requests", "Review customer-submitted manual payment references and provider-backed online orders.",
      button("Refresh requests", "refresh-page", "soft")) +
      notice("A manual reference is an unverified customer claim, not proof of payment. Approve only after an authorized operator has independently checked the merchant account and matched the exact amount, channel, transaction and payer. This page does not contact wallets or providers to verify manual transfers.", "warn") +
      '<section class="card"><div class="card-head"><div><h3>' + (showingArchive ? "Archived manual payment requests" : "Manual payment requests") + '</h3><p class="card-desc">' +
      (showingArchive ? "Read-only archive. Showing the latest " + archivedRequests.length + " of " + number(archiveData.total) + " archived requests." :
        "Customer submissions are stored as pending. Voucher issuance occurs only after explicit operator approval.") +
      '</p></div><div class="button-row">' + archiveToggle + archiveAction + archiveExport + '<span class="pill">' +
      (showingArchive ? number(archiveData.total) + " archived" : requests.length + " active/history") + "</span></div></div>" +
      archiveContext +
      (manualRows ? '<div class="table-wrap"><table><thead><tr><th>Request / time</th><th>Plan / channel</th><th>Amount</th><th>Reference / payer</th><th>OpenNDS client</th><th>Status</th><th>Review note</th><th>Actions</th></tr></thead><tbody>' + manualRows + "</tbody></table></div>" :
      (showingArchive ? '<div class="empty"><strong>No archived requests</strong><span>Completed requests moved from the active queue will appear here.</span></div>' :
        '<div class="empty"><strong>No manual payment requests</strong><span>Customer requests will appear here after manual payment is enabled on a plan.</span></div>')) +
      (visibleRequests.length > 100 ? '<p class="subtle">Showing the latest 100 of ' + visibleRequests.length + " returned requests.</p>" : "") +
      (showingArchive && number(archiveData.redacted) ? '<p class="subtle">' + number(archiveData.redacted) + " archived record(s) have had personal details redacted.</p>" : "") +
      "</section>" +
      '<section class="card" style="margin-top:16px"><div class="card-head"><div><h3>Provider order status</h3><p class="card-desc">State returned by the configured hosted-payment provider/broker.</p></div><span class="pill">' + orders.length + " records</span></div>" +
      (rows ? '<div class="table-wrap"><table><thead><tr><th>Order</th><th>Provider / channel</th><th>Amount</th><th>Payment state</th><th>Refund state</th><th>Voucher</th></tr></thead><tbody>' + rows + "</tbody></table></div>" :
      '<div class="empty"><strong>No provider orders</strong><span>There are no provider-backed order records.</span></div>') +
      (orders.length > 30 ? '<p class="subtle">Showing the latest 30 of ' + orders.length + " stored order records.</p>" : "") +
      "</section>";
  }

  function manualPaymentChannelLabelForUI(channel) {
    return ({ bkash: "bKash", nagad: "Nagad", rocket: "Rocket" })[String(channel || "").toLowerCase()] || String(channel || "unknown");
  }

  function renderHotspotTools() {
    const tabs = [
      ["summary", "Summary"],
      ["requests", "Requests"],
      ["users", "Users"],
      ["vouchers", "Vouchers"],
      ["blocked", "Blocked"],
      ["data", "Data"],
      ["settings", "Settings"]
    ];
    const tabbar = '<div class="hotspot-tool-tabs" role="tablist" aria-label="Hotspot Tools">' +
      tabs.map(([id, label]) =>
        '<button type="button" role="tab" aria-selected="' + (state.hotspotToolTab === id ? "true" : "false") +
        '" class="hotspot-tool-tab' + (state.hotspotToolTab === id ? " active" : "") +
        '" data-action="hotspot-tool-tab" data-tab="' + id + '">' + label + "</button>"
      ).join("") + "</div>";
    let view = "";
    switch (state.hotspotToolTab) {
      case "summary":
        view = renderDashboard();
        break;
      case "requests":
        view = renderHotspotRequests();
        break;
      case "users":
        view = notice("Per-session counters and rates come from OpenNDS. Friendly names are joined from the saved device directory; usage is session-scoped, not lifetime voucher usage.", "info") +
          renderSessions();
        break;
      case "vouchers":
        view = renderVouchers();
        break;
      case "blocked":
        view = renderBlockedDevices();
        break;
      case "data":
        view = renderDataReports();
        break;
      case "settings":
        view = renderSettings();
        break;
      default:
        view = notice("Select a Hotspot Tools section.", "warn");
    }
    return pageIntro("Hotspot Tools", "Seven views using OpenLink's existing authenticated services. No duplicate policy engine is introduced.",
      button("Back to dashboard", "hotspot-tools-back", "soft")) + tabbar + view;
  }

  function renderIdentityReviews() {
    const data = state.identityReviews || { items: [], pending_count: 0, max_records: 200 };
    const items = Array.isArray(data.items) ? data.items : [];
    const rows = items.map(item => {
      const signalSummary = [
        item.browser_signal_present ? "Browser token supplied" : "No browser token",
        item.mac ? "OpenNDS MAC observed" : "MAC unavailable"
      ].join(" · ");
      const location = [item.mac || "MAC unavailable", item.ip || "IP unavailable"].join(" · ");
      const actions = item.status === "pending" ?
        '<div class="action-cell">' +
          button("Mark inspected", "identity-review-inspect", "primary small", 'data-id="' + esc(item.id) + '"') +
          button("Dismiss", "identity-review-dismiss", "soft small", 'data-id="' + esc(item.id) + '"') +
        "</div>" : '<span class="subtle">' + esc(item.review_note || "No note recorded") + "</span>";
      return "<tr><td><strong>" + esc(item.feature.replaceAll("_", " ")) + "</strong><span class=\"table-secondary\">" +
        esc(item.reason.replaceAll("_", " ")) + "</span></td><td><span class=\"table-primary mono\">" + esc(location) +
        "</span><span class=\"table-secondary\">" + esc(signalSummary) + "</span></td><td>" +
        esc(item.policy || "unknown") + "</td><td>" + statusPill(item.status) + '<span class="table-secondary">' +
        esc(dateTime(item.created_at)) + "</span></td><td>" + actions + "</td></tr>";
    }).join("");
    return pageIntro("Device identity review",
      "Inspect failed or conflicting identity checks. Reviewing an item does not merge identities, grant a trial, redeem a voucher or change firewall access.",
      button("Refresh", "refresh-page", "soft")) +
      '<div class="grid metrics-grid">' +
        metric("Pending", number(data.pending_count), "Require operator inspection", "◎", "var(--amber-soft)") +
        metric("Stored", items.length, "Bounded local review history", "▤") +
      "</div>" +
      '<section class="card"><div class="card-head"><div><h3>Identity review queue</h3><p class="card-desc">Raw browser IDs, OTPs, phone numbers, OAuth tokens and fingerprint data are not stored in this queue.</p></div>' +
      statusPill(number(data.pending_count) ? "pending" : "clear") + "</div>" +
      (rows ? '<div class="table-wrap"><table><thead><tr><th>Request / reason</th><th>Observed guest signals</th><th>Policy</th><th>Status / time</th><th>Operator action</th></tr></thead><tbody>' + rows + "</tbody></table></div>" :
        '<div class="empty"><strong>No identity reviews</strong><span>Unresolved or conflicting identity signals will appear here for manual inspection.</span></div>') +
      '<p class="subtle" style="margin-top:12px">A manual review record is informational. The operator must inspect the customer/session context separately. The queue never silently links two identities or bypasses voucher/Free Trial limits.</p>' +
      "</section>";
  }

  function renderIdentityReviewPopup() {
    const data = state.identityReviews || {};
    const pending = number(data.pending_count);
    if (!pending || data.popup_enabled === false || state.identityReviewPopupDismissed || state.page === "identity-review") return "";
    return '<div class="review-modal-backdrop" role="presentation">' +
      '<section class="review-modal" role="alertdialog" aria-modal="true" aria-labelledby="identity-review-title">' +
        '<div class="topbar-kicker">OpenLink security review</div>' +
        '<h2 id="identity-review-title">Manual identity inspection required</h2>' +
        '<p>' + esc(pending) + ' unresolved device identity check(s) need an administrator to inspect the guest session. OpenLink did not merge conflicting signals or grant access based on an uncertain match.</p>' +
        '<div class="review-modal-actions">' +
          button("Inspect queue", "identity-review-open", "primary") +
          button("Review later", "identity-review-later", "soft") +
        "</div>" +
      "</section></div>";
  }

  function updateIdentityReviewChrome(previousPending) {
    const data = state.identityReviews || {};
    const pending = number(data.pending_count);
    const nav = root.querySelector('[data-nav="identity-review"]');
    if (nav) {
      let badge = nav.querySelector(".nav-count");
      if (pending > 0) {
        if (!badge) {
          badge = document.createElement("span");
          badge.className = "nav-count";
          nav.appendChild(badge);
        }
        badge.textContent = String(pending);
      } else if (badge) {
        badge.remove();
      }
    }

    if (pending > number(previousPending)) {
      state.identityReviewPopupDismissed = false;
    }
    const modal = root.querySelector(".review-modal-backdrop");
    const shouldShow = pending > 0 &&
      data.popup_enabled !== false &&
      !state.identityReviewPopupDismissed &&
      state.page !== "identity-review";
    if (shouldShow && !modal) {
      root.insertAdjacentHTML("beforeend", renderIdentityReviewPopup());
    } else if (!shouldShow && modal) {
      modal.remove();
    }
  }

  function stopIdentityReviewPolling() {
    if (state.identityReviewTimer !== null) {
      window.clearInterval(state.identityReviewTimer);
      state.identityReviewTimer = null;
    }
    state.identityReviewPolling = false;
  }

  function startIdentityReviewPolling() {
    if (state.identityReviewTimer !== null) return;
    state.identityReviewTimer = window.setInterval(async () => {
      if (!state.authenticated || document.hidden || state.identityReviewPolling) return;
      state.identityReviewPolling = true;
      const previousPending = number(state.identityReviews && state.identityReviews.pending_count);
      try {
        state.identityReviews = await api("/admin/device-identity/reviews");
        updateIdentityReviewChrome(previousPending);
      } catch (_) {
        // Temporary admin API/network failures do not interrupt the current view.
      } finally {
        state.identityReviewPolling = false;
      }
    }, 30000);
  }

  function renderSettings() {
    const s = state.settings || {};
    return pageIntro("Settings", "Brand presentation and administrator account controls.") +
      '<div class="grid two-col">' +
        '<section class="card"><div class="card-head"><h3>Portal appearance</h3></div>' +
          '<form data-form="settings"><div class="form-grid">' +
            '<div class="field full"><label for="brand-name">Brand name</label><input id="brand-name" name="brand_name" maxlength="128" value="' + esc(s.brand_name || "OpenLink") + '" required></div>' +
            '<div class="field full"><label for="portal-theme">Captive portal theme</label><select id="portal-theme" name="active_theme">' +
              ["default", "modern", "corporate", "music"].map(t => '<option value="' + t + '"' + ((s.active_theme || "default") === t ? " selected" : "") + ">" + t + "</option>").join("") +
            "</select></div>" +
          '</div><div class="form-actions"><button class="btn primary" type="submit">Save appearance</button></div></form>' +
          '<p class="subtle">Voucher prices use BDT; the backend enforces this accounting unit.</p>' +
        "</section>" +
        '<section class="card"><div class="card-head"><h3>Administrator password</h3></div>' +
          '<form data-form="password"><div class="form-grid">' +
            '<div class="field full"><label for="old-password">Current password</label><input id="old-password" name="old_password" type="password" autocomplete="current-password" required></div>' +
            '<div class="field full"><label for="new-password">New password</label><input id="new-password" name="new_password" type="password" minlength="12" autocomplete="new-password" required></div>' +
            '<div class="field full"><label for="confirm-password">Confirm new password</label><input id="confirm-password" name="confirm_password" type="password" minlength="12" autocomplete="new-password" required></div>' +
          '</div><div class="form-actions"><button class="btn primary" type="submit">Change password</button></div></form>' +
        "</section>" +
      '</div><section class="card" style="margin-top:16px"><div class="card-head"><h3>Management security</h3>' + statusPill("restricted") + "</div>" +
        '<div class="kv-list">' +
          '<div class="kv"><span>Administrator HTTPS</span><strong>Configured through protected LuCI settings</strong></div>' +
          '<div class="kv"><span>Guest network isolation</span><strong>Enforced by existing OpenLink/OpenNDS network policy</strong></div>' +
          '<div class="kv"><span>Provider credentials</span><strong>Never returned to this browser or stored in local storage</strong></div>' +
        "</div><p class=\"subtle\" style=\"margin-top:12px\">For HTTPS certificates and broker/provider credential operations, use the documented protected maintenance process with an authorised adult/business representative. Do not paste private keys or merchant credentials into support chats.</p></section>";
  }

  function render() {
    if (!state.authenticated) return renderLogin();
    let content = "";
    if (state.page === "dashboard") content = renderDashboard();
    else if (state.page === "vouchers") content = renderVouchers();
    else if (state.page === "sessions") content = renderSessions();
    else if (state.page === "devices") content = renderDevices();
    else if (state.page === "allowlist") content = renderAllowlist();
    else if (state.page === "blocked") content = renderBlockedDevices();
    else if (state.page === "system") content = renderSystem();
    else if (state.page === "notifications") content = renderNotifications();
    else if (state.page === "identity-review") content = renderIdentityReviews();
    else if (state.page === "telegram") content = renderTelegram();
    else if (state.page === "data") content = renderDataReports();
    else if (state.page === "hotspot-tools") content = renderHotspotTools();
    else if (state.page === "payments") content = renderPayments();
    else if (state.page === "audit") content = renderAudit();
    else if (state.page === "provider-pass") content = renderProviderPass();
    else if (state.page === "settings") content = renderSettings();
    else content = renderDashboard();
    renderShell(content);
    const sidebar = document.getElementById("sidebar");
    const scrim = document.getElementById("mobile-scrim");
    if (sidebar && state.sidebarOpen) sidebar.classList.add("open");
    if (scrim && state.sidebarOpen) scrim.classList.add("show");
  }

  async function refreshCurrentView(fallbackPage) {
    if (state.page !== "hotspot-tools") {
      await loadPage(fallbackPage);
      return;
    }
    stopSessionTrafficSampling();
    await loadHotspotToolTab(state.hotspotToolTab);
    render();
    if (state.hotspotToolTab === "users") startSessionTrafficSampling();
  }

  async function login(form) {
    const password = form.elements.password.value;
    await api("/admin/login", { method: "POST", body: { password } });
    form.reset();
    state.authenticated = true;
    state.mustChangePassword = false;
    await loadPage(requestedInitialPage);
  }

  async function submitVoucher(form, editing) {
    const f = form.elements;
    const payload = {
      name: f.name.value.trim(),
      duration: Number(f.duration.value),
      price: Number(f.price.value),
      data_limit: Number(f.data_limit.value || 0),
      upload_limit: Number(f.upload_limit.value || 0),
      download_limit: Number(f.download_limit.value || 0),
      idle_timeout: Number(f.idle_timeout.value || 0),
      daily_upload_limit_mb: Number(f.daily_upload_limit_mb.value || 0),
      daily_download_limit_mb: Number(f.daily_download_limit_mb.value || 0),
      monthly_upload_limit_mb: Number(f.monthly_upload_limit_mb.value || 0),
      monthly_download_limit_mb: Number(f.monthly_download_limit_mb.value || 0),
      quota_timezone: f.quota_timezone.value.trim(),
      is_reusable: !!f.is_reusable.checked,
      max_devices: Number(f.max_devices.value || 1)
    };
    if (f.code.value.trim()) payload.code = f.code.value.trim();
    if (!editing && f.expiration && f.expiration.value) payload.expiration = new Date(f.expiration.value).toISOString();
    if (editing) {
      const current = state.vouchers.find(v => number(v.id) === number(form.dataset.id));
      payload.id = number(form.dataset.id);
      payload.code = f.code.value.trim();
      if (current && current.payment_order_id) payload.payment_order_id = current.payment_order_id;
      await api("/admin/update", { method: "POST", body: payload });
      showToast("Voucher updated.", "success");
    } else {
      const count = Math.max(1, Math.min(100, Number(f.count.value || 1)));
      let created = 0;
      for (let i = 0; i < count; i++) {
        const one = Object.assign({}, payload);
        if (count > 1) delete one.code;
        try {
          await api("/admin/add", { method: "POST", body: one });
          created++;
        } catch (error) {
          throw new Error(created + " of " + count + " vouchers created; stopped after: " + error.message);
        }
      }
      showToast(created + " voucher(s) created.", "success");
    }
    state.editingVoucher = null;
    await refreshCurrentView("vouchers");
  }

  async function handleSubmit(event) {
    const form = event.target.closest("form[data-form]");
    if (!form) return;
    event.preventDefault();
    const type = form.dataset.form;
    try {
      if (type === "login") {
        await login(form);
      } else if (type === "voucher-create" || type === "voucher-edit") {
        await submitVoucher(form, type === "voucher-edit");
      } else if (type === "device-entry") {
        const f = form.elements;
        await api("/admin/devices", { method: "POST", body: {
          mac: f.mac.value.trim(), name: f.name.value.trim(), notes: f.notes.value.trim(),
          next_session_upload_rate_kbps: Number(f.next_session_upload_rate_kbps.value || 0),
          next_session_download_rate_kbps: Number(f.next_session_download_rate_kbps.value || 0)
        }});
        state.editingDevice = null;
        showToast("Device saved. Rate caps apply on its next authorization; the current session is unchanged.", "success");
        await refreshCurrentView("devices");
      } else if (type === "blocked-policy") {
        const enabled = !!form.elements.blocked_enabled.checked;
        await api("/admin/blocked", { method: "POST", body: {
          enabled,
          devices: (state.blocked && state.blocked.devices) || []
        }});
        showToast("Block policy saved. Apply the firewall changes to activate them.", "success");
        await refreshCurrentView("blocked");
      } else if (type === "blocked-device") {
        const f = form.elements;
        const device = { mac: f.mac.value.trim(), name: f.name.value.trim(), reason: f.reason.value.trim() };
        const devices = ((state.blocked && state.blocked.devices) || []).slice();
        const index = devices.findIndex(item => String(item.mac).toLowerCase() === String(form.dataset.mac || "").toLowerCase());
        if (index >= 0) devices[index] = Object.assign({}, devices[index], device);
        else devices.push(device);
        await api("/admin/blocked", { method: "POST", body: {
          enabled: !!(state.blocked && state.blocked.enabled), devices
        }});
        state.editingBlocked = null;
        showToast("Blocked entry saved. It is not active until Apply succeeds.", "success");
        await refreshCurrentView("blocked");
      } else if (type === "allowlist-policy") {
        await api("/admin/allowlist", { method: "POST", body: {
          enabled: !!form.elements.allowlist_enabled.checked,
          devices: (state.allowlist && state.allowlist.devices) || []
        }});
        showToast("Allowlist policy saved. Apply the changes to activate them.", "success");
        await refreshCurrentView("allowlist");
      } else if (type === "allowlist-device") {
        const f = form.elements;
        const device = {
          name: f.name.value.trim(),
          mac: f.mac.value.trim(),
          enabled: !!f.device_enabled.checked,
          session_timeout_minutes: Number(f.session_timeout_minutes.value || 0),
          upload_rate_kbps: Number(f.upload_rate_kbps.value || 0),
          download_rate_kbps: Number(f.download_rate_kbps.value || 0),
          upload_quota_kb: Number(f.upload_quota_kb.value || 0),
          download_quota_kb: Number(f.download_quota_kb.value || 0)
        };
        const devices = ((state.allowlist && state.allowlist.devices) || []).slice();
        const existingIndex = devices.findIndex(d => String(d.mac).toLowerCase() === String(form.dataset.mac || "").toLowerCase());
        if (existingIndex >= 0) devices[existingIndex] = device;
        else devices.push(device);
        await api("/admin/allowlist", { method: "POST", body: {
          enabled: !!(state.allowlist && state.allowlist.enabled),
          devices
        }});
        state.editingAllowlist = null;
        showToast("Device saved. Apply the changes to activate them.", "success");
        await refreshCurrentView("allowlist");
      } else if (type === "settings") {
        await api("/admin/update-settings", { method: "POST", body: {
          brand_name: form.elements.brand_name.value.trim(),
          active_theme: form.elements.active_theme.value
        }});
        state.brand = form.elements.brand_name.value.trim() || "OpenLink";
        showToast("Appearance settings saved.", "success");
        await refreshCurrentView("settings");
      } else if (type === "broker-config") {
        const f = form.elements;
        const payload = {
          url: f.url.value.trim(),
          site_id: f.site_id.value.trim(),
          site_key_hex: f.site_key_hex.value.trim()
        };
        try {
          await api("/admin/payments/broker-config", { method: "POST", body: payload });
          showToast("Hosted broker connection saved. Refreshing provider status.", "success");
        } finally {
          payload.site_key_hex = "";
          f.site_key_hex.value = "";
        }
        await refreshCurrentView("payments");
      } else if (type === "provider-config") {
        const f = form.elements;
        const payload = {
          provider: form.dataset.provider || "",
          mode: f.mode.value,
          enabled: !!f.enabled.checked,
          sandbox_test_accepted: !!(f.sandbox_test_accepted && f.sandbox_test_accepted.checked)
        };
        const secretNames = [];
        form.querySelectorAll("[data-credential-field]").forEach(input => {
          payload[input.name] = input.type === "checkbox" ? !!input.checked : input.value;
          if (input.type === "password") secretNames.push(input.name);
        });
        try {
          await api("/admin/payments/provider-config", { method: "POST", body: payload });
          showToast("Provider credentials validated and saved. Refreshing status.", "success");
        } finally {
          secretNames.forEach(name => { payload[name] = ""; if (f[name]) f[name].value = ""; });
          if (f.sslcommerz_invoice_refer) {
            payload.sslcommerz_invoice_refer = "";
            f.sslcommerz_invoice_refer.value = "";
          }
        }
        await refreshCurrentView("payments");
      } else if (type === "password") {
        const oldPassword = form.elements.old_password.value;
        const newPassword = form.elements.new_password.value;
        const confirmPassword = form.elements.confirm_password.value;
        if (newPassword.length < 12) throw new Error("Use at least 12 characters for the new password.");
        if (newPassword !== confirmPassword) throw new Error("The new password entries do not match.");
        await api("/admin/change-password", { method: "POST", body: { old_password: oldPassword, new_password: newPassword } });
        form.reset();
        state.mustChangePassword = false;
        showToast("Administrator password changed.", "success");
        await refreshCurrentView("settings");
      }
    } catch (error) {
      showToast(error.message || "The operation failed.", "error");
    }
  }

  async function exportVouchers() {
    const rows = state.vouchers || [];
    const cols = ["id","code","name","duration","price","data_limit","data_used_bytes","upload_limit","download_limit","idle_timeout","is_reusable","max_devices","daily_upload_limit_mb","daily_download_limit_mb","monthly_upload_limit_mb","monthly_download_limit_mb","quota_timezone","is_used","created_at","start_time","expiration"];
    const quote = v => '"' + String(v == null ? "" : v).replace(/"/g, '""') + '"';
    const csv = [cols.join(","), ...rows.map(row => cols.map(k => quote(row[k])).join(","))].join("\r\n");
    const url = URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8" }));
    const a = document.createElement("a");
    a.href = url; a.download = "openlink-vouchers.csv"; document.body.appendChild(a); a.click(); a.remove(); URL.revokeObjectURL(url);
  }

  async function handleAction(target) {
    const action = target.dataset.action;
    try {
      if (action === "menu") {
        state.sidebarOpen = !state.sidebarOpen; render(); return;
      }
      if (action === "toggle-theme") {
        const dark = document.documentElement.dataset.theme !== "dark";
        document.documentElement.dataset.theme = dark ? "dark" : "light";
        try { localStorage.setItem("openlink-admin-theme", dark ? "dark" : "light"); } catch (_) {}
        return;
      }
      if (action === "logout") {
        stopTrafficSampling();
        stopSessionTrafficSampling();
        stopIdentityReviewPolling();
        await api("/admin/logout", { method: "POST" });
        state.authenticated = false;
        state.mustChangePassword = false;
        renderLogin("You have signed out.");
        return;
      }
      if (action === "refresh-page") { await loadPage(state.page); return; }
      if (action === "payment-order-reconcile") {
        const orderID = String(target.dataset.id || "");
        if (!/^[a-f0-9]{32}$/.test(orderID)) throw new Error("Invalid payment order ID.");
        const result = await api("/admin/payments/orders/status?order_id=" + encodeURIComponent(orderID));
        showToast("Rocket Bill Pay order " + orderID.slice(-10) + ": " +
          String(result.status || "status unavailable") + (result.provider_status ? " · DBBL " + result.provider_status : ""), "success");
        await refreshCurrentView("payments");
        return;
      }
      if (action === "identity-review-open") {
        state.identityReviewPopupDismissed = true;
        await loadPage("identity-review");
        return;
      }
      if (action === "identity-review-later") {
        state.identityReviewPopupDismissed = true;
        render();
        return;
      }
      if (action === "identity-review-inspect" || action === "identity-review-dismiss") {
        const id = target.dataset.id || "";
        if (!id) throw new Error("Missing identity review ID.");
        const dismiss = action === "identity-review-dismiss";
        const note = window.prompt(
          dismiss ? "Why is this identity review being dismissed?" : "Record what you inspected (do not enter passwords, OTPs or private account details).",
          dismiss ? "Not actionable; customer advised to retry" : "Checked the OpenNDS session and available voucher/device history"
        );
        if (note === null) return;
        if (note.trim().length < (dismiss ? 4 : 8)) throw new Error("Please enter a more descriptive inspection note.");
        await api("/admin/device-identity/reviews", { method: "POST", body: {
          action: dismiss ? "dismiss" : "inspect", id, note: note.trim()
        }});
        showToast(dismiss ? "Identity review dismissed." : "Identity review marked inspected.", "success");
        state.identityReviewPopupDismissed = false;
        await loadPage("identity-review");
        return;
      }
      if (action === "manual-payment-backup") {
        const result = await api("/admin/payments/archive-backup", { method: "POST", body: { action: "replicate" } });
        showToast("Encrypted archive backup stored. Snapshot " + String(result.snapshot_id || "").slice(0, 12) + "…", "success");
        await refreshCurrentView("payments");
        return;
      }
      if (action === "manual-payment-restore") {
        const preview = await api("/admin/payments/archive-backup", { method: "POST", body: { action: "preview_restore" } });
        const result = preview.result || {};
        const added = number(result.added);
        const skipped = number(result.skipped_duplicates);
        const snapshot = String(preview.snapshot_id || "");
        if (!window.confirm("Remote archive snapshot " + snapshot.slice(0, 16) + "…\\nPreview: " + added + " record(s) would be added; " + skipped + " duplicate(s) skipped.\\n\\nOnly completed archive history is restored. No active requests, payment orders, cancellation credentials or vouchers are recreated. Continue with import?")) return;
        const committed = await api("/admin/payments/archive-backup", { method: "POST", body: { action: "import_remote", operator_confirmed: true, snapshot_id: snapshot } });
        const committedResult = committed.result || {};
        showToast("Remote archive imported: " + number(committedResult.added) + " added, " + number(committedResult.skipped_duplicates) + " duplicates skipped.", "success");
        await refreshCurrentView("payments");
        return;
      }
      if (action === "manual-payment-archive-export") {
        await download("/admin/payments/manual-requests?view=archive&format=export", "openlink-manual-payment-archive.json");
        showToast("Manual payment archive export created. Store it in the protected business records location.", "success");
        return;
      }
      if (action === "manual-payment-archive-toggle") {
        state.manualPaymentArchiveVisible = !state.manualPaymentArchiveVisible;
        try {
          state.manualPaymentArchive = await api("/admin/payments/manual-requests?view=archive");
        } catch (error) {
          showToast(error.message || "Could not load the manual payment archive.", "error");
        }
        render();
        return;
      }
      if (action === "manual-payment-archive") {
        const eligible = (state.manualPaymentRequests || []).filter(request =>
          ["approved", "rejected", "cancelled", "expired"].includes(request.status)
        ).length;
        if (!eligible) {
          showToast("There are no completed requests eligible for archiving.", "info");
          return;
        }
        if (!window.confirm("Archive " + eligible + " completed manual payment request(s)? Pending, under-review and approval-in-progress requests will remain active. Archived details are retained for 90 days, then personal data is redacted while the audit summary is preserved.")) return;
        const result = await api("/admin/payments/manual-requests", { method: "POST", body: {
          action: "archive_completed", operator_confirmed: true
        }});
        state.manualPaymentArchiveVisible = true;
        if (state.page === "hotspot-tools") {
          await loadHotspotToolTab("requests");
          state.manualPaymentArchive = await api("/admin/payments/manual-requests?view=archive");
          render();
        } else {
          await loadPage("payments");
          state.manualPaymentArchiveVisible = true;
          state.manualPaymentArchive = await api("/admin/payments/manual-requests?view=archive");
          render();
        }
        showToast("Archived " + number(result.moved) + " request(s). Active queue is compacted; the history is retained.", "success");
        return;
      }
      if (action === "manual-payment-review" || action === "manual-payment-approve" || action === "manual-payment-reject") {
        const requestID = target.dataset.id || "";
        if (!requestID) throw new Error("Missing manual payment request ID.");
        let reviewNote = "";
        let operatorConfirmed = false;
        let apiAction = "review";
        if (action === "manual-payment-review") {
          reviewNote = window.prompt("Add an optional note for moving this request into operator review.", "Checking merchant-side transaction details");
          if (reviewNote === null) return;
        } else if (action === "manual-payment-reject") {
          apiAction = "reject";
          reviewNote = window.prompt("Explain why this manual payment request is rejected. The customer will see this note.");
          if (reviewNote === null) return;
          if (reviewNote.trim().length < 8) throw new Error("Enter a rejection note of at least 8 characters.");
          if (!window.confirm("Reject this manual payment request? No voucher will be issued.")) return;
        } else {
          apiAction = "approve";
          reviewNote = window.prompt("Record how the merchant-side transaction was independently verified (amount, channel and reference). This note is stored with the approval.");
          if (reviewNote === null) return;
          if (reviewNote.trim().length < 12) throw new Error("Enter a verification note of at least 12 characters.");
          operatorConfirmed = window.confirm("I independently checked the authorized merchant account and verified the exact payment amount, channel and transaction reference. Approve and issue one voucher?");
          if (!operatorConfirmed) return;
        }
        const result = await api("/admin/payments/manual-requests", { method: "POST", body: {
          action: apiAction, request_id: requestID, review_note: reviewNote.trim(),
          operator_confirmed: operatorConfirmed
        }});
        showToast(apiAction === "approve" ? "Manual request approved; voucher #" + result.voucher_id + " issued." :
          apiAction === "reject" ? "Manual request rejected." : "Request moved to operator review.", "success");
        if (state.page === "hotspot-tools") {
          await loadHotspotToolTab("requests"); render();
        } else {
          await loadPage("payments");
        }
        return;
      }
      if (action === "hotspot-tools-back") { await loadPage("dashboard"); return; }
      if (action === "hotspot-tool-tab") {
        const tab = target.dataset.tab;
        try {
          stopSessionTrafficSampling();
          renderLoading("Hotspot Tools");
          await loadHotspotToolTab(tab);
          render();
          if (tab === "users") startSessionTrafficSampling();
        } catch (error) {
          showToast(error.message || "Could not load Hotspot Tools view.", "error");
          render();
        }
        return;
      }
      if (action === "edit-device") {
        state.editingDevice = ((state.devices && state.devices.devices) || []).find(device => String(device.mac).toLowerCase() === String(target.dataset.mac || "").toLowerCase()) || null;
        render();
        return;
      }
      if (action === "cancel-device-edit") { state.editingDevice = null; render(); return; }
      if (action === "remove-device-label") {
        const mac = target.dataset.mac;
        if (!mac || !window.confirm("Remove the saved label and notes for " + mac + "? This will not disconnect the device or change its network access policy.")) return;
        await api("/admin/devices", { method: "DELETE", body: { mac } });
        showToast("Saved device label removed. Network access was not changed.", "success");
        await refreshCurrentView("devices");
        return;
      }
      if (action === "cancel-edit") { state.editingVoucher = null; render(); return; }
      if (action === "edit-voucher") {
        state.editingVoucher = state.vouchers.find(v => number(v.id) === number(target.dataset.id)) || null;
        render(); return;
      }
      if (action === "delete-voucher") {
        const id = Number(target.dataset.id);
        if (!window.confirm("Delete voucher #" + id + "? Active client sessions may need cleanup.")) return;
        await api("/admin/delete", { method: "POST", body: { id } });
        showToast("Voucher deleted.", "success");
        await refreshCurrentView("vouchers");
        return;
      }
      if (action === "edit-allowlist") {
        state.editingAllowlist = ((state.allowlist && state.allowlist.devices) || []).find(d => String(d.mac).toLowerCase() === String(target.dataset.mac || "").toLowerCase()) || null;
        render();
        return;
      }
      if (action === "notification-ack") {
        await api("/admin/notifications", { method: "POST", body: { action: "ack", id: target.dataset.id } });
        await loadPage("notifications");
        return;
      }
      if (action === "notifications-ack-all") {
        await api("/admin/notifications", { method: "POST", body: { action: "ack_all" } });
        await loadPage("notifications");
        return;
      }
      if (action === "notifications-clear") {
        if (!window.confirm("Clear the local notification feed? Voucher, security and payment history will be retained.")) return;
        await api("/admin/notifications", { method: "POST", body: { action: "clear" } });
        await loadPage("notifications");
        return;
      }
      if (action === "edit-blocked") {
        state.editingBlocked = ((state.blocked && state.blocked.devices) || []).find(device => String(device.mac).toLowerCase() === String(target.dataset.mac || "").toLowerCase()) || null;
        render();
        return;
      }
      if (action === "cancel-blocked-edit") { state.editingBlocked = null; render(); return; }
      if (action === "remove-blocked") {
        const mac = target.dataset.mac;
        if (!mac || !window.confirm("Remove " + mac + " from the blocked list? The current firewall policy remains active until you Apply the removal.")) return;
        const devices = ((state.blocked && state.blocked.devices) || []).filter(device => String(device.mac).toLowerCase() !== String(mac).toLowerCase());
        await api("/admin/blocked", { method: "POST", body: { enabled: !!(state.blocked && state.blocked.enabled), devices } });
        showToast("Blocked entry removed from saved state. Apply to remove the active rule.", "success");
        await refreshCurrentView("blocked");
        return;
      }
      if (action === "apply-blocked") {
        if (!window.confirm("Apply the persistent blocked-device policy? firewall4 will reload. The rule matches the current member ports of the OpenNDS guest bridge; guest traffic may be briefly interrupted. Continue?")) return;
        const result = await api("/admin/blocked/apply", { method: "POST", body: {} });
        showToast(result.active ? "Blocked-device policy is active on " + result.bridge + "." : "Blocked-device policy status updated.", "success");
        await refreshCurrentView("blocked");
        return;
      }
      if (action === "cancel-allowlist-edit") {
        state.editingAllowlist = null;
        render();
        return;
      }
      if (action === "remove-allowlist") {
        const mac = target.dataset.mac;
        if (!mac || !window.confirm("Remove " + mac + " from the saved allowlist? Apply changes to stop future automatic access.")) return;
        const devices = ((state.allowlist && state.allowlist.devices) || []).filter(d => String(d.mac).toLowerCase() !== String(mac).toLowerCase());
        await api("/admin/allowlist", { method: "POST", body: {
          enabled: !!(state.allowlist && state.allowlist.enabled),
          devices
        }});
        showToast("Device removed. Apply changes to activate the removal.", "success");
        await refreshCurrentView("allowlist");
        return;
      }
      if (action === "apply-allowlist") {
        if (!window.confirm("Apply the saved MAC allowlist? OpenNDS will restart and guest sessions may be interrupted briefly. Continue?")) return;
        const result = await api("/admin/allowlist/apply", { method: "POST", body: {} });
        showToast(result.status === "applied" ? "Allowlist applied. OpenNDS restarted." : (result.message || "Allowlist configuration saved; OpenNDS is disabled."), "success");
        await refreshCurrentView("allowlist");
        return;
      }
      if (action === "disconnect-session") {
        const mac = target.dataset.mac;
        if (!mac || !window.confirm("Disconnect the authenticated OpenNDS session for " + mac + "?")) return;
        await api("/admin/sessions/deauthenticate", { method: "POST", body: { mac } });
        showToast("OpenNDS deauthentication requested.", "success");
        await refreshCurrentView("sessions");
        return;
      }
      if (action === "export-vouchers") { await exportVouchers(); return; }
      if (action === "verify-audit") {
        const result = await api("/admin/audit/verify");
        showToast("Voucher audit: " + (result.status || "verified"), "success"); return;
      }
      if (action === "export-audit") { await download("/admin/audit/export", "openlink-voucher-history.jsonl"); return; }
      if (action === "verify-provider") {
        const result = await api("/admin/provider-pass/history/verify");
        showToast("Provider Pass history: " + (result.status || "verified"), "success"); return;
      }
      if (action === "export-provider") { await download("/admin/provider-pass/history/export", "openlink-provider-pass-history.jsonl"); return; }
      if (target.dataset.nav) {
        state.sidebarOpen = false;
        await loadPage(target.dataset.nav);
      }
    } catch (error) {
      showToast(error.message || "The operation failed.", "error");
    }
  }

  document.addEventListener("submit", handleSubmit);
  document.addEventListener("change", event => {
    if (!event.target || event.target.name !== "mode") return;
    const form = event.target.closest('form[data-form="provider-config"]');
    if (!form || form.dataset.provider !== "sslcommerz") return;
    const providerStates = state.providerStatus && state.providerStatus.providers || [];
    const status = providerStates.find(item => item.provider === "sslcommerz");
    if (status) {
      // The provider enable flag applies to the active environment. Switching
      // sandbox/live must not silently carry an enabled state into the other.
      if (form.elements.enabled) form.elements.enabled.checked = false;
      syncSSLCommerzEnvironmentFields(form, status);
    }
  });
  document.addEventListener("click", event => {
    const nav = event.target.closest("[data-nav]");
    const action = event.target.closest("[data-action]");
    if (action) handleAction(action);
    else if (nav) handleAction(nav);
    if (event.target.id === "mobile-scrim") { state.sidebarOpen = false; render(); }
  });
  document.addEventListener("input", event => {
    if (event.target.id !== "voucher-search") return;
    const term = event.target.value.toLowerCase();
    document.querySelectorAll("[data-voucher-row]").forEach(row => {
      row.hidden = !row.textContent.toLowerCase().includes(term);
    });
  });

  (async () => {
    try {
      const response = await api("/admin/stats");
      state.authenticated = true;
      state.stats = response;
      await loadPage(requestedInitialPage);
    } catch (error) {
      if (error.status === 401) renderLogin();
      else if (error.code === "password_change_required") {
        state.authenticated = true;
        state.mustChangePassword = true;
        await refreshCurrentView("settings");
      } else renderLogin("Administrator session unavailable. Sign in to continue.");
    }
  })();
})();
