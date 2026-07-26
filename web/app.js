/* FileShare 前端逻辑 */
"use strict";

const $ = (id) => document.getElementById(id);
const state = {
  user: null, ossEnabled: false, defaultAccess: "public",
  cwd: 0, nodes: [], breadcrumb: [], dirEff: "public", searching: false,
  sort: { key: "name", dir: 1 },
  moveIds: [], moveCwd: 0,
};

// ---------- 基础 ----------
async function api(path, opts = {}) {
  if (opts.json) {
    opts.method = opts.method || "POST";
    opts.headers = { "Content-Type": "application/json" };
    opts.body = JSON.stringify(opts.json);
  }
  const res = await fetch("/api" + path, opts);
  let data = {};
  try { data = await res.json(); } catch (e) { /* 非 JSON 响应 */ }
  if (!res.ok) throw new Error(data.error || ("请求失败 " + res.status));
  return data;
}

let toastTimer = null;
function toast(msg, isError = false) {
  const el = $("toast");
  el.textContent = msg;
  el.className = "toast" + (isError ? " error" : "");
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (el.hidden = true), 2600);
}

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
  const d = new Date(t);
  const p = (x) => String(x).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}
function esc(s) {
  return String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

// ---------- 图标 ----------
// 文件类型图标: 彩色圆角方块 + 白色图形
const ICON_DEFS = {
  folder: ['', `<path d="M2.5 6.2A2.2 2.2 0 0 1 4.7 4h4.6l2.2 2.2h7.8a2.2 2.2 0 0 1 2.2 2.2v9.4a2.2 2.2 0 0 1-2.2 2.2H4.7a2.2 2.2 0 0 1-2.2-2.2z" fill="#f7b83d"/><path d="M2.5 9h19v9.8a2.2 2.2 0 0 1-2.2 2.2H4.7a2.2 2.2 0 0 1-2.2-2.2z" fill="#fbcf66"/>`],
  image: ['#21a06b', `<circle cx="9" cy="9.2" r="2" fill="#fff"/><path d="M4.5 18.5 10 13l3 3 3.5-3.5 3 3v3z" fill="#fff"/>`],
  video: ['#8b5cf6', `<path d="M9.5 7.8 17 12l-7.5 4.2z" fill="#fff"/>`],
  audio: ['#ec4899', `<circle cx="9.3" cy="15.7" r="2.3" fill="#fff"/><path d="M11.6 15.7V7.2l5.4-1.4v7.4" stroke="#fff" stroke-width="1.7" fill="none" stroke-linecap="round"/><circle cx="15.5" cy="13.2" r="1.9" fill="#fff"/>`],
  pdf: ['#e5484d', `<text x="12" y="15.5" font-size="7.2" font-weight="700" text-anchor="middle" fill="#fff" font-family="system-ui">PDF</text>`],
  archive: ['#f97316', `<text x="12" y="15.5" font-size="7.2" font-weight="700" text-anchor="middle" fill="#fff" font-family="system-ui">ZIP</text>`],
  text: ['#64748b', `<path d="M7 8h10M7 12h10M7 16h6" stroke="#fff" stroke-width="1.7" stroke-linecap="round"/>`],
  code: ['#0ea5e9', `<path d="m9.5 8.5-3.5 3.5 3.5 3.5M14.5 8.5l3.5 3.5-3.5 3.5" stroke="#fff" stroke-width="1.8" fill="none" stroke-linecap="round" stroke-linejoin="round"/>`],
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
  if (/\.(js|ts|go|py|java|c|cpp|h|rs|rb|php|sh|css|html|vue|jsx|tsx|sql|yaml|yml|toml)$/.test(name)) return "code";
  if (m.startsWith("text/") || m.includes("json") || m.includes("xml")) return "text";
  return "file";
}
function fileIcon(n) {
  const [bg, glyph] = ICON_DEFS[iconKind(n)];
  const rect = bg ? `<rect width="24" height="24" rx="6.5" fill="${bg}"/>` : "";
  return `<span class="ficon"><svg viewBox="0 0 24 24">${rect}${glyph}</svg></span>`;
}
// 操作按钮图标 (feather 风格线条)
const ACT = {
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5"/><path d="M12 15V3"/>',
  link: '<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>',
  lock: '<rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>',
  edit: '<path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"/>',
  trash: '<path d="M3 6h18"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/>',
  zip: '<path d="M21 8v13H3V8"/><path d="M1 3h22v5H1z"/><path d="M10 12h4"/>',
  copy: '<rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
  restore: '<path d="M1 4v6h6"/><path d="M3.51 15a9 9 0 1 0 2.13-9.36L1 10"/>',
  sun: '<circle cx="12" cy="12" r="5"/><path d="M12 1v2M12 21v2M4.22 4.22l1.42 1.42M18.36 18.36l1.42 1.42M1 12h2M21 12h2M4.22 19.78l1.42-1.42M18.36 5.64l1.42-1.42"/>',
  moon: '<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>',
  upload: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m17 8-5-5-5 5"/><path d="M12 3v12"/>',
  folderUp: '<path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/><path d="M12 10v6"/><path d="m9 13 3-3 3 3"/>',
  folderPlus: '<path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/><path d="M12 11v6M9 14h6"/>',
};
function actIcon(name) {
  return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${ACT[name]}</svg>`;
}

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
});
applyThemeIcon();

// 通用输入对话框
function promptDialog(title, defValue = "") {
  return new Promise((resolve) => {
    $("promptTitle").textContent = title;
    const input = $("promptInput");
    input.value = defValue;
    const dlg = $("dlgPrompt");
    dlg.returnValue = "";
    dlg.showModal();
    input.focus(); input.select();
    dlg.onclose = () => resolve(dlg.returnValue === "ok" ? input.value.trim() : null);
  });
}

// ---------- 会话 ----------
async function refreshMe() {
  const data = await api("/me");
  state.user = data.user;
  state.ossEnabled = data.oss_enabled;
  state.defaultAccess = data.default_access;
  renderUserArea();
  renderUsage(data.used_bytes, data.max_bytes);
  const loggedIn = !!state.user;
  $("btnUpload").hidden = !loggedIn;
  $("btnUpload").innerHTML = actIcon("upload") + "上传文件";
  $("btnUploadDir").hidden = !loggedIn;
  $("btnUploadDir").innerHTML = actIcon("folderUp") + "上传文件夹";
  $("btnMkdir").hidden = !loggedIn;
  $("btnMkdir").innerHTML = actIcon("folderPlus") + "新建文件夹";
  $("storageSelect").hidden = !loggedIn || !state.ossEnabled;
  $("tabShares").hidden = !loggedIn;
  $("tabTrash").hidden = !loggedIn;
  $("tabAdmin").hidden = !(state.user && state.user.is_admin);
}

function renderUserArea() {
  const el = $("userArea");
  if (!state.user) {
    el.innerHTML = `<button class="btn primary" onclick="dlgLogin.showModal()">登录</button>`;
    return;
  }
  el.innerHTML = `
    <span class="username">${esc(state.user.username)}${state.user.is_admin ? '<span class="userbadge">管理员</span>' : ""}</span>
    <button class="btn mini" onclick="dlgPassword.showModal()">改密码</button>
    <button class="btn mini" id="btnLogout">退出</button>`;
  $("btnLogout").onclick = async () => {
    await api("/logout", { method: "POST" });
    location.reload();
  };
}

function renderUsage(used, max) {
  const pct = max > 0 ? Math.min(100, (used / max) * 100) : 0;
  $("usageFill").style.width = (max > 0 ? pct : 5) + "%";
  $("usageFill").className = "usage-fill" + (pct > 90 ? " warn" : "");
  $("usageText").textContent = max > 0 ? `${fmtSize(used)} / ${fmtSize(max)}` : `已用 ${fmtSize(used)}`;
}

$("loginForm").addEventListener("submit", async (e) => {
  if ($("dlgLogin").returnValue === "cancel") return;
  e.preventDefault();
  try {
    await api("/login", { json: { username: $("loginUser").value, password: $("loginPass").value } });
    $("dlgLogin").close();
    toast("登录成功");
    await refreshMe();
    loadFiles(state.cwd);
  } catch (err) { toast(err.message, true); }
});

$("btnDoPassword").addEventListener("click", async (e) => {
  e.preventDefault();
  try {
    await api("/change_password", { json: { old: $("pwOld").value, new: $("pwNew").value } });
    $("dlgPassword").close();
    toast("密码已修改");
  } catch (err) { toast(err.message, true); }
});

// ---------- 视图切换 ----------
document.querySelectorAll(".tab").forEach((tab) => {
  tab.addEventListener("click", () => switchView(tab.dataset.view));
});
function switchView(view) {
  document.querySelectorAll(".tab").forEach((t) => t.classList.toggle("active", t.dataset.view === view));
  for (const v of ["Files", "Shares", "Trash", "Admin"]) {
    $("view" + v).hidden = v.toLowerCase() !== view;
  }
  if (view === "files") loadFiles(state.cwd);
  if (view === "shares") loadShares();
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
    renderBreadcrumb();
    renderFiles();
  } catch (err) { toast(err.message, true); }
}

function renderBreadcrumb() {
  const el = $("breadcrumb");
  let html = `<a onclick="loadFiles(0)">根目录</a>`;
  for (const b of state.breadcrumb) {
    html += `<span class="sep">/</span><a onclick="loadFiles(${b.id})">${esc(b.name)}</a>`;
  }
  if (state.searching) html += `<span class="sep">/</span><span>搜索结果</span>`;
  el.innerHTML = html;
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

// 排序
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
document.querySelectorAll("th.sortable").forEach((th) => {
  th.addEventListener("click", () => {
    const key = th.dataset.sort;
    if (state.sort.key === key) state.sort.dir *= -1;
    else state.sort = { key, dir: 1 };
    renderFiles();
  });
});

function renderFiles() {
  const body = $("fileBody");
  $("checkAll").checked = false;
  updateBatchOps();
  document.querySelectorAll("th.sortable .arrow").forEach((sp) => {
    const th = sp.closest("th");
    sp.textContent = th.dataset.sort === state.sort.key ? (state.sort.dir > 0 ? "▲" : "▼") : "";
  });
  const nodes = sortNodes(state.nodes);
  body.innerHTML = nodes.map((n) => `
    <tr data-id="${n.id}">
      <td class="col-check"><input type="checkbox" class="rowcheck" data-id="${n.id}" ${n.can_write ? "" : "disabled"}></td>
      <td><span class="fname" onclick="openNode(${n.id})">${fileIcon(n)}${esc(n.name)}</span></td>
      <td class="muted">${n.is_dir ? "-" : fmtSize(n.size)}</td>
      <td>${accessBadge(n)}</td>
      <td class="muted">${n.is_dir ? "-" : n.downloads + " 次"}</td>
      <td class="muted">${fmtTime(n.updated_at)}</td>
      <td class="ops">
        ${n.is_dir
          ? `<button class="iconbtn" title="打包下载 ZIP" onclick="zipNode(${n.id})">${actIcon("zip")}</button>`
          : `<button class="iconbtn" title="下载" onclick="downloadNode(${n.id})">${actIcon("download")}</button>
             <button class="iconbtn" title="复制下载链接" onclick="copyLink(${n.id})">${actIcon("copy")}</button>`}
        ${n.can_write ? `
          <button class="iconbtn" title="分享" onclick="openShare(${n.id})">${actIcon("link")}</button>
          <button class="iconbtn" title="权限" onclick="openPerm(${n.id})">${actIcon("lock")}</button>
          <button class="iconbtn" title="重命名" onclick="renameNode(${n.id})">${actIcon("edit")}</button>
          <button class="iconbtn danger" title="删除" onclick="deleteNodes([${n.id}])">${actIcon("trash")}</button>` : ""}
      </td>
    </tr>`).join("");
  $("emptyHint").hidden = nodes.length > 0;
  const dirs = nodes.filter((n) => n.is_dir).length;
  const files = nodes.length - dirs;
  const total = nodes.reduce((s, n) => s + (n.is_dir ? 0 : n.size), 0);
  $("listStatus").textContent = nodes.length
    ? `${dirs} 个文件夹 · ${files} 个文件 · 共 ${fmtSize(total)}` : "";
  body.querySelectorAll(".rowcheck").forEach((cb) => cb.addEventListener("change", updateBatchOps));
}

function selectedIds() {
  return [...document.querySelectorAll(".rowcheck:checked")].map((cb) => Number(cb.dataset.id));
}
function updateBatchOps() {
  $("batchOps").hidden = selectedIds().length === 0;
}
$("checkAll").addEventListener("change", (e) => {
  document.querySelectorAll(".rowcheck:not(:disabled)").forEach((cb) => (cb.checked = e.target.checked));
  updateBatchOps();
});

function findNode(id) { return state.nodes.find((n) => n.id === id); }

function openNode(id) {
  const n = findNode(id);
  if (!n) return;
  if (n.is_dir) { loadFiles(id); return; }
  const m = n.mime_type || "";
  const previewable = m.startsWith("image/") || m.startsWith("video/") || m.startsWith("audio/") ||
    m.includes("pdf") || m.startsWith("text/") || m.includes("json") || m.includes("xml") ||
    iconKind(n) === "code";
  if (previewable) openPreview(n.name, m, `/api/dl/${id}?inline=1`, `/api/dl/${id}`);
  else downloadNode(id);
}

function downloadNode(id) {
  window.open(`/api/dl/${id}`, "_blank");
  setTimeout(() => { if (!state.searching) loadFiles(state.cwd); }, 800);
}
function zipNode(id) {
  window.open(`/api/zip/${id}`, "_blank");
}
async function copyLink(id) {
  const url = location.origin + `/api/dl/${id}`;
  try { await navigator.clipboard.writeText(url); toast("下载链接已复制"); }
  catch (e) { toast(url, false); }
}

// ---------- 预览 ----------
async function openPreview(name, mime, inlineUrl, dlUrl) {
  const body = $("previewBody");
  $("previewTitle").textContent = name;
  $("previewDownload").href = dlUrl;
  body.innerHTML = "";
  if (mime.startsWith("image/")) {
    body.innerHTML = `<img src="${inlineUrl}">`;
  } else if (mime.startsWith("video/")) {
    body.innerHTML = `<video src="${inlineUrl}" controls autoplay></video>`;
  } else if (mime.startsWith("audio/")) {
    body.innerHTML = `<audio src="${inlineUrl}" controls autoplay></audio>`;
  } else if (mime.includes("pdf")) {
    body.innerHTML = `<iframe src="${inlineUrl}"></iframe>`;
  } else {
    try {
      const res = await fetch(inlineUrl);
      if (!res.ok) throw new Error("加载失败");
      const text = await res.text();
      const pre = document.createElement("pre");
      pre.textContent = text.slice(0, 200000);
      body.appendChild(pre);
    } catch (e) { body.innerHTML = `<pre>预览失败</pre>`; }
  }
  $("previewOverlay").hidden = false;
}
$("previewClose").addEventListener("click", () => {
  $("previewBody").innerHTML = "";
  $("previewOverlay").hidden = true;
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && !$("previewOverlay").hidden) $("previewClose").click();
});

// ---------- 上传 (队列, 最多 3 个并发) ----------
const uploadQueue = [];
let activeUploads = 0;
const MAX_CONCURRENT_UPLOADS = 3;

$("btnUpload").addEventListener("click", () => $("fileInput").click());
$("fileInput").addEventListener("change", () => {
  [...$("fileInput").files].forEach((f) => queueUpload(f, state.cwd));
  $("fileInput").value = "";
});
$("btnUploadDir").addEventListener("click", () => $("dirInput").click());
$("dirInput").addEventListener("change", () => {
  uploadDirectory([...$("dirInput").files]);
  $("dirInput").value = "";
});

// 文件夹上传: 按相对路径逐级建目录(merge 模式), 再把文件排进上传队列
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
  } catch (err) { toast("创建文件夹失败: " + err.message, true); }
}

const dropzone = $("dropzone");
["dragenter", "dragover"].forEach((ev) =>
  dropzone.addEventListener(ev, (e) => {
    if (!state.user) return;
    e.preventDefault();
    dropzone.classList.add("dragover");
  }));
["dragleave", "drop"].forEach((ev) =>
  dropzone.addEventListener(ev, (e) => {
    e.preventDefault();
    if (ev === "dragleave" && e.relatedTarget && dropzone.contains(e.relatedTarget)) return;
    dropzone.classList.remove("dragover");
  }));
dropzone.addEventListener("drop", (e) => {
  if (!state.user) return;
  [...e.dataTransfer.files].filter((f) => f.size > 0 || f.type)
    .forEach((f) => queueUpload(f, state.cwd));
});

function queueUpload(file, parent) {
  uploadQueue.push({ file, parent });
  pumpUploads();
}
function pumpUploads() {
  while (activeUploads < MAX_CONCURRENT_UPLOADS && uploadQueue.length) {
    startUpload(uploadQueue.shift());
  }
}
function startUpload({ file, parent }) {
  activeUploads++;
  const box = $("uploadProgress");
  const item = document.createElement("div");
  item.className = "up-item";
  item.innerHTML = `<span class="up-name">${esc(file.name)}</span><div class="up-bar"><div class="up-fill"></div></div><span class="up-status">等待</span>`;
  box.appendChild(item);
  const fill = item.querySelector(".up-fill");
  const status = item.querySelector(".up-status");

  const fd = new FormData();
  fd.append("parent", parent);
  fd.append("storage", $("storageSelect").hidden ? "" : $("storageSelect").value);
  fd.append("files", file);

  const xhr = new XMLHttpRequest();
  xhr.open("POST", "/api/upload");
  xhr.upload.onprogress = (e) => {
    if (e.lengthComputable) {
      const pct = Math.round((e.loaded / e.total) * 100);
      fill.style.width = pct + "%";
      status.textContent = pct + "%";
    }
  };
  xhr.onloadend = () => {
    activeUploads--;
    if (xhr.status === 200) {
      item.classList.add("done");
      status.textContent = "完成";
      if (parent === state.cwd && !state.searching) loadFiles(state.cwd);
      refreshMe();
      setTimeout(() => item.remove(), 4000);
    } else {
      item.classList.add("error");
      let msg = xhr.status === 0 ? "网络错误" : "失败";
      try { msg = JSON.parse(xhr.responseText).error || msg; } catch (e) {}
      status.textContent = msg;
      toast(msg, true);
    }
    pumpUploads();
  };
  xhr.send(fd);
}

// ---------- 新建 / 重命名 / 删除 / 移动 ----------
$("btnMkdir").addEventListener("click", async () => {
  const name = await promptDialog("新建文件夹");
  if (!name) return;
  try {
    await api("/mkdir", { json: { parent: state.cwd, name } });
    loadFiles(state.cwd);
  } catch (err) { toast(err.message, true); }
});

async function renameNode(id) {
  const n = findNode(id);
  const name = await promptDialog("重命名", n ? n.name : "");
  if (!name) return;
  try {
    await api("/rename", { json: { id, name } });
    loadFiles(state.cwd);
  } catch (err) { toast(err.message, true); }
}

async function deleteNodes(ids) {
  if (!ids.length) return;
  try {
    await api("/delete", { json: { ids } });
    toast("已移入回收站");
    loadFiles(state.cwd);
  } catch (err) { toast(err.message, true); }
}
$("btnBatchDelete").addEventListener("click", () => deleteNodes(selectedIds()));

// 移动
$("btnBatchMove").addEventListener("click", () => {
  state.moveIds = selectedIds();
  if (!state.moveIds.length) return;
  openMoveDialog(0);
});
async function openMoveDialog(dirId) {
  state.moveCwd = dirId;
  const data = await api("/list?parent=" + dirId);
  let html = `<a onclick="openMoveDialog(0)">根目录</a>`;
  for (const b of data.breadcrumb || []) {
    html += `<span class="sep">/</span><a onclick="openMoveDialog(${b.id})">${esc(b.name)}</a>`;
  }
  $("moveBreadcrumb").innerHTML = html;
  const dirs = data.nodes.filter((n) => n.is_dir && !state.moveIds.includes(n.id));
  $("moveList").innerHTML = dirs.length
    ? dirs.map((d) => `<div class="mv-item" onclick="openMoveDialog(${d.id})">${fileIcon(d)} ${esc(d.name)}</div>`).join("")
    : `<div class="mv-item muted">（没有子文件夹）</div>`;
  if (!$("dlgMove").open) $("dlgMove").showModal();
}
$("btnDoMove").addEventListener("click", async () => {
  try {
    await api("/move", { json: { ids: state.moveIds, target: state.moveCwd } });
    $("dlgMove").close();
    toast("移动完成");
    loadFiles(state.cwd);
  } catch (err) { toast(err.message, true); }
});

// ---------- 权限 ----------
let permTarget = 0;
function openPerm(id) {
  const n = findNode(id);
  if (!n) return;
  permTarget = id;
  $("permName").textContent = n.name;
  const names = { public: "公开", login: "需登录", private: "私有" };
  // 该节点若选择"继承", 生效的就是当前所在文件夹的有效权限
  $("permInherit").textContent = names[state.dirEff] || "公开";
  document.querySelectorAll('input[name="perm"]').forEach((r) => (r.checked = r.value === (n.access || "")));
  $("permLimit").value = n.daily_limit || 0;
  $("permLimit").parentElement.hidden = n.is_dir;
  $("dlgPerm").showModal();
}
$("permOk").addEventListener("click", async (e) => {
  e.preventDefault();
  const access = document.querySelector('input[name="perm"]:checked')?.value ?? "";
  try {
    await api("/perm", { json: { id: permTarget, access, daily_limit: Number($("permLimit").value) || 0 } });
    $("dlgPerm").close();
    toast("权限已更新");
    loadFiles(state.cwd);
  } catch (err) { toast(err.message, true); }
});

// ---------- 分享 ----------
let shareTarget = 0;
function openShare(id) {
  const n = findNode(id);
  if (!n) return;
  shareTarget = id;
  $("shareName").textContent = n.name;
  $("shareCode").value = "";
  $("shareExpire").value = "0";
  $("shareMax").value = "0";
  $("dlgShare").showModal();
}
$("shareOk").addEventListener("click", async (e) => {
  e.preventDefault();
  try {
    const data = await api("/share", { json: {
      node_id: shareTarget,
      password: $("shareCode").value.trim(),
      expires_hours: Number($("shareExpire").value),
      max_downloads: Number($("shareMax").value) || 0,
    }});
    $("dlgShare").close();
    const url = location.origin + data.url;
    $("shareUrl").value = url;
    const code = data.share.password;
    $("shareCodeRow").hidden = !code;
    $("shareCodeShow").textContent = code;
    $("dlgShareResult").showModal();
  } catch (err) { toast(err.message, true); }
});
$("btnCopyShare").addEventListener("click", async () => {
  let text = $("shareUrl").value;
  if (!$("shareCodeRow").hidden) text += "  提取码: " + $("shareCodeShow").textContent;
  try { await navigator.clipboard.writeText(text); toast("已复制"); }
  catch (e) { $("shareUrl").select(); document.execCommand("copy"); toast("已复制"); }
});

async function loadShares() {
  const data = await api("/shares");
  const body = $("shareBody");
  body.innerHTML = data.shares.map((s) => `
    <tr>
      <td><span class="fname">${fileIcon({ is_dir: s.is_dir, name: s.node_name })} ${esc(s.node_name)}</span></td>
      <td><a href="/s/${s.token}" target="_blank" style="color:var(--primary)">${location.host}/s/${s.token}</a></td>
      <td>${s.password ? esc(s.password) : '<span class="muted">无</span>'}</td>
      <td class="muted">${s.downloads}${s.max_downloads > 0 ? " / " + s.max_downloads : ""} 次</td>
      <td class="muted">${s.expires_at ? fmtTime(s.expires_at) + " 前" : "永久"}</td>
      <td class="ops"><button class="btn mini danger" onclick="deleteShare(${s.id})">取消分享</button></td>
    </tr>`).join("");
  $("shareEmpty").hidden = data.shares.length > 0;
}
async function deleteShare(id) {
  try { await api("/share/delete", { json: { id } }); loadShares(); }
  catch (err) { toast(err.message, true); }
}

// ---------- 回收站 ----------
async function loadTrash() {
  const data = await api("/trash");
  const body = $("trashBody");
  body.innerHTML = data.nodes.map((n) => `
    <tr>
      <td><span class="fname">${fileIcon(n)}${esc(n.name)}</span></td>
      <td class="muted">${n.is_dir ? "-" : fmtSize(n.size)}</td>
      <td class="muted">${fmtTime(n.deleted_at)}</td>
      <td class="ops">
        <button class="btn mini" onclick="restoreTrash(${n.id})">恢复</button>
        <button class="btn mini danger" onclick="purgeTrash([${n.id}])">彻底删除</button>
      </td>
    </tr>`).join("");
  $("trashEmpty").hidden = data.nodes.length > 0;
}
async function restoreTrash(id) {
  try { await api("/trash/restore", { json: { ids: [id] } }); toast("已恢复"); loadTrash(); }
  catch (err) { toast(err.message, true); }
}
async function purgeTrash(ids) {
  if (!confirm("彻底删除后无法恢复, 确定吗?")) return;
  try {
    await api("/trash/purge", { json: { ids } });
    toast("已彻底删除");
    loadTrash();
    refreshMe();
  } catch (err) { toast(err.message, true); }
}
$("btnPurgeAll").addEventListener("click", () => purgeTrash([]));

// ---------- 管理 ----------
async function loadAdmin() {
  const data = await api("/admin/stats");
  const cards = [
    ["文件数", data.file_count], ["文件夹数", data.dir_count],
    ["回收站", data.trash_count],
    ["已用空间", fmtSize(data.used_bytes) + (data.max_bytes > 0 ? " / " + fmtSize(data.max_bytes) : "")],
    ["本地磁盘", fmtSize(data.local_bytes)], ["阿里云 OSS", fmtSize(data.oss_bytes)],
    ["总下载次数", data.total_downloads],
  ];
  $("statsBox").innerHTML = cards.map(([l, v]) =>
    `<div class="stat-card"><div class="lbl">${l}</div><div class="num">${v}</div></div>`).join("");
  $("topBody").innerHTML = (data.top_downloads || []).map((n, i) => `
    <tr><td class="muted" style="width:40px">${i + 1}</td>
    <td><span class="fname">${fileIcon(n)}${esc(n.name)}</span></td>
    <td class="muted" style="width:120px">${n.downloads} 次</td></tr>`).join("") ||
    `<tr><td class="muted">暂无下载记录</td></tr>`;
  loadUsers();
}
async function loadUsers() {
  const data = await api("/admin/users");
  $("userBody").innerHTML = data.users.map((u) => `
    <tr>
      <td>${esc(u.username)}</td>
      <td>${u.is_admin ? '<span class="badge private">管理员</span>' : '<span class="badge public">普通用户</span>'}</td>
      <td class="muted">${fmtTime(u.created_at)}</td>
      <td class="ops">
        <button class="btn mini" onclick="resetUserPw(${u.id})">重置密码</button>
        ${u.id !== state.user.id ? `<button class="btn mini danger" onclick="deleteUser(${u.id})">删除</button>` : ""}
      </td>
    </tr>`).join("");
}
$("btnAddUser").addEventListener("click", () => {
  $("newUserName").value = ""; $("newUserPass").value = ""; $("newUserAdmin").checked = false;
  $("dlgUser").showModal();
});
$("userOk").addEventListener("click", async (e) => {
  e.preventDefault();
  try {
    await api("/admin/users", { json: {
      username: $("newUserName").value, password: $("newUserPass").value,
      is_admin: $("newUserAdmin").checked,
    }});
    $("dlgUser").close();
    toast("用户已创建");
    loadUsers();
  } catch (err) { toast(err.message, true); }
});
async function resetUserPw(id) {
  const pw = await promptDialog("输入新密码 (至少 6 位)");
  if (!pw) return;
  try { await api("/admin/users/reset_password", { json: { id, password: pw } }); toast("密码已重置"); }
  catch (err) { toast(err.message, true); }
}
async function deleteUser(id) {
  if (!confirm("确定删除该用户? 其文件仍会保留。")) return;
  try { await api("/admin/users/delete", { json: { id } }); loadUsers(); }
  catch (err) { toast(err.message, true); }
}

// ---------- 搜索 ----------
let searchTimer = null;
$("searchInput").addEventListener("input", (e) => {
  clearTimeout(searchTimer);
  const kw = e.target.value.trim();
  searchTimer = setTimeout(async () => {
    if (!kw) { loadFiles(state.cwd); return; }
    switchView("files");
    try {
      const data = await api("/search?q=" + encodeURIComponent(kw));
      state.searching = true;
      state.nodes = data.nodes;
      renderBreadcrumb();
      renderFiles();
    } catch (err) { toast(err.message, true); }
  }, 300);
});

// ---------- 启动 ----------
(async function init() {
  try { await refreshMe(); } catch (e) { /* 匿名访问 */ }
  loadFiles(0);
})();
