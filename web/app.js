/* FileShare 前端逻辑 v2 */
"use strict";

const $ = (id) => document.getElementById(id);
const state = {
  user: null, ossEnabled: false, defaultAccess: "public",
  cwd: 0, nodes: [], breadcrumb: [], dirEff: "public",
  view: "files", searching: false,
  viewMode: localStorage.getItem("fs_viewmode") || "grid",
  sort: parseSort(localStorage.getItem("fs_sort") || "name:1"),
  selection: new Set(),
  favIds: new Set(),
  moveIds: [], moveCwd: 0, moveMode: "move",
  previewList: [], previewIdx: -1,
  maxUpload: 0,
};
function parseSort(s) { const [key, dir] = s.split(":"); return { key, dir: Number(dir) }; }

// ---------- 基础 ----------
async function api(path, opts = {}) {
  if (opts.json) {
    opts.method = opts.method || "POST";
    opts.headers = { "Content-Type": "application/json" };
    opts.body = JSON.stringify(opts.json);
  }
  const res = await fetch("/api" + path, opts);
  let data = {};
  try { data = await res.json(); } catch (e) { /* 非 JSON */ }
  if (!res.ok) throw new Error(data.error || ("请求失败 " + res.status));
  return data;
}

let toastTimer = null;
function toast(msg, kind = "") {
  const el = $("toast");
  el.textContent = msg;
  el.className = "toast" + (kind ? " " + kind : "");
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (el.hidden = true), 2600);
}
const errToast = (m) => toast(m, "error");

function fmtSize(n) {
  if (n == null) return "";
  if (n < 1024) return n + " B";
  const units = ["KB", "MB", "GB", "TB"];
  let i = -1;
  do { n /= 1024; i++; } while (n >= 1024 && i < units.length - 1);
  return n.toFixed(n >= 100 ? 0 : 1) + " " + units[i];
}
function fmtTime(t) {
  if (!t) return "";
  const d = new Date(t), now = new Date();
  const p = (x) => String(x).padStart(2, "0");
  const sameDay = d.toDateString() === now.toDateString();
  if (sameDay) return `今天 ${p(d.getHours())}:${p(d.getMinutes())}`;
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}
function esc(s) {
  return String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

// ---------- 图标 ----------
const ICON_DEFS = {
  folder: ['', `<path d="M2.5 6.2A2.2 2.2 0 0 1 4.7 4h4.6l2.2 2.2h7.8a2.2 2.2 0 0 1 2.2 2.2v9.4a2.2 2.2 0 0 1-2.2 2.2H4.7a2.2 2.2 0 0 1-2.2-2.2z" fill="#f7b83d"/><path d="M2.5 9h19v9.8a2.2 2.2 0 0 1-2.2 2.2H4.7a2.2 2.2 0 0 1-2.2-2.2z" fill="#fbcf66"/>`],
  image: ['#21a06b', `<circle cx="9" cy="9.2" r="2" fill="#fff"/><path d="M4.5 18.5 10 13l3 3 3.5-3.5 3 3v3z" fill="#fff"/>`],
  video: ['#8b5cf6', `<path d="M9.5 7.8 17 12l-7.5 4.2z" fill="#fff"/>`],
  audio: ['#ec4899', `<circle cx="9.3" cy="15.7" r="2.3" fill="#fff"/><path d="M11.6 15.7V7.2l5.4-1.4v7.4" stroke="#fff" stroke-width="1.7" fill="none" stroke-linecap="round"/><circle cx="15.5" cy="13.2" r="1.9" fill="#fff"/>`],
  pdf: ['#e5484d', `<text x="12" y="15.5" font-size="7.2" font-weight="700" text-anchor="middle" fill="#fff" font-family="system-ui">PDF</text>`],
  archive: ['#f97316', `<text x="12" y="15.5" font-size="7" font-weight="700" text-anchor="middle" fill="#fff" font-family="system-ui">ZIP</text>`],
  text: ['#64748b', `<path d="M7 8h10M7 12h10M7 16h6" stroke="#fff" stroke-width="1.7" stroke-linecap="round"/>`],
  code: ['#0ea5e9', `<path d="m9.5 8.5-3.5 3.5 3.5 3.5M14.5 8.5l3.5 3.5-3.5 3.5" stroke="#fff" stroke-width="1.8" fill="none" stroke-linecap="round" stroke-linejoin="round"/>`],
  lock: ['#64748b', `<rect x="6.5" y="10.5" width="11" height="8" rx="1.6" fill="#fff"/><path d="M9 10.5V8.2a3 3 0 0 1 6 0v2.3" stroke="#fff" stroke-width="1.7" fill="none"/>`],
  file: ['#7c8aa0', `<path d="M8 7.5h8M8 11h8M8 14.5h5" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/>`],
};
function iconKind(n) {
  if (n.is_dir) return "folder";
  const m = n.mime_type || "", name = (n.name || "").toLowerCase();
  if (m.startsWith("image/")) return "image";
  if (m.startsWith("video/")) return "video";
  if (m.startsWith("audio/")) return "audio";
  if (m.includes("pdf")) return "pdf";
  if (/zip|rar|7z|tar|gzip|compress/.test(m) || /\.(zip|rar|7z|tar|gz|bz2|xz)$/.test(name)) return "archive";
  if (/\.(js|ts|go|py|java|c|cpp|h|rs|rb|php|sh|css|html|vue|jsx|tsx|sql|yaml|yml|toml|json|xml)$/.test(name)) return "code";
  if (m.startsWith("text/") || m.includes("json") || m.includes("xml") || /\.(md|txt|log|ini|conf|csv)$/.test(name)) return "text";
  return "file";
}
function iconSVG(n, size) {
  const [bg, glyph] = ICON_DEFS[iconKind(n)];
  const rect = bg ? `<rect width="24" height="24" rx="6.5" fill="${bg}"/>` : "";
  const st = size ? ` style="width:${size}px;height:${size}px"` : "";
  return `<svg viewBox="0 0 24 24"${st}>${rect}${glyph}</svg>`;
}
function isImage(n) { return (n.mime_type || "").startsWith("image/"); }
// 缩略图: 图片文件用真实缩略图, 其余用类型图标
function thumbHTML(n, cls) {
  if (isImage(n) && n.id) return `<img src="/api/thumb/${n.id}" loading="lazy" onerror="this.replaceWith(iconEl(${n.id}))">`;
  return iconSVG(n);
}
function iconEl(id) { const n = findNode(id) || { name: "", mime_type: "" }; const s = document.createElement("span"); s.innerHTML = iconSVG(n); return s.firstChild; }

const ACT = {
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5"/><path d="M12 15V3"/>',
  link: '<circle cx="18" cy="5" r="3"/><circle cx="6" cy="12" r="3"/><circle cx="18" cy="19" r="3"/><path d="m8.6 13.5 6.8 4M15.4 6.5l-6.8 4"/>',
  lock: '<rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>',
  edit: '<path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"/>',
  trash: '<path d="M3 6h18"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/>',
  zip: '<path d="M21 8v13H3V8"/><path d="M1 3h22v5H1z"/><path d="M10 12h4"/>',
  copy: '<rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
  move: '<polyline points="5 9 2 12 5 15"/><polyline points="9 5 12 2 15 5"/><polyline points="15 19 12 22 9 19"/><polyline points="19 9 22 12 19 15"/><line x1="2" y1="12" x2="22" y2="12"/><line x1="12" y1="2" x2="12" y2="22"/>',
  restore: '<path d="M1 4v6h6"/><path d="M3.51 15a9 9 0 1 0 2.13-9.36L1 10"/>',
  star: '<path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z"/>',
  sun: '<circle cx="12" cy="12" r="5"/><path d="M12 1v2M12 21v2M4.22 4.22l1.42 1.42M18.36 18.36l1.42 1.42M1 12h2M21 12h2M4.22 19.78l1.42-1.42M18.36 5.64l1.42-1.42"/>',
  moon: '<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>',
  upload: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m17 8-5-5-5 5"/><path d="M12 3v12"/>',
  folderUp: '<path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/><path d="M12 10v6"/><path d="m9 13 3-3 3 3"/>',
  folderPlus: '<path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/><path d="M12 11v6M9 14h6"/>',
  filePlus: '<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/><path d="M12 18v-6M9 15h6"/>',
  extract: '<path d="M21 8v13H3V8"/><path d="M1 3h22v5H1z"/><path d="M12 12v5m-2-2 2 2 2-2"/>',
  logout: '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" y1="12" x2="9" y2="12"/>',
  key: '<path d="M21 2l-2 2m-7.61 7.61a5.5 5.5 0 1 1-7.778 7.778 5.5 5.5 0 0 1 7.777-7.777zm0 0L15.5 7.5m0 0l3 3L22 7l-3-3m-3.5 3.5L19 4"/>',
};
function actIcon(name, cls) { return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"${cls ? ` class="${cls}"` : ""}>${ACT[name]}</svg>`; }

// ---------- 主题 ----------
function applyThemeIcon() {
  const dark = document.documentElement.dataset.theme === "dark";
  $("btnTheme").innerHTML = actIcon(dark ? "sun" : "moon");
}
$("btnTheme").addEventListener("click", () => {
  const next = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
  document.documentElement.dataset.theme = next;
  localStorage.setItem("fs_theme", next);
  applyThemeIcon();
  if (state.view === "admin") loadAdmin();
});
applyThemeIcon();

// 通用输入对话框
function promptDialog(title, defValue = "") {
  return new Promise((resolve) => {
    $("promptTitle").textContent = title;
    const input = $("promptInput");
    input.value = defValue; input.type = "text";
    const dlg = $("dlgPrompt");
    dlg.returnValue = "";
    dlg.showModal();
    input.focus(); input.select();
    dlg.onclose = () => resolve(dlg.returnValue === "ok" ? input.value.trim() : null);
  });
}
function confirmDialog(title) {
  return new Promise((resolve) => {
    $("promptTitle").textContent = title;
    const input = $("promptInput");
    input.type = "hidden";
    const dlg = $("dlgPrompt");
    dlg.returnValue = "";
    dlg.showModal();
    dlg.onclose = () => { input.type = "text"; resolve(dlg.returnValue === "ok"); };
  });
}

// ---------- 会话 ----------
async function refreshMe() {
  const data = await api("/me");
  state.user = data.user;
  state.ossEnabled = data.oss_enabled;
  state.defaultAccess = data.default_access;
  state.maxUpload = data.max_upload || 0;
  renderUserArea();
  renderUsage(data.used_bytes, data.max_bytes);
  const loggedIn = !!state.user;
  $("btnUpload").hidden = !loggedIn;
  $("btnUpload").innerHTML = actIcon("upload") + "上传";
  $("btnUploadDir").hidden = !loggedIn;
  $("btnUploadDir").innerHTML = actIcon("folderUp") + "文件夹";
  $("btnMkdir").hidden = !loggedIn;
  $("btnMkdir").innerHTML = actIcon("folderPlus") + "新建";
  $("btnNewText").hidden = !loggedIn;
  $("btnNewText").innerHTML = actIcon("filePlus") + "新建文本";
  $("storageSelect").hidden = !loggedIn || !state.ossEnabled;
  document.querySelectorAll("[data-login]").forEach((el) => (el.hidden = !loggedIn));
  document.querySelectorAll("[data-admin]").forEach((el) => (el.hidden = !(state.user && state.user.is_admin)));
  if (loggedIn) loadFavIds();
}

async function loadSite() {
  try {
    const s = await api("/site");
    $("siteName").textContent = s.site_name || "FileShare";
    $("loginSiteName").textContent = s.site_name || "FileShare";
    document.title = (s.site_name || "FileShare") + " 文件共享";
    const a = $("announce");
    if (s.announcement) { a.textContent = s.announcement; a.hidden = false; }
    else a.hidden = true;
  } catch (e) {}
}

function renderUserArea() {
  const el = $("userArea");
  if (!state.user) {
    el.innerHTML = `<button class="btn primary" onclick="dlgLogin.showModal();loginUser.focus()">登录</button>`;
    return;
  }
  const initial = state.user.username.slice(0, 1).toUpperCase();
  el.innerHTML = `
    <div class="user-menu">
      <div class="avatar" id="avatarBtn" title="${esc(state.user.username)}">${esc(initial)}</div>
    </div>`;
  $("avatarBtn").onclick = toggleUserMenu;
}
function toggleUserMenu(e) {
  e.stopPropagation();
  const existing = document.querySelector(".user-dropdown");
  if (existing) { existing.remove(); return; }
  const menu = document.createElement("div");
  menu.className = "user-dropdown";
  menu.innerHTML = `
    <div class="um-name">${esc(state.user.username)}${state.user.is_admin ? '<span class="userbadge">管理员</span>' : ""}</div>
    <div class="um-sep"></div>
    <button id="umPw">${actIcon("lock")}修改密码</button>
    <button id="umLogout">${actIcon("logout")}退出登录</button>`;
  $("avatarBtn").parentElement.appendChild(menu);
  $("umPw").onclick = () => { menu.remove(); dlgPassword.showModal(); };
  $("umLogout").onclick = async () => { await api("/logout", { method: "POST" }); location.reload(); };
}
document.addEventListener("click", () => { const m = document.querySelector(".user-dropdown"); if (m) m.remove(); });

function renderUsage(used, max) {
  const pct = max > 0 ? Math.min(100, (used / max) * 100) : 0;
  const warn = pct > 90;
  for (const [f, t] of [["usageFill", "usageText"], ["sideUsageFill", "sideUsageText"]]) {
    if (!$(f)) continue;
    $(f).style.width = (max > 0 ? pct : 6) + "%";
    $(f).className = "usage-fill" + (warn ? " warn" : "");
  }
  $("usageText").textContent = max > 0 ? `${fmtSize(used)} / ${fmtSize(max)}` : `已用 ${fmtSize(used)}`;
  if ($("sideUsageText")) $("sideUsageText").textContent = max > 0 ? `${fmtSize(used)} / ${fmtSize(max)}` : `已用 ${fmtSize(used)}`;
  if ($("sideUsagePct")) $("sideUsagePct").textContent = max > 0 ? Math.round(pct) + "%" : "";
}

$("loginForm").addEventListener("submit", async (e) => {
  if ($("dlgLogin").returnValue === "cancel") return;
  e.preventDefault();
  try {
    await api("/login", { json: { username: $("loginUser").value, password: $("loginPass").value } });
    $("dlgLogin").close();
    toast("登录成功", "ok");
    await refreshMe();
    switchView("files"); loadFiles(0);
  } catch (err) { errToast(err.message); }
});
$("btnDoPassword").addEventListener("click", async (e) => {
  e.preventDefault();
  try {
    await api("/change_password", { json: { old: $("pwOld").value, new: $("pwNew").value } });
    $("dlgPassword").close();
    toast("密码已修改", "ok");
  } catch (err) { errToast(err.message); }
});

// ---------- 侧栏 / 视图切换 ----------
$("sideNav").querySelectorAll(".side-item").forEach((it) => {
  it.addEventListener("click", () => { switchView(it.dataset.view); closeSidebar(); });
});
const sidebarMobile = matchMedia("(max-width: 760px)");
$("btnMenu").addEventListener("click", () => {
  if (sidebarMobile.matches) {
    const open = $("sidebar").classList.toggle("open");
    $("sidebarScrim").classList.toggle("show", open);
    $("btnMenu").setAttribute("aria-expanded", String(open));
    return;
  }
  const collapsed = $("sidebar").classList.toggle("collapsed");
  localStorage.setItem("fs_sidebar_collapsed", collapsed ? "1" : "0");
  $("btnMenu").setAttribute("aria-expanded", String(!collapsed));
});
$("sidebarScrim").addEventListener("click", closeSidebar);
function closeSidebar() {
  $("sidebar").classList.remove("open");
  $("sidebarScrim").classList.remove("show");
  if (sidebarMobile.matches) $("btnMenu").setAttribute("aria-expanded", "false");
}
function syncSidebarMode() {
  closeSidebar();
  if (sidebarMobile.matches) {
    $("sidebar").classList.remove("collapsed");
    $("btnMenu").setAttribute("aria-expanded", "false");
  } else {
    const collapsed = localStorage.getItem("fs_sidebar_collapsed") === "1";
    $("sidebar").classList.toggle("collapsed", collapsed);
    $("btnMenu").setAttribute("aria-expanded", String(!collapsed));
  }
}
sidebarMobile.addEventListener("change", syncSidebarMode);
syncSidebarMode();

function switchView(view) {
  state.view = view;
  document.querySelectorAll(".side-item").forEach((t) => t.classList.toggle("active", t.dataset.view === view));
  for (const v of ["Files", "Favorites", "Recents", "Shares", "Tokens", "Trash", "Admin"]) {
    $("view" + v).hidden = v.toLowerCase() !== view;
  }
  clearSelection();
  if (view === "files") loadFiles(state.cwd);
  if (view === "favorites") loadFavorites();
  if (view === "recents") loadRecents();
  if (view === "shares") loadShares();
  if (view === "tokens") loadTokens();
  if (view === "trash") loadTrash();
  if (view === "admin") loadAdmin();
}
function goHome() { switchView("files"); loadFiles(0); }

// ---------- 文件列表 ----------
async function loadFiles(parent) {
  state.searching = false;
  try {
    const data = await api("/list?parent=" + parent);
    state.cwd = parent;
    state.nodes = data.nodes;
    state.breadcrumb = data.breadcrumb || [];
    state.dirEff = data.dir_eff || state.defaultAccess;
    clearSelection();
    renderBreadcrumb();
    renderFiles();
  } catch (err) { errToast(err.message); }
}

function renderBreadcrumb() {
  const el = $("breadcrumb");
  let html = `<a data-crumb="0" onclick="loadFiles(0)">全部文件</a>`;
  state.breadcrumb.forEach((b, i) => {
    const last = i === state.breadcrumb.length - 1 && !state.searching;
    html += `<span class="sep">/</span>`;
    html += last ? `<span class="crumb-last">${esc(b.name)}</span>`
                 : `<a data-crumb="${b.id}" onclick="loadFiles(${b.id})">${esc(b.name)}</a>`;
  });
  if (state.searching) html += `<span class="sep">/</span><span class="crumb-last">搜索结果</span>`;
  el.innerHTML = html;
  // 面包屑作为拖拽放置目标
  el.querySelectorAll("a[data-crumb]").forEach((a) => setupDropTarget(a, Number(a.dataset.crumb)));
}

function accessBadge(n) {
  const names = { public: "公开", login: "需登录", private: "私有" };
  const inherit = !n.access;
  let html = `<span class="badge ${n.eff_access}${inherit ? " inherit" : ""}" title="${inherit ? "继承自父文件夹" : "单独设置"}">${names[n.eff_access]}</span>`;
  if (!n.is_dir && n.daily_limit > 0) {
    html += `<span class="badge limit" title="每日限下 ${n.daily_limit} 次">限${n.today_dl}/${n.daily_limit}</span>`;
  }
  return html;
}

function sortNodes(nodes) {
  const { key, dir } = state.sort;
  return [...nodes].sort((a, b) => {
    if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1;
    let r = 0;
    if (key === "name") r = a.name.localeCompare(b.name, "zh-CN");
    else if (key === "size") r = (a.size || 0) - (b.size || 0);
    else if (key === "time") r = new Date(a.updated_at) - new Date(b.updated_at);
    return r * dir;
  });
}

function renderFiles() { state._activeNodes = state.nodes; renderInto("fileArea", state.nodes, true); updateStatus(); updateEmptyHint(); }
function updateEmptyHint() {
  const empty = state.nodes.length === 0;
  $("emptyHint").hidden = !empty;
  $("fileArea").hidden = empty;
  if (empty) {
    $("emptyText").textContent = state.searching ? "没有找到匹配的文件" : "这里还没有文件";
    $("emptySub").textContent = (!state.searching && state.user) ? "拖拽文件到这里，或点击上方「上传」" : "";
  }
}

// 把节点渲染进指定容器(网格或列表), interactive=true 时带选择/拖拽/右键
function renderInto(containerId, nodes, interactive) {
  const box = $(containerId);
  const sorted = sortNodes(nodes);
  if (state.viewMode === "grid") {
    box.className = "grid";
    box.innerHTML = sorted.map((n) => cardHTML(n)).join("");
  } else {
    box.className = "table-wrap";
    box.innerHTML = `<table class="filelist"><thead><tr>
      <th class="col-check"></th><th>名称</th><th class="col-size">大小</th>
      <th class="hide-sm">权限</th><th class="hide-sm">下载</th>
      <th class="col-time hide-sm">修改时间</th><th class="col-ops"></th>
    </tr></thead><tbody>${sorted.map((n) => rowHTML(n)).join("")}</tbody></table>`;
  }
  wireNodeEvents(box, interactive);
}

function badgesHTML(n) {
  const names = { public: "公开", login: "登录", private: "私有" };
  let b = "";
  if (n.eff_access !== "public") b += `<span class="badge ${n.eff_access} mini-dot" title="${names[n.eff_access]}">${names[n.eff_access]}</span>`;
  return b;
}
function cardHTML(n) {
  const faved = state.favIds.has(n.id);
  return `<div class="card" data-id="${n.id}" tabindex="0">
    <div class="card-check" data-check>${actIcon2check()}</div>
    ${n.can_write || faved ? `<div class="card-fav ${faved ? "on" : ""}" data-fav title="收藏">${starSvg()}</div>` : ""}
    <div class="card-thumb">${thumbHTML(n)}</div>
    <div class="card-name" title="${esc(n.name)}">${esc(n.name)}</div>
    <div class="card-sub">${n.is_dir ? "文件夹" : fmtSize(n.size)}${badgesHTML(n) ? " · " + badgesHTML(n) : ""}</div>
  </div>`;
}
function rowHTML(n) {
  const faved = state.favIds.has(n.id);
  return `<tr data-id="${n.id}">
    <td class="col-check"><input type="checkbox" class="rowcheck" data-check ${n.can_write ? "" : ""}></td>
    <td><span class="fname" data-open>${`<span class="ficon">${thumbHTML(n)}</span>`}${esc(n.name)}</span></td>
    <td class="muted">${n.is_dir ? "-" : fmtSize(n.size)}</td>
    <td class="hide-sm">${accessBadge(n)}</td>
    <td class="muted hide-sm">${n.is_dir ? "-" : n.downloads + " 次"}</td>
    <td class="muted hide-sm">${fmtTime(n.updated_at)}</td>
    <td class="ops">
      <button class="iconbtn" data-fav title="收藏" style="color:${faved ? "var(--series-4)" : ""}">${starSvg(faved)}</button>
      ${n.is_dir
        ? `<button class="iconbtn" title="打包下载" data-zip>${actIcon("zip")}</button>`
        : `<button class="iconbtn" title="下载" data-dl>${actIcon("download")}</button>`}
      ${n.can_write ? `<button class="iconbtn" title="分享" data-share>${actIcon("link")}</button>
        <button class="iconbtn" title="更多" data-more>${moreSvg()}</button>` : ""}
    </td>
  </tr>`;
}
function actIcon2check() { return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3.2" stroke-linecap="round" stroke-linejoin="round"><polyline points="20 6 9 17 4 12"/></svg>`; }
function starSvg(filled) { return `<svg viewBox="0 0 24 24" fill="${filled ? "currentColor" : "none"}" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${ACT.star}</svg>`; }
function moreSvg() { return `<svg viewBox="0 0 24 24" fill="currentColor"><circle cx="5" cy="12" r="2"/><circle cx="12" cy="12" r="2"/><circle cx="19" cy="12" r="2"/></svg>`; }

function wireNodeEvents(box, interactive) {
  box.querySelectorAll("[data-id]").forEach((el) => {
    const id = Number(el.dataset.id);
    const n = findNode(id);
    if (!n) return;
    // 打开
    const opener = el.querySelector("[data-open]") || el.querySelector(".card-thumb") || el;
    if (state.viewMode === "grid") {
      el.addEventListener("click", (e) => {
        if (e.target.closest("[data-check]") || e.target.closest("[data-fav]")) return;
        openNode(id);
      });
    } else {
      el.querySelector("[data-open]")?.addEventListener("click", () => openNode(id));
    }
    // 选择框
    el.querySelector("[data-check]")?.addEventListener("click", (e) => { e.stopPropagation(); toggleSelect(id); });
    // 收藏
    el.querySelector("[data-fav]")?.addEventListener("click", (e) => { e.stopPropagation(); toggleFav(id); });
    // 行内操作
    el.querySelector("[data-dl]")?.addEventListener("click", (e) => { e.stopPropagation(); downloadNode(id); });
    el.querySelector("[data-zip]")?.addEventListener("click", (e) => { e.stopPropagation(); zipNode(id); });
    el.querySelector("[data-share]")?.addEventListener("click", (e) => { e.stopPropagation(); openShare(id); });
    el.querySelector("[data-more]")?.addEventListener("click", (e) => { e.stopPropagation(); showContextMenu(e, id); });
    if (interactive) {
      el.addEventListener("contextmenu", (e) => { e.preventDefault(); if (!state.selection.has(id)) { clearSelection(); } showContextMenu(e, id); });
      // 拖拽移动
      el.setAttribute("draggable", "true");
      el.addEventListener("dragstart", (e) => onDragStart(e, id));
      if (n.is_dir) setupDropTarget(el, id);
    }
    if (state.selection.has(id)) el.classList.add("selected");
  });
}

// ---------- 选择 ----------
function toggleSelect(id) {
  if (state.selection.has(id)) state.selection.delete(id);
  else state.selection.add(id);
  syncSelectionUI();
}
function clearSelection() { state.selection.clear(); syncSelectionUI(); }
function syncSelectionUI() {
  document.querySelectorAll("[data-id]").forEach((el) => {
    const id = Number(el.dataset.id);
    const sel = state.selection.has(id);
    el.classList.toggle("selected", sel);
    const cb = el.querySelector("input.rowcheck"); if (cb) cb.checked = sel;
  });
  const n = state.selection.size;
  $("batchOps").hidden = n === 0;
  $("batchCount").textContent = `已选 ${n} 项`;
}
function selectedIds() { return [...state.selection]; }

$("btnBatchDelete").addEventListener("click", () => deleteNodes(selectedIds()));
$("btnBatchDownload").addEventListener("click", () => { selectedIds().forEach((id) => { const n = findNode(id); if (n && !n.is_dir) downloadNode(id); else if (n) zipNode(id); }); });
$("btnBatchMove").addEventListener("click", () => { state.moveIds = selectedIds(); state.moveMode = "move"; if (state.moveIds.length) openMoveDialog(0); });
$("btnBatchCopy").addEventListener("click", () => { state.moveIds = selectedIds(); state.moveMode = "copy"; if (state.moveIds.length) openMoveDialog(0); });

function findNode(id) {
  return state.nodes.find((n) => n.id === id) ||
    (window._auxNodes || []).find((n) => n.id === id);
}

// ---------- 视图模式 / 排序 ----------
$("viewToggle").querySelectorAll(".vt-btn").forEach((b) => {
  b.classList.toggle("active", b.dataset.mode === state.viewMode);
  b.addEventListener("click", () => {
    state.viewMode = b.dataset.mode;
    localStorage.setItem("fs_viewmode", state.viewMode);
    $("viewToggle").querySelectorAll(".vt-btn").forEach((x) => x.classList.toggle("active", x === b));
    renderFiles();
  });
});
$("sortSelect").value = state.sort.key + ":" + state.sort.dir;
$("sortSelect").addEventListener("change", (e) => {
  state.sort = parseSort(e.target.value);
  localStorage.setItem("fs_sort", e.target.value);
  renderFiles();
});

function updateStatus() {
  const nodes = state.nodes;
  const dirs = nodes.filter((n) => n.is_dir).length;
  const files = nodes.length - dirs;
  const total = nodes.reduce((s, n) => s + (n.is_dir ? 0 : n.size), 0);
  $("listStatus").textContent = nodes.length ? `${dirs} 个文件夹 · ${files} 个文件 · 共 ${fmtSize(total)}` : "";
}

// ---------- 打开 / 预览 ----------
function openNode(id) {
  const n = findNode(id);
  if (!n) return;
  if (n.is_dir) { switchView("files"); loadFiles(id); return; }
  openPreviewFor(n);
}
function previewableList() { return sortNodes(state.searching || state.view !== "files" ? state.nodes : state.nodes).filter((n) => !n.is_dir); }
function openPreviewFor(n) {
  const list = (state._activeNodes || state.nodes).filter((x) => !x.is_dir);
  state.previewList = sortNodes(list);
  state.previewIdx = state.previewList.findIndex((x) => x.id === n.id);
  showPreview();
}

function canPreview(n) {
  const m = n.mime_type || "";
  return m.startsWith("image/") || m.startsWith("video/") || m.startsWith("audio/") ||
    m.includes("pdf") || iconKind(n) === "code" || iconKind(n) === "text";
}

async function showPreview() {
  const n = state.previewList[state.previewIdx];
  if (!n) return;
  const overlay = $("previewOverlay");
  overlay.hidden = false;
  $("previewTitle").textContent = n.name;
  $("previewDownload").href = `/api/dl/${n.id}`;
  const faved = state.favIds.has(n.id);
  $("previewFav").innerHTML = starSvg(faved);
  $("previewFav").classList.toggle("faved", faved);
  $("previewFav").onclick = () => toggleFav(n.id).then(() => showPreview());
  $("previewPrev").style.visibility = state.previewIdx > 0 ? "visible" : "hidden";
  $("previewNext").style.visibility = state.previewIdx < state.previewList.length - 1 ? "visible" : "hidden";
  const body = $("previewBody");
  const m = n.mime_type || "";
  const inlineUrl = `/api/dl/${n.id}?inline=1`;
  body.innerHTML = `<div class="preview-loading">加载中…</div>`;
  // 记录最近
  api("/text/" + n.id).catch(() => {}); // 触发 recent(文本类); 图片下面单独处理
  if (m.startsWith("image/")) body.innerHTML = `<img src="${inlineUrl}">`;
  else if (m.startsWith("video/")) body.innerHTML = `<video src="${inlineUrl}" controls autoplay></video>`;
  else if (m.startsWith("audio/")) body.innerHTML = `<audio src="${inlineUrl}" controls autoplay></audio>`;
  else if (m.includes("pdf")) body.innerHTML = `<iframe src="${inlineUrl}"></iframe>`;
  else {
    try {
      const res = await fetch(inlineUrl);
      if (!res.ok) throw new Error();
      const text = (await res.text()).slice(0, 400000);
      if (/\.(md|markdown)$/i.test(n.name)) {
        body.innerHTML = `<div class="doc">${renderMarkdown(text)}</div>`;
      } else {
        const lines = text.split("\n");
        const numbered = lines.map((l, i) => `<span class="ln">${i + 1}</span>${esc(l)}`).join("\n");
        body.innerHTML = `<pre class="code">${numbered}</pre>`;
      }
    } catch (e) { body.innerHTML = `<div class="preview-loading">无法预览此文件</div>`; }
  }
}
$("previewClose").addEventListener("click", closePreview);
function closePreview() { $("previewBody").innerHTML = ""; $("previewOverlay").hidden = true; }
$("previewPrev").addEventListener("click", () => { if (state.previewIdx > 0) { state.previewIdx--; showPreview(); } });
$("previewNext").addEventListener("click", () => { if (state.previewIdx < state.previewList.length - 1) { state.previewIdx++; showPreview(); } });

function downloadNode(id) {
  window.open(`/api/dl/${id}`, "_blank");
  setTimeout(() => { if (state.view === "files" && !state.searching) refreshCurrent(); }, 800);
}
function zipNode(id) { window.open(`/api/zip/${id}`, "_blank"); }
async function copyLink(id) {
  const url = location.origin + `/api/dl/${id}`;
  try { await navigator.clipboard.writeText(url); toast("下载链接已复制", "ok"); }
  catch (e) { toast(url); }
}
function refreshCurrent() {
  if (state.view === "files") loadFiles(state.cwd);
  else if (state.view === "favorites") loadFavorites();
  else if (state.view === "recents") loadRecents();
}

// ---------- 简易 Markdown 渲染 ----------
function renderMarkdown(src) {
  const lines = src.replace(/\r/g, "").split("\n");
  let html = "", inCode = false, codeBuf = [], inList = false, listType = "";
  const inline = (t) => esc(t)
    .replace(/`([^`]+)`/g, "<code>$1</code>")
    .replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
    .replace(/(^|[^*])\*([^*]+)\*/g, "$1<em>$2</em>")
    .replace(/\[([^\]]+)\]\(([^)]+)\)/g, (m, t, u) => `<a href="${esc(u)}" target="_blank" rel="noopener">${t}</a>`);
  const closeList = () => { if (inList) { html += `</${listType}>`; inList = false; } };
  for (const line of lines) {
    if (line.trim().startsWith("```")) {
      if (inCode) { html += `<pre><code>${esc(codeBuf.join("\n"))}</code></pre>`; codeBuf = []; inCode = false; }
      else { closeList(); inCode = true; }
      continue;
    }
    if (inCode) { codeBuf.push(line); continue; }
    let m;
    if ((m = line.match(/^(#{1,6})\s+(.*)/))) { closeList(); html += `<h${m[1].length}>${inline(m[2])}</h${m[1].length}>`; }
    else if ((m = line.match(/^\s*[-*+]\s+(.*)/))) { if (!inList || listType !== "ul") { closeList(); html += "<ul>"; inList = true; listType = "ul"; } html += `<li>${inline(m[1])}</li>`; }
    else if ((m = line.match(/^\s*\d+\.\s+(.*)/))) { if (!inList || listType !== "ol") { closeList(); html += "<ol>"; inList = true; listType = "ol"; } html += `<li>${inline(m[1])}</li>`; }
    else if ((m = line.match(/^>\s?(.*)/))) { closeList(); html += `<blockquote>${inline(m[1])}</blockquote>`; }
    else if (line.trim() === "") { closeList(); }
    else { closeList(); html += `<p>${inline(line)}</p>`; }
  }
  if (inCode) html += `<pre><code>${esc(codeBuf.join("\n"))}</code></pre>`;
  closeList();
  return html;
}

// ---------- 收藏 ----------
async function loadFavIds() {
  try { const d = await api("/favorites"); state.favIds = new Set(d.fav_ids || []); } catch (e) {}
}
async function toggleFav(id) {
  try {
    const d = await api("/favorite", { json: { node_id: id } });
    if (d.fav) state.favIds.add(id); else state.favIds.delete(id);
    // 局部刷新收藏图标
    document.querySelectorAll(`[data-id="${id}"] [data-fav]`).forEach((el) => {
      el.classList.toggle("on", d.fav);
      el.innerHTML = starSvg(d.fav);
      el.style.color = d.fav ? "var(--series-4)" : "";
    });
    if (state.view === "favorites") loadFavorites();
  } catch (err) { errToast(err.message); }
}
async function loadFavorites() {
  try {
    const d = await api("/favorites");
    state.favIds = new Set(d.fav_ids || []);
    window._auxNodes = d.nodes;
    state._activeNodes = d.nodes;
    renderInto("favArea", d.nodes, false);
    $("favEmpty").hidden = d.nodes.length > 0;
    $("favArea").hidden = d.nodes.length === 0;
  } catch (err) { errToast(err.message); }
}
async function loadRecents() {
  try {
    const d = await api("/recents");
    window._auxNodes = d.nodes;
    state._activeNodes = d.nodes;
    renderInto("recentArea", d.nodes, false);
    $("recentEmpty").hidden = d.nodes.length > 0;
    $("recentArea").hidden = d.nodes.length === 0;
  } catch (err) { errToast(err.message); }
}

// ---------- 上传 ----------
const uploadQueue = [];
let activeUploads = 0;
const MAX_CONCURRENT = 3;
const CHUNK_THRESHOLD = 32 * 1024 * 1024; // 超过 32MB 走分片

$("btnUpload").addEventListener("click", () => $("fileInput").click());
$("fileInput").addEventListener("change", () => { [...$("fileInput").files].forEach((f) => queueUpload(f, state.cwd)); $("fileInput").value = ""; });
$("btnUploadDir").addEventListener("click", () => $("dirInput").click());
$("dirInput").addEventListener("change", () => { uploadDirectory([...$("dirInput").files]); $("dirInput").value = ""; });

async function uploadDirectory(files) {
  if (!files.length) return;
  const dirCache = new Map([["", state.cwd]]);
  async function ensureDir(path) {
    if (dirCache.has(path)) return dirCache.get(path);
    const idx = path.lastIndexOf("/");
    const parentPath = idx >= 0 ? path.slice(0, idx) : "";
    const name = idx >= 0 ? path.slice(idx + 1) : path;
    const parent = await ensureDir(parentPath);
    const data = await api("/mkdir", { json: { parent, name, merge: true } });
    dirCache.set(path, data.node.id);
    return data.node.id;
  }
  try {
    for (const f of files) {
      const rel = f.webkitRelativePath || f.name;
      const idx = rel.lastIndexOf("/");
      const parent = await ensureDir(idx >= 0 ? rel.slice(0, idx) : "");
      queueUpload(f, parent);
    }
  } catch (err) { errToast("创建文件夹失败: " + err.message); }
}

const dropzone = $("dropzone");
["dragenter", "dragover"].forEach((ev) => dropzone.addEventListener(ev, (e) => {
  if (!state.user || e.dataTransfer.types.includes("application/fs-node")) return;
  e.preventDefault(); dropzone.classList.add("dragover");
}));
["dragleave", "drop"].forEach((ev) => dropzone.addEventListener(ev, (e) => {
  e.preventDefault();
  if (ev === "dragleave" && e.relatedTarget && dropzone.contains(e.relatedTarget)) return;
  dropzone.classList.remove("dragover");
}));
dropzone.addEventListener("drop", (e) => {
  if (!state.user || e.dataTransfer.types.includes("application/fs-node")) return;
  const items = e.dataTransfer.items;
  if (items && items.length && items[0].webkitGetAsEntry) {
    const entries = [...items].map((it) => it.webkitGetAsEntry()).filter(Boolean);
    if (entries.some((en) => en.isDirectory)) { dropEntries(entries); return; }
  }
  [...e.dataTransfer.files].filter((f) => f.size > 0 || f.type).forEach((f) => queueUpload(f, state.cwd));
});
// 拖入文件夹(webkit entries)
async function dropEntries(entries) {
  const dirCache = new Map();
  async function ensure(path, parentId) {
    if (path === "") return state.cwd;
    if (dirCache.has(path)) return dirCache.get(path);
    const d = await api("/mkdir", { json: { parent: parentId, name: path.split("/").pop(), merge: true } });
    dirCache.set(path, d.node.id);
    return d.node.id;
  }
  async function walk(entry, path, parentId) {
    if (entry.isFile) {
      entry.file((f) => queueUpload(f, parentId));
    } else if (entry.isDirectory) {
      const dirId = await api("/mkdir", { json: { parent: parentId, name: entry.name, merge: true } }).then((d) => d.node.id);
      const reader = entry.createReader();
      reader.readEntries(async (children) => { for (const ch of children) await walk(ch, path + "/" + entry.name, dirId); });
    }
  }
  for (const en of entries) await walk(en, "", state.cwd);
}

function queueUpload(file, parent) {
  if (state.maxUpload > 0 && file.size > state.maxUpload) { errToast(`${file.name} 超过单文件上限 ${fmtSize(state.maxUpload)}`); return; }
  uploadQueue.push({ file, parent });
  showDock();
  pumpUploads();
}
function pumpUploads() {
  while (activeUploads < MAX_CONCURRENT && uploadQueue.length) startUpload(uploadQueue.shift());
}
function showDock() { $("uploadDock").hidden = false; }
$("dockHead").addEventListener("click", () => $("uploadDock").classList.toggle("collapsed"));
let dockActive = 0;
function makeDockItem(name) {
  const item = document.createElement("div");
  item.className = "up-item";
  item.innerHTML = `<span class="up-name">${esc(name)}</span><div class="up-bar"><div class="up-fill"></div></div><span class="up-status">等待</span>`;
  $("dockBody").prepend(item);
  dockActive++;
  return item;
}
function finishDockItem(item, ok, msg) {
  item.classList.add(ok ? "done" : "error");
  item.querySelector(".up-status").textContent = ok ? "完成" : (msg || "失败");
  if (ok) item.querySelector(".up-fill").style.width = "100%";
  setTimeout(() => { item.remove(); if (--dockActive <= 0) { $("uploadDock").hidden = true; } }, ok ? 2500 : 5000);
}

function startUpload({ file, parent }) {
  activeUploads++;
  const item = makeDockItem(file.name);
  const done = (ok, msg) => { activeUploads--; finishDockItem(item, ok, msg); if (ok && parent === state.cwd && state.view === "files" && !state.searching) refreshCurrent(); if (ok) refreshMe(); pumpUploads(); };
  const storageType = $("storageSelect").hidden ? "" : $("storageSelect").value;
  if (state.user?.is_admin && storageType === "oss") directOSSUpload(file, parent, item, done);
  else if (file.size > CHUNK_THRESHOLD) chunkedUpload(file, parent, item, done);
  else simpleUpload(file, parent, item, done);
}
async function directOSSUpload(file, parent, item, done) {
  const fill = item.querySelector(".up-fill"), status = item.querySelector(".up-status");
  try {
    status.textContent = "准备直传";
    const init = await api("/admin/upload/oss/init", { json: { parent, name: file.name, size: file.size } });
    await new Promise((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open("PUT", init.upload_url);
      Object.entries(init.headers || {}).forEach(([name, value]) => xhr.setRequestHeader(name, value));
      xhr.upload.onprogress = (e) => {
        if (!e.lengthComputable) return;
        const p = Math.round(e.loaded / e.total * 100);
        fill.style.width = p + "%";
        status.textContent = `OSS 直传 ${p}%`;
      };
      xhr.onerror = () => reject(new Error("OSS 直传失败，请检查 Bucket CORS 与 Endpoint"));
      xhr.onload = () => {
        if (xhr.status >= 200 && xhr.status < 300) resolve();
        else reject(new Error(`OSS 直传失败 (${xhr.status})`));
      };
      xhr.send(file);
    });
    status.textContent = "校验中";
    await api("/admin/upload/oss/finish", { json: { id: init.upload_id } });
    done(true);
  } catch (err) {
    done(false, "失败");
    errToast(err.message);
  }
}
function simpleUpload(file, parent, item, done) {
  const fill = item.querySelector(".up-fill"), status = item.querySelector(".up-status");
  const fd = new FormData();
  fd.append("parent", parent);
  fd.append("storage", $("storageSelect").hidden ? "" : $("storageSelect").value);
  fd.append("files", file);
  const xhr = new XMLHttpRequest();
  xhr.open("POST", "/api/upload");
  xhr.upload.onprogress = (e) => { if (e.lengthComputable) { const p = Math.round(e.loaded / e.total * 100); fill.style.width = p + "%"; status.textContent = p + "%"; } };
  xhr.onloadend = () => {
    if (xhr.status === 200) done(true);
    else { let msg = xhr.status === 0 ? "网络错误" : "失败"; try { msg = JSON.parse(xhr.responseText).error || msg; } catch (e) {} done(false, msg); errToast(msg); }
  };
  xhr.send(fd);
}
async function chunkedUpload(file, parent, item, done) {
  const fill = item.querySelector(".up-fill"), status = item.querySelector(".up-status");
  try {
    const init = await api("/upload/init", { json: { parent, name: file.name, size: file.size, storage: $("storageSelect").hidden ? "" : $("storageSelect").value } });
    const { upload_id, chunk_size, chunks } = init;
    // 断点续传: 查已有分片
    let have = new Set();
    try { const st = await api("/upload/status?id=" + upload_id); have = new Set(st.received); } catch (e) {}
    for (let i = 0; i < chunks; i++) {
      if (have.has(i)) { fill.style.width = Math.round((i + 1) / chunks * 100) + "%"; continue; }
      const start = i * chunk_size, end = Math.min(file.size, start + chunk_size);
      const blob = file.slice(start, end);
      const res = await fetch(`/api/upload/chunk?id=${upload_id}&index=${i}`, { method: "PUT", body: blob });
      if (!res.ok) throw new Error("分片 " + i + " 上传失败");
      const p = Math.round((i + 1) / chunks * 100);
      fill.style.width = p + "%"; status.textContent = p + "%";
    }
    status.textContent = "合并中";
    await api("/upload/finish", { json: { id: upload_id } });
    done(true);
  } catch (err) { done(false, "失败"); errToast(err.message); }
}

// ---------- 新建 / 重命名 / 删除 / 移动 / 复制 ----------
$("btnMkdir").addEventListener("click", async () => {
  const name = await promptDialog("新建文件夹", "");
  if (!name) return;
  try { await api("/mkdir", { json: { parent: state.cwd, name } }); loadFiles(state.cwd); }
  catch (err) { errToast(err.message); }
});
$("btnNewText").addEventListener("click", async () => {
  const name = await promptDialog("新建文本文件", "新文档.md");
  if (!name) return;
  try {
    const d = await api("/newtext", { json: { parent: state.cwd, name } });
    loadFiles(state.cwd);
    openEditor(d.node.id, d.node.name);
  } catch (err) { errToast(err.message); }
});

async function renameNode(id) {
  const n = findNode(id);
  const name = await promptDialog("重命名", n ? n.name : "");
  if (!name) return;
  try { await api("/rename", { json: { id, name } }); refreshCurrent(); }
  catch (err) { errToast(err.message); }
}
async function deleteNodes(ids) {
  if (!ids.length) return;
  try { await api("/delete", { json: { ids } }); toast("已移入回收站", "ok"); clearSelection(); refreshCurrent(); refreshMe(); }
  catch (err) { errToast(err.message); }
}

// 移动 / 复制目标选择
async function openMoveDialog(dirId) {
  state.moveCwd = dirId;
  $("moveTitle").textContent = state.moveMode === "copy" ? "复制到…" : "移动到…";
  $("btnDoMove").textContent = state.moveMode === "copy" ? "复制到此处" : "移动到此处";
  const data = await api("/list?parent=" + dirId);
  let html = `<a onclick="openMoveDialog(0)">全部文件</a>`;
  for (const b of data.breadcrumb || []) html += `<span class="sep">/</span><a onclick="openMoveDialog(${b.id})">${esc(b.name)}</a>`;
  $("moveBreadcrumb").innerHTML = html;
  const dirs = data.nodes.filter((n) => n.is_dir && !state.moveIds.includes(n.id));
  $("moveList").innerHTML = dirs.length
    ? dirs.map((d) => `<div class="mv-item" onclick="openMoveDialog(${d.id})">${iconSVG(d, 22)} ${esc(d.name)}</div>`).join("")
    : `<div class="mv-item muted">（没有子文件夹）</div>`;
  if (!$("dlgMove").open) $("dlgMove").showModal();
}
$("btnDoMove").addEventListener("click", async () => {
  try {
    const ep = state.moveMode === "copy" ? "/copy" : "/move";
    await api(ep, { json: { ids: state.moveIds, target: state.moveCwd } });
    $("dlgMove").close();
    toast(state.moveMode === "copy" ? "复制完成" : "移动完成", "ok");
    clearSelection(); refreshCurrent(); refreshMe();
  } catch (err) { errToast(err.message); }
});

// ---------- 拖拽移动 ----------
function onDragStart(e, id) {
  const ids = state.selection.has(id) ? selectedIds() : [id];
  e.dataTransfer.setData("application/fs-node", JSON.stringify(ids));
  e.dataTransfer.effectAllowed = "move";
}
function setupDropTarget(el, targetId) {
  el.addEventListener("dragover", (e) => {
    if (!e.dataTransfer.types.includes("application/fs-node")) return;
    e.preventDefault(); el.classList.add("drop-target");
  });
  el.addEventListener("dragleave", () => el.classList.remove("drop-target"));
  el.addEventListener("drop", async (e) => {
    if (!e.dataTransfer.types.includes("application/fs-node")) return;
    e.preventDefault(); e.stopPropagation(); el.classList.remove("drop-target");
    const ids = JSON.parse(e.dataTransfer.getData("application/fs-node"));
    if (ids.includes(targetId)) return;
    try { await api("/move", { json: { ids, target: targetId } }); toast("移动完成", "ok"); clearSelection(); refreshCurrent(); }
    catch (err) { errToast(err.message); }
  });
}

// ---------- 右键菜单 ----------
function showContextMenu(e, id) {
  const n = findNode(id);
  if (!n) return;
  const menu = $("ctxMenu");
  const ids = state.selection.has(id) && state.selection.size > 1 ? selectedIds() : [id];
  const multi = ids.length > 1;
  let items = [];
  if (!multi) {
    if (n.is_dir) items.push(["打包下载", "zip", () => zipNode(id)]);
    else { items.push(["下载", "download", () => downloadNode(id)]); items.push(["复制下载链接", "copy", () => copyLink(id)]); }
    if (!n.is_dir && canPreview(n)) items.push(["预览", "star", () => openNode(id)]);
    if (!n.is_dir && iconKind(n) === "text" || (!n.is_dir && iconKind(n) === "code")) { if (n.can_write) items.push(["在线编辑", "edit", () => openEditor(id, n.name)]); }
    if (!n.is_dir && /\.zip$/i.test(n.name) && n.can_write) items.push(["解压到此处", "extract", () => extractNode(id)]);
    items.push([state.favIds.has(id) ? "取消收藏" : "收藏", "star", () => toggleFav(id)]);
    if (n.can_write) {
      items.push(["sep"]);
      items.push(["分享", "link", () => openShare(id)]);
      items.push(["权限设置", "lock", () => openPerm(id)]);
      items.push(["重命名", "edit", () => renameNode(id)]);
    }
  }
  if (n.can_write || multi) {
    items.push(["sep"]);
    items.push(["复制到…", "copy", () => { state.moveIds = ids; state.moveMode = "copy"; openMoveDialog(0); }]);
    items.push(["移动到…", "move", () => { state.moveIds = ids; state.moveMode = "move"; openMoveDialog(0); }]);
    items.push(["删除", "trash", () => deleteNodes(ids), true]);
  }
  menu.innerHTML = items.map((it) => it[0] === "sep" ? `<div class="ctx-sep"></div>` :
    `<div class="ctx-item${it[3] ? " danger" : ""}" data-act>${actIcon(it[1])}${it[0]}</div>`).join("");
  const acts = items.filter((it) => it[0] !== "sep");
  menu.querySelectorAll("[data-act]").forEach((el, i) => el.addEventListener("click", () => { hideContextMenu(); acts[i][2](); }));
  menu.hidden = false;
  const mw = 190, mh = menu.offsetHeight || 300;
  let x = e.clientX, y = e.clientY;
  if (x + mw > innerWidth) x = innerWidth - mw - 8;
  if (y + mh > innerHeight) y = innerHeight - mh - 8;
  menu.style.left = x + "px"; menu.style.top = y + "px";
}
function hideContextMenu() { $("ctxMenu").hidden = true; }
document.addEventListener("click", hideContextMenu);
document.addEventListener("scroll", hideContextMenu, true);

async function extractNode(id) {
  toast("正在解压…");
  try { const d = await api("/extract", { json: { id } }); toast(`解压完成: ${d.extracted} 个文件`, "ok"); refreshCurrent(); refreshMe(); }
  catch (err) { errToast(err.message); }
}

// ---------- 在线编辑 ----------
let editorNodeId = 0;
async function openEditor(id, name) {
  editorNodeId = id;
  $("editorName").textContent = name;
  $("editorStatus").textContent = "加载中…";
  $("editorArea").value = "";
  $("dlgEditor").showModal();
  try { const d = await api("/text/" + id); $("editorArea").value = d.content; $("editorStatus").textContent = d.can_write ? "" : "只读"; $("btnEditorSave").disabled = !d.can_write; }
  catch (err) { $("editorStatus").textContent = "加载失败"; errToast(err.message); }
}
$("btnEditorSave").addEventListener("click", async () => {
  $("editorStatus").textContent = "保存中…";
  try { const d = await api("/text/" + editorNodeId, { json: { content: $("editorArea").value } }); $("editorStatus").textContent = "已保存 " + fmtSize(d.size); refreshCurrent(); refreshMe(); }
  catch (err) { $("editorStatus").textContent = "保存失败"; errToast(err.message); }
});
$("btnEditorClose").addEventListener("click", () => $("dlgEditor").close());
$("editorArea").addEventListener("keydown", (e) => {
  if ((e.metaKey || e.ctrlKey) && e.key === "s") { e.preventDefault(); $("btnEditorSave").click(); }
  if (e.key === "Tab") { e.preventDefault(); const t = e.target, s = t.selectionStart; t.value = t.value.slice(0, s) + "  " + t.value.slice(t.selectionEnd); t.selectionStart = t.selectionEnd = s + 2; }
});

// ---------- 权限 ----------
let permTarget = 0;
function openPerm(id) {
  const n = findNode(id);
  if (!n) return;
  permTarget = id;
  $("permName").textContent = n.name;
  const names = { public: "公开", login: "需登录", private: "私有" };
  $("permInherit").textContent = names[state.dirEff] || "公开";
  document.querySelectorAll('input[name="perm"]').forEach((r) => (r.checked = r.value === (n.access || "")));
  $("permLimit").value = n.daily_limit || 0;
  $("permLimitField").hidden = n.is_dir;
  const showOSSDirect = !!(state.user?.is_admin && !n.is_dir && n.storage_type === "oss");
  $("permOSSDirectField").hidden = !showOSSDirect;
  $("permOSSDirectLimit").value = n.oss_direct_limit || 0;
  $("permOSSDirectUsed").textContent = `已签发 ${n.oss_direct_downloads || 0} 次匿名 OSS 直链。调高上限可继续开放，设为 0 立即停止。`;
  $("dlgPerm").showModal();
}
$("permOk").addEventListener("click", async (e) => {
  e.preventDefault();
  const access = document.querySelector('input[name="perm"]:checked')?.value ?? "";
  try {
    const payload = { id: permTarget, access, daily_limit: Number($("permLimit").value) || 0 };
    if (!$("permOSSDirectField").hidden) payload.oss_direct_limit = Number($("permOSSDirectLimit").value) || 0;
    await api("/perm", { json: payload });
    $("dlgPerm").close(); toast("权限已更新", "ok"); refreshCurrent();
  } catch (err) { errToast(err.message); }
});

// ---------- 分享 ----------
let shareTarget = 0;
function openShare(id) {
  const n = findNode(id);
  if (!n) return;
  shareTarget = id;
  $("shareName").textContent = n.name;
  $("shareCode").value = ""; $("shareExpire").value = "0"; $("shareMax").value = "0";
  $("shareAllowUpload").checked = false;
  $("shareUploadRow").hidden = !n.is_dir;
  $("dlgShare").showModal();
}
$("btnRandCode").addEventListener("click", () => { $("shareCode").value = String(Math.floor(1000 + Math.random() * 9000)); });
$("shareOk").addEventListener("click", async (e) => {
  e.preventDefault();
  try {
    const data = await api("/share", { json: {
      node_id: shareTarget, password: $("shareCode").value.trim(),
      expires_hours: Number($("shareExpire").value), max_downloads: Number($("shareMax").value) || 0,
      allow_upload: $("shareAllowUpload").checked,
    }});
    $("dlgShare").close();
    const url = location.origin + data.url;
    $("shareUrl").value = url;
    $("shareQR").src = "/api/qr?text=" + encodeURIComponent(url);
    const code = data.share.password;
    $("shareCodeRow").hidden = !code;
    $("shareCodeShow").textContent = code;
    $("dlgShareResult").showModal();
    if (state.view === "shares") loadShares();
  } catch (err) { errToast(err.message); }
});
$("btnCopyShare").addEventListener("click", async () => {
  let text = $("shareUrl").value;
  if (!$("shareCodeRow").hidden) text += "  提取码: " + $("shareCodeShow").textContent;
  try { await navigator.clipboard.writeText(text); toast("已复制", "ok"); }
  catch (e) { $("shareUrl").select(); document.execCommand("copy"); toast("已复制", "ok"); }
});

async function loadShares() {
  const data = await api("/shares");
  const body = $("shareBody");
  body.innerHTML = data.shares.map((s) => `
    <tr>
      <td><span class="fname">${iconSVG({ is_dir: s.is_dir, name: s.node_name }, 24)} ${esc(s.node_name)}${s.allow_upload ? ' <span class="badge login mini-dot">收集箱</span>' : ""}</span></td>
      <td><a href="/s/${s.token}" target="_blank" style="color:var(--primary-ink)">/s/${s.token}</a></td>
      <td class="hide-sm">${s.password ? esc(s.password) : '<span class="muted">无</span>'}</td>
      <td class="muted hide-sm">${s.downloads}${s.max_downloads > 0 ? " / " + s.max_downloads : ""} 次</td>
      <td class="muted hide-sm">${s.expires_at ? fmtTime(s.expires_at) : "永久"}</td>
      <td class="ops"><button class="btn mini" onclick="qrShare('${s.token}')">二维码</button><button class="btn mini danger" onclick="deleteShare(${s.id})">取消</button></td>
    </tr>`).join("");
  $("shareEmpty").hidden = data.shares.length > 0;
  document.querySelector("#viewShares .table-wrap").hidden = data.shares.length === 0;
}
function qrShare(token) {
  const url = location.origin + "/s/" + token;
  $("shareUrl").value = url; $("shareQR").src = "/api/qr?text=" + encodeURIComponent(url);
  $("shareCodeRow").hidden = true; $("dlgShareResult").showModal();
}
async function deleteShare(id) {
  try { await api("/share/delete", { json: { id } }); loadShares(); }
  catch (err) { errToast(err.message); }
}

// ---------- API 令牌 ----------
async function loadTokens() {
  $("tokenSample").textContent = `# 上传文件到「备份」目录\ncurl -H "Authorization: Bearer <令牌>" \\\n     -T ./db.tar.gz "${location.origin}/api/put?path=备份/db.tar.gz"`;
  const d = await api("/tokens");
  $("tokenBody").innerHTML = d.tokens.map((t) => `
    <tr>
      <td><span class="fname">${actIcon("key")} ${esc(t.name)}</span></td>
      <td class="muted hide-sm">${t.last_used_at ? fmtTime(t.last_used_at) : "从未"}</td>
      <td class="muted hide-sm">${fmtTime(t.created_at)}</td>
      <td class="ops"><button class="btn mini danger" onclick="deleteToken(${t.id})">删除</button></td>
    </tr>`).join("");
  $("tokenEmpty").hidden = d.tokens.length > 0;
  document.querySelector("#viewTokens .table-wrap").hidden = d.tokens.length === 0;
}
$("btnAddToken").addEventListener("click", async () => {
  const name = await promptDialog("令牌名称 (便于识别用途)", "我的脚本");
  if (name === null) return;
  try {
    const d = await api("/tokens", { json: { name } });
    $("tokenValue").value = d.token;
    $("dlgTokenResult").showModal();
    loadTokens();
  } catch (err) { errToast(err.message); }
});
$("btnCopyToken").addEventListener("click", async () => {
  try { await navigator.clipboard.writeText($("tokenValue").value); toast("已复制", "ok"); }
  catch (e) { $("tokenValue").select(); document.execCommand("copy"); toast("已复制", "ok"); }
});
async function deleteToken(id) {
  if (!(await confirmDialog("删除此令牌？使用它的脚本将立即失效。"))) return;
  try { await api("/tokens/delete", { json: { id } }); loadTokens(); }
  catch (err) { errToast(err.message); }
}

// ---------- 回收站 ----------
async function loadTrash() {
  const data = await api("/trash");
  $("trashBody").innerHTML = data.nodes.map((n) => `
    <tr>
      <td><span class="fname">${iconSVG(n, 26)}${esc(n.name)}</span></td>
      <td class="muted">${n.is_dir ? "-" : fmtSize(n.size)}</td>
      <td class="muted hide-sm">${fmtTime(n.deleted_at)}</td>
      <td class="ops">
        <button class="btn mini" onclick="restoreTrash(${n.id})">恢复</button>
        <button class="btn mini danger" onclick="purgeTrash([${n.id}])">彻底删除</button>
      </td>
    </tr>`).join("");
  $("trashEmpty").hidden = data.nodes.length > 0;
  document.querySelector("#viewTrash .table-wrap").hidden = data.nodes.length === 0;
}
async function restoreTrash(id) {
  try { await api("/trash/restore", { json: { ids: [id] } }); toast("已恢复", "ok"); loadTrash(); }
  catch (err) { errToast(err.message); }
}
async function purgeTrash(ids) {
  if (!(await confirmDialog("彻底删除后无法恢复，确定吗？"))) return;
  try { await api("/trash/purge", { json: { ids } }); toast("已彻底删除", "ok"); loadTrash(); refreshMe(); }
  catch (err) { errToast(err.message); }
}
$("btnPurgeAll").addEventListener("click", () => purgeTrash([]));

// ---------- 管理后台 ----------
$("adminTabs").querySelectorAll(".atab").forEach((t) => {
  t.addEventListener("click", () => {
    $("adminTabs").querySelectorAll(".atab").forEach((x) => x.classList.toggle("active", x === t));
    for (const p of ["Dash", "Users", "Audit", "Settings"]) $("apanel" + p).hidden = p.toLowerCase() !== t.dataset.atab;
    if (t.dataset.atab === "users") loadUsers();
    if (t.dataset.atab === "audit") loadAudit(1);
    if (t.dataset.atab === "settings") loadSettings();
  });
});
async function loadAdmin() {
  const data = await api("/admin/stats");
  const cards = [
    ["文件", data.file_count], ["文件夹", data.dir_count], ["用户", data.user_count],
    ["分享", data.share_count], ["回收站", data.trash_count], ["总下载", data.total_downloads],
    ["已用空间", fmtSize(data.used_bytes)],
    ["本地 / OSS", fmtSize(data.local_bytes) + " / " + fmtSize(data.oss_bytes)],
  ];
  $("statsBox").innerHTML = cards.map(([l, v]) => `<div class="stat-card"><div class="lbl">${l}</div><div class="num">${v}</div></div>`).join("");
  $("topBody").innerHTML = (data.top_downloads || []).map((n, i) => `
    <tr><td class="muted" style="width:40px">${i + 1}</td>
    <td><span class="fname">${iconSVG(n, 24)}${esc(n.name)}</span></td>
    <td class="muted" style="width:120px">${n.downloads} 次</td></tr>`).join("") || `<tr><td class="muted">暂无下载记录</td></tr>`;
  renderTypeChart(data.type_dist || []);
  try { const t = await api("/admin/trend?days=14"); renderTrendChart(t); } catch (e) {}
}

// 类型分布: 水平条形图(每类一色, dataviz 分类色)
function renderTypeChart(dist) {
  const el = $("typeChart");
  if (!dist.length) { el.innerHTML = `<div class="muted">暂无文件</div>`; return; }
  const colorMap = { image: "--series-3", video: "--series-7", audio: "--series-5", pdf: "--series-8", archive: "--series-2", text: "--series-1", other: "--muted" };
  const max = Math.max(...dist.map((d) => d.count));
  el.innerHTML = `<div class="type-bars">${dist.map((d) => {
    const c = `var(${colorMap[d.key] || "--series-1"})`;
    const w = Math.max(4, (d.count / max) * 100);
    return `<div class="type-row"><span class="tr-label">${esc(d.label)}</span>
      <div class="tr-track"><div class="tr-fill" style="width:${w}%;background:${c}"></div></div>
      <span class="tr-val">${d.count} · ${fmtSize(d.bytes)}</span></div>`;
  }).join("")}</div>`;
}

// 趋势: 双折线(上传/下载), 一条 series-1 一条 series-2, 带图例
function renderTrendChart(t) {
  const el = $("trendChart");
  const labels = t.labels || [], dl = t.downloads || [], up = t.uploads || [];
  const W = 560, H = 220, padL = 34, padR = 12, padT = 12, padB = 26;
  const maxV = Math.max(1, ...dl, ...up);
  const n = labels.length;
  const x = (i) => padL + (n <= 1 ? 0 : (i / (n - 1)) * (W - padL - padR));
  const y = (v) => padT + (1 - v / maxV) * (H - padT - padB);
  const line = (arr) => arr.map((v, i) => (i ? "L" : "M") + x(i).toFixed(1) + " " + y(v).toFixed(1)).join(" ");
  const gridY = [0, 0.5, 1].map((f) => { const gv = maxV * f; const yy = y(gv); return `<line x1="${padL}" y1="${yy}" x2="${W - padR}" y2="${yy}" stroke="var(--border)" stroke-width="1"/><text x="${padL - 6}" y="${yy + 3}" text-anchor="end" font-size="10" fill="var(--muted)">${Math.round(gv)}</text>`; }).join("");
  const xlabels = labels.map((l, i) => (i % Math.ceil(n / 7) === 0 || i === n - 1) ? `<text x="${x(i)}" y="${H - 8}" text-anchor="middle" font-size="10" fill="var(--muted)">${l}</text>` : "").join("");
  const dots = (arr, color) => arr.map((v, i) => `<circle cx="${x(i)}" cy="${y(v)}" r="2.6" fill="${color}"/>`).join("");
  el.innerHTML = `<svg viewBox="0 0 ${W} ${H}">
    ${gridY}${xlabels}
    <path d="${line(dl)}" fill="none" stroke="var(--series-1)" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/>
    <path d="${line(up)}" fill="none" stroke="var(--series-2)" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/>
    ${dots(dl, "var(--series-1)")}${dots(up, "var(--series-2)")}
  </svg>
  <div class="legend"><span class="legend-item"><span class="legend-dot" style="background:var(--series-1)"></span>下载</span><span class="legend-item"><span class="legend-dot" style="background:var(--series-2)"></span>上传</span></div>`;
}

async function loadUsers() {
  const data = await api("/admin/users");
  $("userBody").innerHTML = data.users.map((u) => `
    <tr>
      <td><span class="fname">${avatarMini(u.username)}${esc(u.username)}</span></td>
      <td>${u.is_admin ? '<span class="badge private">管理员</span>' : '<span class="badge public">普通用户</span>'}</td>
      <td class="muted hide-sm">${fmtTime(u.created_at)}</td>
      <td class="ops">
        <button class="btn mini" onclick="resetUserPw(${u.id})">重置密码</button>
        ${u.id !== state.user.id ? `<button class="btn mini danger" onclick="deleteUser(${u.id})">删除</button>` : ""}
      </td>
    </tr>`).join("");
}
function avatarMini(name) { return `<span class="avatar" style="width:22px;height:22px;font-size:10px">${esc(name.slice(0, 1).toUpperCase())}</span>`; }
$("btnAddUser").addEventListener("click", () => { $("newUserName").value = ""; $("newUserPass").value = ""; $("newUserAdmin").checked = false; $("dlgUser").showModal(); });
$("userOk").addEventListener("click", async (e) => {
  e.preventDefault();
  try { await api("/admin/users", { json: { username: $("newUserName").value, password: $("newUserPass").value, is_admin: $("newUserAdmin").checked } }); $("dlgUser").close(); toast("用户已创建", "ok"); loadUsers(); }
  catch (err) { errToast(err.message); }
});
async function resetUserPw(id) {
  const pw = await promptDialog("输入新密码 (至少 6 位)");
  if (!pw) return;
  try { await api("/admin/users/reset_password", { json: { id, password: pw } }); toast("密码已重置", "ok"); }
  catch (err) { errToast(err.message); }
}
async function deleteUser(id) {
  if (!(await confirmDialog("确定删除该用户？其文件仍会保留。"))) return;
  try { await api("/admin/users/delete", { json: { id } }); loadUsers(); }
  catch (err) { errToast(err.message); }
}

// 审计日志
let auditPage = 1;
async function loadAudit(page) {
  auditPage = page;
  const act = $("auditFilter").value, q = $("auditSearch").value.trim();
  const d = await api(`/admin/audit?page=${page}&action=${encodeURIComponent(act)}&q=${encodeURIComponent(q)}`);
  const actNames = { login: "登录", login_fail: "登录失败", logout: "退出", upload: "上传", download: "下载", delete: "删除", copy: "复制", share: "分享", share_upload: "收集上传", edit: "编辑", extract: "解压", perm: "权限", token: "令牌", settings: "设置", purge: "彻底删除" };
  $("auditBody").innerHTML = d.logs.map((l) => `
    <tr>
      <td class="muted">${fmtTime(l.created_at)}</td>
      <td>${esc(l.username || "-")}</td>
      <td><span class="badge ${l.action === "login_fail" || l.action === "delete" || l.action === "purge" ? "private" : "public"} mini-dot">${actNames[l.action] || l.action}</span></td>
      <td class="muted hide-sm">${esc(l.detail || "")}</td>
      <td class="muted hide-sm">${esc(l.ip || "")}</td>
    </tr>`).join("") || `<tr><td class="muted" colspan="5">暂无记录</td></tr>`;
  const totalPages = Math.max(1, Math.ceil(d.total / d.page_size));
  $("auditPager").innerHTML = `
    <button class="btn mini" ${page <= 1 ? "disabled" : ""} onclick="loadAudit(${page - 1})">上一页</button>
    <span>第 ${page} / ${totalPages} 页 · 共 ${d.total} 条</span>
    <button class="btn mini" ${page >= totalPages ? "disabled" : ""} onclick="loadAudit(${page + 1})">下一页</button>`;
}
let auditTimer;
$("auditFilter").addEventListener("change", () => loadAudit(1));
$("auditSearch").addEventListener("input", () => { clearTimeout(auditTimer); auditTimer = setTimeout(() => loadAudit(1), 300); });

// 站点设置
async function loadSettings() {
  const d = await api("/admin/settings");
  $("setSiteName").value = d.site_name || "";
  $("setAnnounce").value = d.announcement || "";
  $("setDefaultAccess").value = d.default_access || "";
  $("setTrashDays").value = d.trash_auto_days || 0;
  $("setLocalMaxGB").value = d.local_max_gb ?? 0;
  $("setDefaultStorage").value = d.default_storage || "local";
  $("setOSSEnabled").checked = !!d.oss_enabled;
  $("setOSSEndpoint").value = d.oss_endpoint || "";
  $("setOSSBucket").value = d.oss_bucket || "";
  $("setOSSKeyID").value = d.oss_access_key_id || "";
  $("setOSSKeySecret").value = "";
  $("setOSSKeySecret").placeholder = d.oss_secret_set ? "已保存（留空不修改）" : "请输入 AccessKey Secret";
  $("setOSSPrefix").value = d.oss_prefix || "";
  syncOSSSettingsForm();
}
function syncOSSSettingsForm() {
  const enabled = $("setOSSEnabled").checked;
  $("ossSettingsFields").classList.toggle("disabled", !enabled);
  $("ossSettingsFields").querySelectorAll("input").forEach((el) => (el.disabled = !enabled));
  $("setDefaultStorage").querySelector('option[value="oss"]').disabled = !enabled;
  if (!enabled && $("setDefaultStorage").value === "oss") $("setDefaultStorage").value = "local";
}
$("setOSSEnabled").addEventListener("change", syncOSSSettingsForm);
$("btnSaveSettings").addEventListener("click", async () => {
  try {
    await api("/admin/settings", { json: {
      site_name: $("setSiteName").value, announcement: $("setAnnounce").value,
      default_access: $("setDefaultAccess").value, trash_auto_days: Number($("setTrashDays").value) || 0,
      local_max_gb: Number($("setLocalMaxGB").value) || 0,
      default_storage: $("setDefaultStorage").value,
      oss_enabled: $("setOSSEnabled").checked,
      oss_endpoint: $("setOSSEndpoint").value,
      oss_bucket: $("setOSSBucket").value,
      oss_access_key_id: $("setOSSKeyID").value,
      oss_access_key_secret: $("setOSSKeySecret").value,
      oss_prefix: $("setOSSPrefix").value,
    }});
    toast("设置已保存并生效", "ok");
    await Promise.all([loadSite(), refreshMe(), loadSettings()]);
  } catch (err) { errToast(err.message); }
});

// ---------- 搜索 ----------
let searchTimer = null;
$("searchInput").addEventListener("input", (e) => {
  clearTimeout(searchTimer);
  const kw = e.target.value.trim();
  searchTimer = setTimeout(async () => {
    if (!kw) { switchView("files"); loadFiles(state.cwd); return; }
    switchView("files");
    try {
      const data = await api("/search?q=" + encodeURIComponent(kw));
      state.searching = true; state.nodes = data.nodes; state._activeNodes = data.nodes;
      clearSelection(); renderBreadcrumb(); renderFiles();
    } catch (err) { errToast(err.message); }
  }, 300);
});

// ---------- 键盘快捷键 ----------
document.addEventListener("keydown", (e) => {
  if (e.target.matches("input, textarea, select")) {
    if (e.key === "Escape") e.target.blur();
    return;
  }
  if (!$("previewOverlay").hidden) {
    if (e.key === "Escape") closePreview();
    else if (e.key === "ArrowLeft") $("previewPrev").click();
    else if (e.key === "ArrowRight") $("previewNext").click();
    return;
  }
  if (e.key === "/") { e.preventDefault(); $("searchInput").focus(); }
  else if (e.key === "Escape") { clearSelection(); hideContextMenu(); }
  else if ((e.ctrlKey || e.metaKey) && e.key === "a" && state.view === "files") { e.preventDefault(); state.nodes.forEach((n) => state.selection.add(n.id)); syncSelectionUI(); }
  else if (e.key === "Delete" && state.selection.size) deleteNodes(selectedIds());
});
$("previewOverlay").addEventListener("click", (e) => { if (e.target === $("previewOverlay")) closePreview(); });

// ---------- 启动 ----------
(async function init() {
  await loadSite();
  try { await refreshMe(); } catch (e) {}
  state._activeNodes = state.nodes;
  loadFiles(0);
})();
