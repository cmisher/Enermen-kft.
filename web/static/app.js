"use strict";

// ---------- helpers ----------
function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k === "class") el.className = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "style") el.style.cssText = v;
    else if (k === "value") el.value = v;
    else if (k === "checked" || k === "disabled" || k === "selected" || k === "readonly") el[k] = !!v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  for (const c of children.flat()) {
    if (c === null || c === undefined || c === false) continue;
    el.append(c.nodeType ? c : document.createTextNode(String(c)));
  }
  return el;
}

for (const name of ["append", "replaceChildren"]) {
  const orig = Element.prototype[name];
  Element.prototype[name] = function (...nodes) {
    return orig.apply(this, nodes.flat(Infinity).filter((n) => n !== null && n !== undefined && n !== false));
  };
}

class ApiError extends Error {
  constructor(status, msg) { super(msg); this.status = status; }
}

async function api(method, path, body) {
  const res = await fetch("/api" + path, {
    method,
    headers: body !== undefined ? { "Content-Type": "application/json" } : {},
    body: body !== undefined ? JSON.stringify(body) : undefined,
    credentials: "same-origin",
  });
  let data = null;
  try { data = await res.json(); } catch (_) { /* empty body */ }
  if (!res.ok) {
    if (res.status === 401 && path !== "/login") { state.user = null; render(); }
    throw new ApiError(res.status, (data && data.error) || res.statusText);
  }
  return data;
}

const pad = (n) => String(n).padStart(2, "0");
function todayStr() { const d = new Date(); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; }
function monthStr() { return todayStr().slice(0, 7); }

function fmtMin(m) {
  if (m === null || m === undefined) return "—";
  if (m === 0) return "0";
  const hh = Math.floor(m / 60), mm = m % 60;
  return hh ? (mm ? `${hh} ó ${mm} p` : `${hh} ó`) : `${mm} p`;
}
function fmtHours(m) {
  if (m === null || m === undefined) return "";
  return (Math.round(m / 60 * 100) / 100).toString().replace(".", ",");
}
function parseHours(s, allowNegative) {
  s = (s || "").trim().replace(",", ".");
  if (s === "") return null;
  const t = s.match(/^(\d+):(\d{1,2})$/);
  if (t) return parseInt(t[1], 10) * 60 + parseInt(t[2], 10);
  const f = parseFloat(s);
  if (isNaN(f) || f > 24 || f < (allowNegative ? -24 : 0)) return NaN;
  return Math.round(f * 60);
}
function fmtQty(q) { return String(Math.round(q * 1000) / 1000).replace(".", ","); }
function dateHu(d) { return d.replaceAll("-", ".") + "."; }

function msg(kind, text) { return h("div", { class: "msg " + kind }, text); }
function flagLabel(f) { return f.replaceAll("_", " "); }

const PROJECT_STATUSES = ["Tervben", "Megrendelve", "Kivitelezés alatt", "Kész"];
const WORK_KINDS = ["Beszerelés", "Beüzemelés", "Javítás", "Egyéb"];

const state = {
  user: null, tab: "naplo", projects: [], users: [],
  month: monthStr(), monthUser: "me", expanded: new Set(),
  entryDate: todayStr(), entryText: "", preview: null, notice: null, saving: false,
  punchDate: todayStr(), orderProject: "", balanceProject: "",
  recentEdit: null,
  projektekSub: "lista",
  sheetsConfigured: null,
  naplo: {
    projectId: 0, projectQuery: "", statusPreset: "", statusExtra: "",
    kinds: new Set(), description: "", materialsText: "", tools: "", overtime: "",
    listening: false,
  },
};

async function loadProjects() { state.projects = (await api("GET", "/projects")) || []; }
async function loadUsers() { state.users = (await api("GET", "/users")) || []; }

async function sheetsStatus() {
  if (state.sheetsConfigured != null) return state.sheetsConfigured;
  try {
    const st = await api("GET", "/sheets/status");
    state.sheetsConfigured = !!st.configured;
  } catch (_) {
    state.sheetsConfigured = false;
  }
  return state.sheetsConfigured;
}

async function pushSheets(q, noticeEl) {
  const res = await api("POST", "/sheets/push?" + q, {});
  const text = `Google Táblázat frissítve (${res.rows} sor, ${res.label}).`;
  if (noticeEl) noticeEl.append(msg("ok", text));
  return text;
}

async function offerSheetsAfterSave(month, noticeEl) {
  if (!(await sheetsStatus())) return;
  if (!confirm("Frissíted a Google Táblázatot is?")) return;
  try {
    await pushSheets(`month=${month}&user=me`, noticeEl);
  } catch (ex) {
    if (noticeEl) noticeEl.append(msg("warn", "Google Táblázat: " + ex.message));
  }
}

// ---------- shell ----------
const app = document.getElementById("app");

async function boot() {
  try { state.user = await api("GET", "/me"); } catch (_) { state.user = null; }
  if (state.user) { await Promise.all([loadProjects(), loadUsers()]); }
  render();
}

function render() {
  app.replaceChildren(state.user ? shell() : loginView());
  if (state.user) renderTab();
}

function loginView() {
  const err = h("div");
  const user = h("input", { type: "text", autocomplete: "username", autocapitalize: "none", required: true, autofocus: true });
  const pass = h("input", { type: "password", autocomplete: "current-password", required: true });
  const form = h("form", {
    onsubmit: async (e) => {
      e.preventDefault();
      err.replaceChildren();
      try {
        state.user = await api("POST", "/login", { username: user.value, password: pass.value });
        await Promise.all([loadProjects(), loadUsers()]);
        render();
      } catch (ex) { err.replaceChildren(msg("err", ex.message)); pass.value = ""; }
    },
  },
    h("label", {}, "Felhasználónév", user),
    h("label", {}, "Jelszó", pass),
    err,
    h("button", { class: "btn", type: "submit" }, "Belépés"));
  return h("div", { class: "login-wrap" },
    h("div", { class: "login-card" },
      h("div", { class: "brand" }, h("img", { src: "enermen-logo.png", alt: "Enermen Kft." })),
      h("h2", {}, "Munkalap"),
      h("p", { class: "muted small" }, "Jelentkezz be egyszer, a munkamenet megmarad."),
      form));
}

const TABS = [
  ["naplo", "Napló"], ["honap", "Hónap"], ["munkaido", "Munkaidő"],
  ["projektek", "Projektek"], ["beallitasok", "Beállítások"],
];

function shell() {
  return h("div", {},
    h("header", { class: "top" },
      h("img", { class: "logo", src: "enermen-logo.png", alt: "Enermen Kft." }),
      h("div", { class: "who" }, state.user.display_name,
        h("button", { class: "btn small ghost", onclick: async () => { await api("POST", "/logout", {}); state.user = null; render(); } }, "Kilépés"))),
    h("nav", { class: "tabs" }, TABS.map(([id, label]) =>
      h("button", { class: state.tab === id ? "active" : "", onclick: () => { state.tab = id; render(); } }, label))),
    h("main", { id: "main" }));
}

function renderTab() {
  const main = document.getElementById("main");
  const views = { naplo: viewNaplo, honap: viewHonap, munkaido: viewMunkaido, projektek: viewProjektek, beallitasok: viewBeallitasok };
  main.replaceChildren(h("p", { class: "muted" }, "Betöltés…"));
  views[state.tab](main).catch((ex) => main.replaceChildren(msg("err", ex.message)));
}

// ---------- block editor (preview cards and entry editing) ----------
function projectSelect(block, opts) {
  const sel = h("select", { "aria-label": "Projekt" });
  if (opts.allowNew) sel.append(h("option", { value: "new" }, "Új projekt: " + (block.site_line || "(név megadása)")));
  if (!opts.allowNew || !block.project) sel.append(h("option", { value: "" }, "— válassz —"));
  for (const p of state.projects) sel.append(h("option", { value: p.id }, p.name));
  const cur = block.project_id || (block.project && block.project.id) || "";
  sel.value = block.new_project && opts.allowNew ? "new" : String(cur);
  if (sel.value !== (block.new_project && opts.allowNew ? "new" : String(cur))) sel.value = "";
  sel.addEventListener("change", () => {
    if (sel.value === "new") { block.project_id = 0; block.new_project = true; block.project = null; }
    else { block.new_project = false; block.project_id = parseInt(sel.value || "0", 10) || 0; block.project = block.project_id ? { id: block.project_id } : null; }
    opts.onChange && opts.onChange();
  });
  return sel;
}

function blockEditor(block, opts) {
  const warnBox = block.warnings && block.warnings.length ? block.warnings.map((w) => msg("warn", w)) : [];
  const otInput = h("input", { type: "text", inputmode: "decimal", placeholder: "pl. 1,5", value: block.overtime_min != null ? fmtHours(block.overtime_min) : "", "aria-label": "Túlóra (óra)" });
  otInput.addEventListener("input", () => {
    const v = parseHours(otInput.value, true);
    block.overtime_min = v === null || isNaN(v) ? null : v;
    otInput.style.borderColor = isNaN(v) ? "var(--red)" : "";
  });
  const desc = h("textarea", { class: "desc", "aria-label": "Elvégzett munka" }, block.description || "");
  desc.addEventListener("input", () => { block.description = desc.value; });
  const tools = h("input", { type: "text", placeholder: "pl. akkus fúró, létra", value: block.tools || "", "aria-label": "Eszközlista" });
  tools.addEventListener("input", () => { block.tools = tools.value; });
  const matText = block.materials_text ? h("input", { type: "text", value: block.materials_text, "aria-label": "Anyagok szövegesen" }) : null;
  if (matText) matText.addEventListener("input", () => { block.materials_text = matText.value; });
  const date = h("input", { type: "date", value: block.date, "aria-label": "Dátum" });
  date.addEventListener("change", () => { block.date = date.value; });
  const part = h("select", { "aria-label": "Nap része" },
    h("option", { value: "" }, "—"), h("option", { value: "de" }, "de."), h("option", { value: "du" }, "du."));
  part.value = block.day_part || "";
  part.addEventListener("change", () => { block.day_part = part.value; });

  const matBox = h("div");
  const drawMats = () => {
    matBox.replaceChildren(...(block.materials || []).map((m, i) => {
      const info = (block.materials_info || [])[i];
      const qty = h("input", { type: "text", inputmode: "decimal", value: fmtQty(m.qty), "aria-label": "Mennyiség" });
      qty.addEventListener("input", () => { const q = parseFloat(qty.value.replace(",", ".")); if (!isNaN(q) && q > 0) m.qty = q; });
      const unit = h("input", { type: "text", value: m.unit, "aria-label": "Egység" });
      unit.addEventListener("input", () => { m.unit = unit.value; });
      const name = h("input", { type: "text", value: m.name, "aria-label": "Anyag" });
      name.addEventListener("input", () => { m.name = name.value; });
      const del = h("button", { class: "btn small danger", type: "button", onclick: () => { block.materials.splice(i, 1); block.materials_info && block.materials_info.splice(i, 1); drawMats(); } }, "×");
      const row = h("div", { class: "mat" }, qty, unit, name, del);
      const extra = [];
      if (info) {
        const bal = info.ordered > 0 || (info.flags || []).length === 0
          ? `rendelve ${fmtQty(info.ordered)}, korábban felhasznált ${fmtQty(info.used_before)}, most ${fmtQty(m.qty)}, maradt ` : "";
        extra.push(h("div", { class: "small " + (info.left < 0 ? "neg" : "muted"), style: "margin:-.1rem 0 .4rem" },
          info.ordered > 0 || info.left >= 0 ? bal : "", info.ordered > 0 || info.left >= 0 ? h("strong", {}, fmtQty(info.left) + " " + m.unit) : "",
          (info.flags || []).map((f) => h("span", { class: "pill amber", style: "margin-left:.4rem" }, flagLabel(f)))));
      }
      return h("div", {}, row, extra);
    }));
    if (!(block.materials || []).length) matBox.append(h("div", { class: "muted small" }, "Nincs anyag."));
  };
  drawMats();
  const addMat = h("button", { class: "btn small ghost", type: "button", onclick: () => { (block.materials = block.materials || []).push({ name: "", qty: 1, unit: "db" }); drawMats(); } }, "+ anyag");

  const dayline = block.day && block.day.result ? h("div", { class: "dayline" },
    h("strong", {}, `${dateHu(block.date)} ${block.day.weekday}${block.day.non_workday ? " (" + (block.day.day_name || "pihenőnap") + ")" : ""}`), " — napi túlóra: ",
    h("strong", {}, block.day.result.overtime_min == null ? "nincs számolható érték" : fmtMin(block.day.result.overtime_min)),
    h("div", { class: "muted small" }, block.day.result.explain),
    (block.day.result.flags || []).map((f) => h("div", { class: "small neg" }, f))) : null;

  const siteInfo = [];
  if (opts.allowNew) {
    if (block.project && block.project.exact === false) siteInfo.push(h("span", { class: "pill amber" }, `hasonló projekt (${Math.round(block.project.score * 100)}%) – ellenőrizd`));
    else if (block.project && block.project.exact) siteInfo.push(h("span", { class: "pill green" }, "ismert projekt"));
    else if (block.new_project) siteInfo.push(h("span", { class: "pill amber" }, "új projekt lesz"));
  }

  return h("div", { class: "block" + (!block.project && !block.new_project && opts.allowNew ? " unknown" : "") },
    h("h3", {}, `${opts.title || ""}`, block.site_line ? h("span", { class: "site" }, block.site_line) : null, " ", siteInfo),
    warnBox,
    h("div", { class: "row" },
      h("label", { class: "grow" }, "Projekt", projectSelect(block, { allowNew: opts.allowNew, onChange: opts.onProjectChange })),
      h("label", {}, "Dátum", date),
      h("label", {}, "Nap része", part),
      h("label", { style: "max-width:8rem" }, "Túlóra (óra)", otInput)),
    h("label", { class: "small muted", style: "display:block;margin-top:.5rem" }, "Elvégzett munka", desc),
    h("div", { style: "margin-top:.4rem" }, h("div", { class: "small muted" }, "Anyag"), matBox, addMat),
    matText ? h("label", { class: "small muted", style: "display:block;margin-top:.4rem" }, "Anyagok szövegesen (importált, az exportban ez szerepel)", matText) : null,
    h("label", { class: "small muted", style: "display:block;margin-top:.4rem" }, "Eszközlista (szabad szöveg)", tools),
    dayline,
    opts.extra || null);
}

function blockPayload(b) {
  return {
    site_line: b.site_line || "", project_id: b.new_project ? 0 : (b.project_id || (b.project && b.project.id) || 0),
    new_project: b.new_project ? (b.site_line || "") : "", date: b.date, day_part: b.day_part || "",
    description: b.description || "", overtime_min: b.overtime_min == null ? null : b.overtime_min,
    materials: (b.materials || []).filter((m) => m.name.trim()).map((m) => ({ name: m.name, qty: m.qty, unit: m.unit || "db" })),
    raw: b.raw || b.raw_block || "",
    tools: b.tools || "",
    materials_text: b.materials_text === undefined ? null : b.materials_text,
  };
}

// ---------- Napló helpers ----------
function projectStatusValue() {
  const n = state.naplo;
  const parts = [n.statusPreset, n.statusExtra].map((s) => (s || "").trim()).filter(Boolean);
  return parts.join(" – ");
}

function syncKindsIntoDescription(descEl) {
  const n = state.naplo;
  if ((n.description || "").trim()) return;
  const filled = WORK_KINDS.filter((k) => n.kinds.has(k)).join(", ");
  if (!filled) return;
  n.description = filled;
  if (descEl) descEl.value = filled;
}

function speechSupported() {
  return !!(window.SpeechRecognition || window.webkitSpeechRecognition);
}

function startSpeech(descEl, micBtn, onChange) {
  const SR = window.SpeechRecognition || window.webkitSpeechRecognition;
  if (!SR) { alert("A böngésző nem támogatja a beszédfelismerést."); return null; }
  const rec = new SR();
  rec.lang = "hu-HU";
  rec.continuous = true;
  rec.interimResults = true;
  let base = state.naplo.description || "";
  rec.onresult = (ev) => {
    let interim = "", final = "";
    for (let i = ev.resultIndex; i < ev.results.length; i++) {
      const t = ev.results[i][0].transcript;
      if (ev.results[i].isFinal) final += t;
      else interim += t;
    }
    if (final) {
      base = (base + (base && !/\s$/.test(base) ? " " : "") + final).trim();
      state.naplo.description = base;
      descEl.value = base;
      onChange && onChange();
    } else {
      descEl.value = (base + (base && interim ? " " : "") + interim).trimStart();
    }
  };
  rec.onerror = () => { stopSpeech(micBtn); };
  rec.onend = () => { state.naplo.listening = false; micBtn.classList.remove("listening"); micBtn.textContent = "🎤"; };
  state.naplo.listening = true;
  micBtn.classList.add("listening");
  micBtn.textContent = "⏹";
  rec.start();
  return rec;
}

function stopSpeech(micBtn) {
  state.naplo.listening = false;
  if (micBtn) { micBtn.classList.remove("listening"); micBtn.textContent = "🎤"; }
}

function filterProjects(q) {
  q = (q || "").trim().toLowerCase();
  if (!q) return state.projects.slice(0, 12);
  return state.projects.filter((p) => {
    const hay = [p.name, p.client, p.address, ...(p.aliases || [])].join(" ").toLowerCase();
    return hay.includes(q);
  }).slice(0, 12);
}

async function setProjectStatus(projectId, status) {
  const p = state.projects.find((x) => x.id === projectId);
  if (!p) return;
  await api("PUT", "/projects/" + projectId, {
    name: p.name, client: p.client || "", address: p.address || "", status: status || "",
    materials_note: p.materials_note || "", tools: p.tools || "",
    aliases: (p.aliases || []).filter((a) => a !== p.name),
  });
  await loadProjects();
}

// ---------- Napló ----------
let previewTimer = null;
let previewSeq = 0;
let speechRec = null;

async function viewNaplo(main) {
  const n = state.naplo;
  const dateInput = h("input", { type: "date", value: state.entryDate });
  const noticeBox = h("div", { id: "notice" });
  const formErr = h("div");
  const saveBtn = h("button", { class: "btn blue huge", type: "button", id: "save-btn" }, "Mentés");
  const clearBtn = h("button", { class: "btn ghost", type: "button" }, "Törlés");

  const searchInput = h("input", { type: "text", placeholder: "Projekt keresése név / alias / cím…", value: n.projectQuery, autocomplete: "off", autofocus: true });
  const suggestions = h("div", { class: "suggestions", hidden: true });
  const selectedLabel = h("div", { class: "small muted" });
  const statusExtra = h("input", { type: "text", placeholder: "Szabad szöveg az állapothoz", value: n.statusExtra });
  const desc = h("textarea", { class: "desc", "aria-label": "Elvégzett munka", placeholder: "Mit csináltál?" }, n.description || "");
  const mats = h("input", { type: "text", placeholder: "pl. 3db ds18b20, 5m kábel", value: n.materialsText || "" });
  const tools = h("input", { type: "text", placeholder: "pl. akkus fúró, létra", value: n.tools || "" });
  const ot = h("input", { type: "text", inputmode: "decimal", placeholder: "pl. 1,5", value: n.overtime || "" });
  const micBtn = h("button", { class: "btn mic ghost", type: "button", title: "Beszédfelismerés (hu-HU)", disabled: !speechSupported() }, "🎤");

  const drawSelected = () => {
    const p = state.projects.find((x) => x.id === n.projectId);
    selectedLabel.replaceChildren(p
      ? ["Kiválasztva: ", h("strong", {}, p.name), p.status ? h("span", { class: "pill", style: "margin-left:.4rem" }, p.status) : null]
      : (n.projectQuery.trim() ? "Új projekt lesz mentéskor: " + n.projectQuery.trim() : "Válassz projektet, vagy írj új nevet."));
  };

  const drawSuggestions = () => {
    const q = searchInput.value;
    n.projectQuery = q;
    const hits = filterProjects(q);
    suggestions.replaceChildren();
    if (!q.trim() && !hits.length) { suggestions.hidden = true; drawSelected(); return; }
    hits.forEach((p) => {
      suggestions.append(h("button", { type: "button", onclick: () => {
        n.projectId = p.id; n.projectQuery = p.name; searchInput.value = p.name;
        if (p.status) {
          const preset = PROJECT_STATUSES.find((s) => p.status === s || p.status.startsWith(s + " "));
          n.statusPreset = preset || "";
          n.statusExtra = preset && p.status.startsWith(preset) ? p.status.slice(preset.length).replace(/^\s*[–-]\s*/, "") : (preset ? "" : p.status);
          statusExtra.value = n.statusExtra;
          drawStatusChips();
        }
        suggestions.hidden = true; drawSelected();
      } }, p.name, p.status ? h("span", { class: "muted small" }, " · " + p.status) : null));
    });
    if (q.trim() && !hits.some((p) => p.name.toLowerCase() === q.trim().toLowerCase())) {
      suggestions.append(h("button", { type: "button", onclick: () => {
        n.projectId = 0; n.projectQuery = q.trim(); searchInput.value = q.trim(); suggestions.hidden = true; drawSelected();
      } }, "+ Új projekt: " + q.trim()));
    }
    suggestions.hidden = !suggestions.childNodes.length;
    drawSelected();
  };

  const statusChips = h("div", { class: "chip-row" });
  const drawStatusChips = () => {
    statusChips.replaceChildren(...PROJECT_STATUSES.map((s) => h("button", {
      type: "button", class: "chip status" + (n.statusPreset === s ? " on" : ""),
      onclick: () => { n.statusPreset = n.statusPreset === s ? "" : s; drawStatusChips(); },
    }, s)));
  };
  drawStatusChips();

  const kindChips = h("div", { class: "chip-row" });
  const drawKindChips = () => {
    kindChips.replaceChildren(...WORK_KINDS.map((k) => h("button", {
      type: "button", class: "chip" + (n.kinds.has(k) ? " on" : ""),
      onclick: () => {
        if (n.kinds.has(k)) n.kinds.delete(k); else n.kinds.add(k);
        syncKindsIntoDescription(desc);
        drawKindChips();
      },
    }, k)));
  };
  drawKindChips();

  searchInput.addEventListener("input", drawSuggestions);
  searchInput.addEventListener("focus", drawSuggestions);
  searchInput.addEventListener("keydown", (e) => {
    if (e.key === "Escape") suggestions.hidden = true;
  });
  statusExtra.addEventListener("input", () => { n.statusExtra = statusExtra.value; });
  desc.addEventListener("input", () => { n.description = desc.value; });
  mats.addEventListener("input", () => { n.materialsText = mats.value; });
  tools.addEventListener("input", () => { n.tools = tools.value; });
  ot.addEventListener("input", () => { n.overtime = ot.value; });
  dateInput.addEventListener("change", () => { state.entryDate = dateInput.value; });
  main.addEventListener("click", (e) => {
    if (!e.target.closest(".search-wrap")) suggestions.hidden = true;
  });

  micBtn.addEventListener("click", () => {
    if (!speechSupported()) return;
    if (state.naplo.listening && speechRec) { speechRec.stop(); speechRec = null; stopSpeech(micBtn); return; }
    speechRec = startSpeech(desc, micBtn, () => { n.description = desc.value; });
  });

  const resetForm = () => {
    n.projectId = 0; n.projectQuery = ""; n.statusPreset = ""; n.statusExtra = "";
    n.kinds = new Set(); n.description = ""; n.materialsText = ""; n.tools = ""; n.overtime = "";
    searchInput.value = ""; statusExtra.value = ""; desc.value = ""; mats.value = ""; tools.value = ""; ot.value = "";
    if (speechRec) { try { speechRec.stop(); } catch (_) {} speechRec = null; stopSpeech(micBtn); }
    drawStatusChips(); drawKindChips(); drawSelected(); suggestions.hidden = true;
  };

  const saveForm = async () => {
    formErr.replaceChildren();
    const name = (n.projectQuery || "").trim();
    if (!name && !n.projectId) { formErr.replaceChildren(msg("err", "Válassz vagy adj meg egy projektet")); return; }
    if (!(n.description || "").trim() && n.kinds.size) syncKindsIntoDescription(desc);
    if (!(n.description || "").trim()) { formErr.replaceChildren(msg("err", "Az elvégzett munka kötelező")); return; }
    const otMin = parseHours(n.overtime, true);
    if (isNaN(otMin)) { formErr.replaceChildren(msg("err", "Érvénytelen túlóra")); return; }
    state.saving = true; saveBtn.disabled = true;
    try {
      let pid = n.projectId;
      let site = name;
      if (!pid) {
        const created = await api("POST", "/projects", { name, status: projectStatusValue() });
        pid = created.id; site = created.name;
        await loadProjects();
      } else {
        const status = projectStatusValue();
        const cur = state.projects.find((p) => p.id === pid);
        if (cur && status !== (cur.status || "")) await setProjectStatus(pid, status);
      }
      const block = {
        site_line: site, project_id: pid, new_project: "", date: state.entryDate, day_part: "",
        description: n.description.trim(), overtime_min: otMin,
        materials: [], tools: n.tools || "", materials_text: n.materialsText || "",
        raw: "",
      };
      if ((n.materialsText || "").trim()) {
        // Prefer structured parse via preview of a tiny anyag line when possible.
        try {
          const pv = await api("POST", "/entries/preview", {
            text: `${site}\n${state.entryDate.replaceAll("-", ".")}. ${n.description.trim()}\nanyag: ${n.materialsText}`,
            date: state.entryDate,
          });
          const b = (pv.blocks || [])[0];
          if (b && b.materials) block.materials = b.materials;
        } catch (_) { /* keep empty materials, materials_text still saved */ }
      }
      const res = await api("POST", "/entries", { blocks: [block] });
      state.notice = { text: `${res.entries.length} bejegyzés elmentve.`, warnings: res.warnings };
      resetForm();
      noticeBox.replaceChildren(msg("ok", state.notice.text), (state.notice.warnings || []).map((w) => msg("warn", "Anyagegyenleg: " + w)));
      await offerSheetsAfterSave(state.entryDate.slice(0, 7), noticeBox);
      await drawRecent();
      searchInput.focus();
    } catch (ex) {
      formErr.replaceChildren(msg("err", ex.message));
    } finally { state.saving = false; saveBtn.disabled = false; }
  };

  saveBtn.addEventListener("click", saveForm);
  clearBtn.addEventListener("click", () => { resetForm(); noticeBox.replaceChildren(); formErr.replaceChildren(); });
  main.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === "Enter") { e.preventDefault(); saveForm(); }
  });

  // Advanced paste (kept for multi-block days)
  const ta = h("textarea", { class: "big", id: "entry-text", placeholder: "Illeszd be a napot több blokkal…", spellcheck: "false" }, state.entryText);
  const previewBox = h("div", { id: "preview" });
  const pasteSave = h("button", { class: "btn", type: "button" }, "Beillesztés mentése");
  const drawPreview = () => {
    const pv = state.preview;
    previewBox.replaceChildren();
    if (!pv) return;
    if (pv.warnings && pv.warnings.length) previewBox.append(pv.warnings.map((w) => msg("warn", w)));
    if (!pv.blocks.length && state.entryText.trim()) previewBox.append(msg("warn", "Nem található blokk."));
    pv.blocks.forEach((b, i) => previewBox.append(blockEditor(b, { allowNew: true, title: `${i + 1}. blokk`, onProjectChange: drawPreview })));
    pasteSave.disabled = !pv.blocks.length || state.saving;
  };
  const runPreview = async () => {
    const seq = ++previewSeq;
    if (!state.entryText.trim()) { state.preview = null; drawPreview(); return; }
    try {
      const pv = await api("POST", "/entries/preview", { text: state.entryText, date: state.entryDate });
      if (seq !== previewSeq) return;
      pv.blocks = pv.blocks || [];
      pv.blocks.forEach((b) => { b.project_id = b.project ? b.project.id : 0; b.new_project = !b.project && !!b.site_line; });
      state.preview = pv; drawPreview();
    } catch (ex) { if (seq === previewSeq) previewBox.replaceChildren(msg("err", ex.message)); }
  };
  const schedule = () => { clearTimeout(previewTimer); previewTimer = setTimeout(runPreview, 350); };
  ta.addEventListener("input", () => { state.entryText = ta.value; schedule(); });
  pasteSave.addEventListener("click", async () => {
    const pv = state.preview;
    if (!pv || !pv.blocks.length || state.saving) return;
    const missing = pv.blocks.findIndex((b) => !b.new_project && !(b.project_id || (b.project && b.project.id)));
    if (missing >= 0) { noticeBox.replaceChildren(msg("err", `${missing + 1}. blokk: válassz projektet`)); return; }
    state.saving = true;
    try {
      const res = await api("POST", "/entries", { blocks: pv.blocks.map(blockPayload) });
      state.notice = { text: `${res.entries.length} bejegyzés elmentve.`, warnings: res.warnings };
      state.entryText = ""; state.preview = null; ta.value = "";
      await loadProjects(); drawPreview();
      noticeBox.replaceChildren(msg("ok", state.notice.text), (state.notice.warnings || []).map((w) => msg("warn", "Anyagegyenleg: " + w)));
      await offerSheetsAfterSave(state.entryDate.slice(0, 7), noticeBox);
      await drawRecent();
    } catch (ex) { noticeBox.replaceChildren(msg("err", ex.message)); }
    finally { state.saving = false; }
  });

  const recentBox = h("div", { id: "recent" });
  const drawRecent = async () => {
    const from = new Date(); from.setDate(from.getDate() - 14);
    const f = `${from.getFullYear()}-${pad(from.getMonth() + 1)}-${pad(from.getDate())}`;
    const es = (await api("GET", `/entries?user=me&from=${f}`)) || [];
    es.reverse();
    recentBox.replaceChildren(h("h2", {}, "Legutóbbi bejegyzéseim (14 nap)"),
      ...(es.length ? es.map((e) => entryRow(e, drawRecent)) : [h("p", { class: "muted" }, "Még nincs bejegyzés.")]));
  };

  main.replaceChildren(
    h("div", { class: "card accent" },
      h("h2", {}, "Napi bejegyzés"),
      h("div", { class: "row", style: "margin-bottom:.6rem" },
        h("label", {}, "Dátum", dateInput),
        h("span", { class: "muted small grow" }, "A dátum alapból a mai nap. A projekt állapota a Projektek listával közös.")),
      h("label", { class: "grow", style: "display:block;margin-bottom:.5rem" }, "Projekt",
        h("div", { class: "search-wrap" }, searchInput, suggestions), selectedLabel),
      h("div", { style: "margin:.6rem 0 .3rem" }, h("div", { class: "small muted" }, "Állapot"), statusChips,
        h("label", { class: "grow", style: "display:block;margin-top:.4rem" }, "Egyéb megjegyzés az állapothoz", statusExtra)),
      h("div", { style: "margin:.6rem 0 .3rem" }, h("div", { class: "small muted" }, "Munka típusa (üres leírásba beírja)"), kindChips),
      h("label", { class: "small muted", style: "display:block;margin-top:.5rem" }, "Elvégzett munka",
        h("div", { class: "speech-row" }, desc, micBtn)),
      !speechSupported() ? h("p", { class: "muted small" }, "Beszédfelismerés ehhez a böngészőhöz nem elérhető (Chrome/Edge ajánlott, hu-HU).") : h("p", { class: "muted small" }, "A mikrofon gomb magyar (hu-HU) beszédfelismerést indít."),
      h("div", { class: "row", style: "margin-top:.5rem" },
        h("label", { class: "grow" }, "Anyag (opcionális)", mats),
        h("label", { class: "grow" }, "Eszközlista", tools),
        h("label", { style: "max-width:8rem" }, "Túlóra (óra)", ot)),
      formErr,
      h("div", { class: "row", style: "margin-top:.6rem" }, saveBtn, clearBtn)),
    noticeBox,
    h("details", { class: "advanced card" },
      h("summary", {}, "Több blokk beillesztése (régi mód)"),
      h("p", { class: "muted small" }, "Több helyszín egy napra: helyszín, dátumsor, opcionális túlóra / anyag."),
      ta, h("div", { class: "row", style: "margin-top:.5rem" }, pasteSave), previewBox),
    recentBox);
  drawSelected();
  if (state.notice) noticeBox.replaceChildren(msg("ok", state.notice.text), (state.notice.warnings || []).map((w) => msg("warn", "Anyagegyenleg: " + w)));
  if (state.entryText.trim()) runPreview();
  await drawRecent();
}

function entryRow(e, refresh) {
  const holder = h("div", { class: "card", style: "padding:.6rem .8rem" });
  const show = () => {
    const mats = (e.materials || []).map((m) => `${fmtQty(m.qty)}${m.unit} ${m.name}`).join(", ");
    holder.replaceChildren(
      h("div", { class: "row", style: "align-items:flex-start" },
        h("div", { class: "grow" },
          h("div", {}, h("strong", {}, `${dateHu(e.date)}${e.day_part ? " " + e.day_part + "." : ""}`), " ", h("span", { class: "pill" }, e.project), " ", e.author !== state.user.display_name ? h("span", { class: "muted small" }, e.author) : null),
          h("div", { style: "white-space:pre-wrap" }, e.description),
          mats ? h("div", { class: "small muted" }, "Anyag: " + mats) : null,
          e.materials_text ? h("div", { class: "small muted" }, "Anyagok (szöveg): " + e.materials_text) : null,
          e.tools ? h("div", { class: "small muted" }, "Eszközök: " + e.tools) : null,
          e.overtime_min != null ? h("div", { class: "small", style: "color:var(--red)" }, "Túlóra: " + fmtHours(e.overtime_min).replace(/^$/, "0") + " óra") : null),
        (e.author_id === state.user.id || state.user.is_admin) ? h("div", { class: "row" },
          h("button", { class: "btn small ghost", onclick: edit }, "Szerkesztés"),
          h("button", { class: "btn small danger", onclick: async () => { if (confirm("Biztosan törlöd ezt a bejegyzést?")) { await api("DELETE", "/entries/" + e.id); refresh(); } } }, "Törlés")) : null));
  };
  const edit = () => {
    const b = { ...e, project_id: e.project_id, project: { id: e.project_id }, new_project: false, warnings: [], materials: (e.materials || []).map((m) => ({ ...m })) };
    const err = h("div");
    holder.replaceChildren(blockEditor(b, { allowNew: false, title: "Szerkesztés", extra: h("div", { class: "row", style: "margin-top:.6rem" },
      h("button", { class: "btn", onclick: async () => {
        try {
          const p = blockPayload(b);
          const res = await api("PUT", "/entries/" + e.id, p);
          Object.assign(e, res.entry);
          if ((res.warnings || []).length) alert("Anyagegyenleg figyelmeztetés:\n" + res.warnings.join("\n"));
          refresh ? refresh() : show();
        } catch (ex) { err.replaceChildren(msg("err", ex.message)); }
      } }, "Mentés"),
      h("button", { class: "btn ghost", onclick: show }, "Mégse"), err) }));
  };
  show();
  return holder;
}

// ---------- Hónap ----------
function monthControls(onChange) {
  const month = h("input", { type: "month", value: state.month });
  month.addEventListener("change", () => { state.month = month.value || monthStr(); onChange(); });
  const user = h("select", {},
    h("option", { value: "me" }, "Én"), h("option", { value: "all" }, "Mindenki"),
    state.users.filter((u) => u.id !== state.user.id).map((u) => h("option", { value: u.id }, u.display_name)));
  user.value = state.monthUser;
  user.addEventListener("change", () => { state.monthUser = user.value; onChange(); });
  return [h("label", {}, "Hónap", month), h("label", {}, "Munkatárs", user)];
}

async function viewHonap(main) {
  const body = h("div");
  const load = async () => {
    const data = await api("GET", `/month?month=${state.month}&user=${state.monthUser}`);
    data.days = data.days || []; data.days.forEach((d) => { d.entries = d.entries || []; });
    const q = `month=${state.month}&user=${state.monthUser}`;
    const totals = (data.totals || []).length ? h("div", { class: "card" }, h("h2", {}, "Havi összesítés"),
      h("div", { class: "scroll" }, h("table", {},
        h("thead", {}, h("tr", {}, h("th", {}, "Munkatárs"), h("th", { class: "num" }, "Aktív napok"), h("th", { class: "num" }, "Munkaidő (óra)"), h("th", { class: "num" }, "Túlóra (óra)"), h("th", {}, "Megoldásra vár"))),
        h("tbody", {}, (data.totals || []).map((t) => h("tr", {}, h("td", {}, t.user), h("td", { class: "num" }, t.days), h("td", { class: "num" }, fmtHours(t.worked_min) || "0"), h("td", { class: "num" }, h("strong", {}, fmtHours(t.overtime_min) || "0")),
          h("td", {}, t.unresolved ? h("span", { class: "pill amber" }, t.unresolved + " nap") : h("span", { class: "pill green" }, "—")))))))) : null;

    const rows = [];
    for (const d of data.days || []) {
      const key = d.date + "|" + d.user_id;
      const r = d.result;
      const open = state.expanded.has(key);
      const act = d.entries.length || d.override.hours_min != null || d.override.overtime_min != null || r.worked_min != null;
      const basis = { manual_overtime: "kézi túlóra", manual_hours: "kézi óraszám", punches: "időbélyegek", unresolved: "lezáratlan", hours_needed: "óraszám kell", no_data: "" }[r.basis] || "";
      rows.push(h("tr", { class: "clickable" + (d.non_workday ? " nonwork" : ""), onclick: () => { open ? state.expanded.delete(key) : state.expanded.add(key); load(); } },
        h("td", {}, dateHu(d.date)), h("td", {}, d.weekday + (d.day_name && d.non_workday && !["Szombat", "Vasárnap"].includes(d.day_name) ? " – " + d.day_name : "")),
        state.monthUser === "me" ? null : h("td", {}, d.user),
        h("td", {}, d.entries.length ? [...new Set(d.entries.map((e) => e.project))].join(", ") : h("span", { class: "muted" }, act ? "" : "—")),
        h("td", { class: "num" }, r.worked_min != null ? fmtHours(r.worked_min) : ""),
        h("td", { class: "num" }, r.overtime_min != null ? h("strong", {}, fmtHours(r.overtime_min) || "0") : ""),
        h("td", {}, basis ? h("span", { class: "pill " + (r.basis === "unresolved" || r.basis === "hours_needed" ? "amber" : "") }, basis) : null)));
      if (open) rows.push(dayDetail(d, state.monthUser === "me" ? 6 : 7, load));
    }
    const sheetsBtn = state.sheetsConfigured
      ? h("button", { class: "btn ghost small", type: "button", onclick: async () => {
          try {
            const text = await pushSheets(q);
            alert(text);
          } catch (ex) { alert(ex.message); }
        } }, "Frissítés Google Táblázatba")
      : null;
    const exp = h("div", { class: "row", style: "margin-top:.6rem" },
      h("a", { class: "btn ghost small", style: "text-decoration:none", href: `/api/export.xlsx?${q}` }, "Excel (.xlsx)"),
      h("a", { class: "btn ghost small", style: "text-decoration:none", href: `/api/export.csv?${q}` }, "CSV (munkalap)"),
      h("a", { class: "btn ghost small", style: "text-decoration:none", href: `/api/export.csv?${q}&kind=days` }, "CSV (napi összesítő)"),
      h("a", { class: "btn ghost small", style: "text-decoration:none", href: `/api/export.csv?${q}&kind=flat` }, "CSV (lapos)"),
      sheetsBtn);
    body.replaceChildren(totals,
      h("div", { class: "card" }, h("h2", {}, "Napok"), exp,
        h("div", { class: "scroll", style: "margin-top:.6rem" }, h("table", { id: "month-table" },
          h("thead", {}, h("tr", {}, h("th", {}, "Dátum"), h("th", {}, "Nap"), state.monthUser === "me" ? null : h("th", {}, "Munkatárs"), h("th", {}, "Projektek"), h("th", { class: "num" }, "Munkaidő (ó)"), h("th", { class: "num" }, "Túlóra (ó)"), h("th", {}, "Alap"))),
          h("tbody", {}, rows)))));
  };
  main.replaceChildren(h("div", { class: "card" }, h("div", { class: "row" }, monthControls(load))), body);
  await sheetsStatus();
  await load();
}

function dayDetail(d, cols, reload) {
  const r = d.result;
  const canEdit = d.user_id === state.user.id || state.user.is_admin;
  const hoursIn = h("input", { type: "text", inputmode: "decimal", placeholder: "pl. 8,5", value: d.override.hours_min != null ? fmtHours(d.override.hours_min) : "" });
  const otIn = h("input", { type: "text", inputmode: "decimal", placeholder: "pl. 1,5", value: d.override.overtime_min != null ? fmtHours(d.override.overtime_min) : "" });
  const err = h("div");
  const saveOv = async () => {
    const hm = parseHours(hoursIn.value), om = parseHours(otIn.value);
    if (isNaN(hm) || isNaN(om)) { err.replaceChildren(msg("err", "Érvénytelen óraszám")); return; }
    try {
      const q = d.user_id !== state.user.id ? `?user_id=${d.user_id}` : "";
      await api("PUT", "/day-overrides" + q, { date: d.date, hours_min: hm, overtime_min: om });
      reload();
    } catch (ex) { err.replaceChildren(msg("err", ex.message)); }
  };
  return h("tr", { class: "detail" }, h("td", { colspan: cols },
    h("div", { class: "small" }, h("strong", {}, "Hogyan számoltuk: "), r.explain),
    (r.flags || []).map((f) => h("div", { class: "small neg" }, f)),
    r.required_rest_min != null ? h("div", { class: "small muted" }, `Szükséges pihenő: ${r.required_rest_min} p, kivett: ${r.rest_taken_min} p, hiányzó: ${r.missing_rest_min} p`) : null,
    d.entries.map((e) => entryRow(e, reload)),
    canEdit ? h("div", { class: "row", style: "margin-top:.4rem" },
      h("label", {}, "Kézi napi óraszám", hoursIn), h("label", {}, "Kézi napi túlóra (mindig felülír)", otIn),
      h("button", { class: "btn small", onclick: saveOv }, "Mentés"),
      h("span", { class: "muted small" }, "Üresen hagyva az automatikus számítás él.")) : null,
    err));
}

// ---------- Anyag ----------
async function viewAnyag(main) {
  await loadProjects();
  const msgBox = h("div");
  const projSel = h("select", {}, h("option", { value: "" }, "— a sorból (rendelés: Projekt: …) —"), state.projects.map((p) => h("option", { value: p.id }, p.name)));
  projSel.value = state.orderProject;
  const items = h("input", { type: "text", placeholder: "10db ds18b20, 5m kábel  –  vagy: rendelés: Tiszaparti Apartman: 10db ds18b20", autocomplete: "off" });
  const date = h("input", { type: "date", value: todayStr() });
  const supplier = h("input", { type: "text", placeholder: "Beszállító (opcionális)" });
  const note = h("input", { type: "text", placeholder: "Megjegyzés (opcionális)" });
  const listBox = h("div");
  const filt = h("select", {}, h("option", { value: "" }, "Minden projekt"), state.projects.map((p) => h("option", { value: p.id }, p.name)));
  filt.value = state.balanceProject;

  const loadLists = async () => {
    const q = filt.value ? `?project=${filt.value}` : "";
    let [bal, orders] = await Promise.all([api("GET", "/balance" + q), api("GET", "/orders" + q)]);
    bal = bal || []; orders = orders || [];
    listBox.replaceChildren(
      h("div", { class: "card" }, h("h2", {}, "Anyagegyenleg (rendelve − felhasznált)"),
        bal.length ? h("div", { class: "scroll" }, h("table", { id: "balance-table" },
          h("thead", {}, h("tr", {}, h("th", {}, "Projekt"), h("th", {}, "Anyag"), h("th", {}, "Egység"), h("th", { class: "num" }, "Rendelve"), h("th", { class: "num" }, "Felhasznált"), h("th", { class: "num" }, "Maradt"), h("th", {}, "Jelzés"))),
          h("tbody", {}, bal.map((b) => h("tr", {}, h("td", {}, b.project), h("td", {}, b.material), h("td", {}, b.unit), h("td", { class: "num" }, fmtQty(b.ordered)), h("td", { class: "num" }, fmtQty(b.used)),
            h("td", { class: "num " + (b.left < 0 ? "neg" : "") }, fmtQty(b.left)), h("td", {}, (b.flags || []).map((f) => h("span", { class: "pill amber" }, flagLabel(f))))))))) : h("p", { class: "muted" }, "Még nincs rendelés vagy felhasználás.")),
      h("div", { class: "card" }, h("h2", {}, "Rendelések"),
        orders.length ? h("div", { class: "scroll" }, h("table", {},
          h("thead", {}, h("tr", {}, h("th", {}, "Dátum"), h("th", {}, "Projekt"), h("th", {}, "Anyag"), h("th", { class: "num" }, "Mennyiség"), h("th", {}, "Beszállító / megjegyzés"), h("th", {}, "Rögzítette"), h("th", {}, ""))),
          h("tbody", {}, orders.map((o) => h("tr", {}, h("td", {}, dateHu(o.ordered_on)), h("td", {}, o.project), h("td", {}, o.material), h("td", { class: "num" }, fmtQty(o.qty) + " " + o.unit),
            h("td", {}, [o.supplier, o.note].filter(Boolean).join(" – ")), h("td", {}, o.creator),
            h("td", {}, (o.created_by === state.user.id || state.user.is_admin) ? h("button", { class: "btn small danger", onclick: async () => { if (confirm("Törlöd ezt a rendelést?")) { await api("DELETE", "/orders/" + o.id); loadLists(); } } }, "Törlés") : null)))))) : h("p", { class: "muted" }, "Nincs rendelés.")));
  };
  filt.addEventListener("change", () => { state.balanceProject = filt.value; loadLists(); });

  const submit = async () => {
    try {
      state.orderProject = projSel.value;
      const res = await api("POST", "/orders", { project_id: projSel.value ? parseInt(projSel.value, 10) : 0, text: items.value, date: date.value, supplier: supplier.value, note: note.value });
      msgBox.replaceChildren(msg("ok", `${res.created} tétel rögzítve.`), (res.warnings || []).map((w) => msg("warn", w)));
      items.value = ""; await loadLists();
    } catch (ex) { msgBox.replaceChildren(msg("err", ex.message)); }
  };
  items.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); submit(); } });

  main.replaceChildren(
    h("div", { class: "card accent" }, h("h2", {}, "Anyag rendelése projektre"),
      h("div", { class: "row" }, h("label", { class: "grow" }, "Projekt", projSel), h("label", {}, "Dátum", date)),
      h("div", { class: "row", style: "margin-top:.5rem" }, h("label", { class: "grow" }, "Tételek", items)),
      h("div", { class: "row", style: "margin-top:.5rem" }, h("label", { class: "grow" }, "Beszállító", supplier), h("label", { class: "grow" }, "Megjegyzés", note), h("button", { class: "btn blue", onclick: submit, id: "order-btn" }, "Rögzítés")),
      msgBox),
    h("div", { class: "card" }, h("div", { class: "row" }, h("label", { class: "grow" }, "Szűrés projektre", filt))),
    listBox);
  await loadLists();
}

// ---------- Munkaidő ----------
const KIND_HU = { start: "Indítás", stop: "Befejezés", pause: "Szünet", continue: "Folytatás" };

async function viewMunkaido(main) {
  const box = h("div");
  const dateIn = h("input", { type: "date", value: state.punchDate });
  dateIn.addEventListener("change", () => { state.punchDate = dateIn.value; load(); });

  const press = async (kind) => {
    try { const d = await api("POST", "/punches", { kind }); state.punchDate = d.date; dateIn.value = d.date; draw(d); }
    catch (ex) { alert(ex.message); }
  };

  const draw = (data) => {
    data.punches = data.punches || []; data.pairs = data.pairs || [];
    if (!state.user.punches_enabled) {
      box.replaceChildren(h("div", { class: "card" }, h("p", {}, "Az indítás / szünet / befejezés gombok nálad nincsenek bekapcsolva. A munkaidőt és a túlórát kézzel is megadhatod a Hónap nézetben."),
        h("button", { class: "btn", onclick: async () => { state.user = await api("PUT", "/me", { punches_enabled: true }); render(); } }, "Gombok bekapcsolása")));
      return;
    }
    const st = data.state;
    const mkBtn = (kind, cls, enabled) => h("button", { class: "btn huge " + cls, id: "punch-" + kind, disabled: !enabled, onclick: () => press(kind) }, KIND_HU[kind]);
    const tr = (p) => h("tr", {}, h("td", {}, p.local.slice(11)), h("td", {}, KIND_HU[p.kind]),
      h("td", {}, p.status === "open" ? h("span", { class: "pill amber" }, p.kind === "start" ? "nincs befejezve" : "nincs folytatva") : p.status === "orphan" ? h("span", { class: "pill red" }, "árva") : null, p.issue && p.status === "paired" ? h("span", { class: "pill amber", title: p.issue }, "figyelmeztetés") : null),
      h("td", {}, p.note), h("td", {}, h("button", { class: "btn small ghost", onclick: () => editPunch(p) }, "Szerk."), " ", h("button", { class: "btn small danger", onclick: async () => { if (confirm("Törlöd?")) draw(await api("DELETE", "/punches/" + p.id)); } }, "Töröl")));
    const kind = h("select", {}, Object.entries(KIND_HU).map(([k, v]) => h("option", { value: k }, v)));
    const when = h("input", { type: "datetime-local", value: data.date + "T08:00" });
    const note = h("input", { type: "text", placeholder: "Megjegyzés" });
    const day = data.day, r = day.result;
    const ovH = h("input", { type: "text", inputmode: "decimal", placeholder: "pl. 8,5", value: day.override.hours_min != null ? fmtHours(day.override.hours_min) : "" });
    const ovO = h("input", { type: "text", inputmode: "decimal", placeholder: "pl. 1,5", value: day.override.overtime_min != null ? fmtHours(day.override.overtime_min) : "" });
    const errBox = h("div");
    box.replaceChildren(
      h("div", { class: "card accent" }, h("div", { class: "punches" }, mkBtn("start", "blue", true), mkBtn("pause", "", st.open_start && !st.open_pause), mkBtn("continue", "", st.open_pause), mkBtn("stop", "", st.open_start)),
        h("p", { class: "muted small" }, "Csak időbélyeg kerül mentésre, nincs futó számláló. Időtartam csak párosított indítás–befejezésre számolódik.")),
      h("div", { class: "card" }, h("h2", {}, `Időbélyegek – ${dateHu(data.date)}`),
        data.punches.length ? h("div", { class: "scroll" }, h("table", { id: "punch-table" }, h("thead", {}, h("tr", {}, h("th", {}, "Idő"), h("th", {}, "Típus"), h("th", {}, "Állapot"), h("th", {}, "Megjegyzés"), h("th", {}, ""))), h("tbody", {}, data.punches.map(tr)))) : h("p", { class: "muted" }, "Erre a napra nincs időbélyeg."),
        data.pairs.length ? h("div", { style: "margin-top:.6rem" }, h("h3", {}, "Párosított időszakok"), data.pairs.map((p) => h("div", {}, `${p.start} – ${p.stop}: ledolgozott ${fmtMin(p.worked_min)}${p.pause_min ? ", szünet " + p.pause_min + " p" : ""}`))) : null,
        h("div", { class: "dayline" }, h("strong", {}, "Napi eredmény: "), r.overtime_min == null ? "túlóra nem számolható" : "túlóra " + fmtMin(r.overtime_min), r.worked_min != null ? ", ledolgozott " + fmtMin(r.worked_min) : "",
          h("div", { class: "muted small" }, r.explain), (r.flags || []).map((f) => h("div", { class: "small neg" }, f)),
          r.required_rest_min != null ? h("div", { class: "small muted" }, `Szükséges pihenő: ${r.required_rest_min} p, kivett: ${r.rest_taken_min} p, hiányzó: ${r.missing_rest_min} p`) : null)),
      h("div", { class: "card" }, h("h3", {}, "Időbélyeg kézi felvétele"),
        h("div", { class: "row" }, h("label", {}, "Típus", kind), h("label", {}, "Időpont", when), h("label", { class: "grow" }, "Megjegyzés", note),
          h("button", { class: "btn", onclick: async () => { try { draw(await api("POST", "/punches", { kind: kind.value, ts: when.value, note: note.value })); } catch (ex) { errBox.replaceChildren(msg("err", ex.message)); } } }, "Hozzáadás")), errBox),
      h("div", { class: "card" }, h("h3", {}, "Kézi napi óraszám / túlóra"),
        h("div", { class: "row" }, h("label", {}, "Napi óraszám (kézi, megbízható)", ovH), h("label", {}, "Napi túlóra (kézi, mindig felülír)", ovO),
          h("button", { class: "btn", onclick: async () => {
            const hm = parseHours(ovH.value), om = parseHours(ovO.value);
            if (isNaN(hm) || isNaN(om)) { alert("Érvénytelen óraszám"); return; }
            await api("PUT", "/day-overrides", { date: data.date, hours_min: hm, overtime_min: om }); load();
          } }, "Mentés"))));
  };

  const editPunch = (p) => {
    const t = prompt("Új időpont (ÉÉÉÉ-HH-NN ÓÓ:PP)", p.local.replace("T", " "));
    if (!t) return;
    api("PUT", "/punches/" + p.id, { kind: p.kind, ts: t.trim().replace(" ", "T"), note: p.note }).then(draw).catch((ex) => alert(ex.message));
  };

  const load = async () => draw(await api("GET", "/punches?date=" + state.punchDate));
  main.replaceChildren(h("div", { class: "card" }, h("div", { class: "row" }, h("label", {}, "Nap", dateIn))), box);
  await load();
}

// ---------- Projektek (Lista + Anyag + Raktár + Import) ----------
async function viewProjektek(main) {
  await loadProjects();
  const body = h("div");
  const subs = [
    ["lista", "Lista"], ["anyag", "Anyag"], ["raktar", "Raktár"], ["import", "Import"],
  ];
  const nav = h("nav", { class: "subtabs" }, subs.map(([id, label]) =>
    h("button", {
      type: "button", class: state.projektekSub === id ? "active" : "",
      onclick: () => { state.projektekSub = id; viewProjektek(main); },
    }, label)));
  main.replaceChildren(
    h("div", { class: "card" },
      h("h2", {}, "Projektek"),
      h("p", { class: "muted small" }, "Projektlista, anyagrendelés, céges raktár és Excel-import egy helyen. Az állapot mező a Naplóval közös."),
      nav),
    body);
  const views = { lista: viewProjektLista, anyag: viewAnyag, raktar: viewRaktar, import: viewImport };
  await views[state.projektekSub](body);
}

async function viewProjektLista(main) {
  await loadProjects();
  const draw = () => {
    const list = state.projects.map((p) => {
      const name = h("input", { type: "text", value: p.name });
      const client = h("input", { type: "text", value: p.client, placeholder: "Ügyfél" });
      const addr = h("input", { type: "text", value: p.address, placeholder: "Cím" });
      let statusPreset = PROJECT_STATUSES.find((s) => p.status === s || (p.status || "").startsWith(s + " ") || (p.status || "").startsWith(s + " –") || (p.status || "").startsWith(s + " -")) || "";
      let statusExtra = "";
      if (statusPreset && (p.status || "").startsWith(statusPreset)) {
        statusExtra = (p.status || "").slice(statusPreset.length).replace(/^\s*[–-]\s*/, "");
      } else if (!statusPreset) {
        statusExtra = p.status || "";
      }
      const statusExtraIn = h("input", { type: "text", value: statusExtra, placeholder: "Szabad szöveg" });
      const statusChips = h("div", { class: "chip-row" });
      const drawChips = () => {
        statusChips.replaceChildren(...PROJECT_STATUSES.map((s) => h("button", {
          type: "button", class: "chip status" + (statusPreset === s ? " on" : ""),
          onclick: () => { statusPreset = statusPreset === s ? "" : s; drawChips(); },
        }, s)));
      };
      drawChips();
      const statusValue = () => [statusPreset, statusExtraIn.value.trim()].filter(Boolean).join(" – ");
      const mnote = h("input", { type: "text", value: p.materials_note || "", placeholder: "Anyagok a projekt sorában (az importból)" });
      const ptools = h("input", { type: "text", value: p.tools || "", placeholder: "Projekt eszközlista" });
      const aliases = h("input", { type: "text", value: (p.aliases || []).filter((a) => a !== p.name).join("; "), placeholder: "Aliasok, pontosvesszővel" });
      const e = h("div");
      return h("div", { class: "card" },
        h("div", { class: "row" }, h("label", { class: "grow" }, "Név", name), h("label", { class: "grow" }, "Ügyfél", client), h("label", { class: "grow" }, "Cím", addr)),
        h("div", { style: "margin:.5rem 0 .3rem" }, h("div", { class: "small muted" }, "Állapot (Naplóval közös)"), statusChips,
          h("label", { class: "grow", style: "display:block;margin-top:.35rem" }, "Egyéb", statusExtraIn)),
        h("div", { class: "row", style: "margin-top:.5rem" },
          h("label", { class: "grow" }, "Aliasok", aliases),
          h("button", { class: "btn small", onclick: async () => {
            try {
              await api("PUT", "/projects/" + p.id, {
                name: name.value, client: client.value, address: addr.value, status: statusValue(),
                materials_note: mnote.value, tools: ptools.value,
                aliases: aliases.value.split(";").map((s) => s.trim()).filter(Boolean),
              });
              await loadProjects(); e.replaceChildren(msg("ok", "Mentve")); draw();
            } catch (ex) { e.replaceChildren(msg("err", ex.message)); }
          } }, "Mentés")),
        h("div", { class: "row", style: "margin-top:.5rem" },
          h("label", { class: "grow" }, "Anyagok megjegyzés (export fejlécsor)", mnote),
          h("label", { class: "grow" }, "Eszközlista (export fejlécsor)", ptools)), e);
    });
    const nn = h("input", { type: "text", placeholder: "Új projekt neve" });
    let newStatus = "Tervben";
    const newChips = h("div", { class: "chip-row" });
    const drawNewChips = () => {
      newChips.replaceChildren(...PROJECT_STATUSES.map((s) => h("button", {
        type: "button", class: "chip status" + (newStatus === s ? " on" : ""),
        onclick: () => { newStatus = newStatus === s ? "" : s; drawNewChips(); },
      }, s)));
    };
    drawNewChips();
    const ne = h("div");
    main.replaceChildren(
      h("div", { class: "card accent" },
        h("div", { class: "row" }, h("label", { class: "grow" }, "Új projekt", nn),
          h("button", { class: "btn", onclick: async () => {
            try {
              await api("POST", "/projects", { name: nn.value, status: newStatus });
              await loadProjects(); draw();
            } catch (ex) { ne.replaceChildren(msg("err", ex.message)); }
          } }, "Létrehozás")),
        h("div", { style: "margin-top:.5rem" }, h("div", { class: "small muted" }, "Kezdő állapot"), newChips),
        ne, h("p", { class: "muted small" }, "A Naplóban beírt helyszín aliasként megjegyződik.")),
      list.length ? list : h("p", { class: "muted" }, "Még nincs projekt."));
  };
  draw();
}

async function viewRaktar(main) {
  const msgBox = h("div");
  const items = h("input", { type: "text", placeholder: "10db ds18b20, 5m kábel", autocomplete: "off" });
  const date = h("input", { type: "date", value: todayStr() });
  const note = h("input", { type: "text", placeholder: "Megjegyzés (opcionális)" });
  const outChk = h("input", { type: "checkbox" });
  const projSel = h("select", {}, h("option", { value: "" }, "— csak raktár —"), state.projects.map((p) => h("option", { value: p.id }, p.name)));
  const listBox = h("div");

  const loadLists = async () => {
    let [bal, mvs] = await Promise.all([api("GET", "/warehouse"), api("GET", "/warehouse/movements")]);
    bal = bal || []; mvs = mvs || [];
    listBox.replaceChildren(
      h("div", { class: "card" }, h("h2", {}, "Raktárkészlet"),
        bal.length ? h("div", { class: "scroll" }, h("table", {},
          h("thead", {}, h("tr", {}, h("th", {}, "Anyag"), h("th", {}, "Egység"), h("th", { class: "num" }, "Készlet"))),
          h("tbody", {}, bal.map((b) => h("tr", {},
            h("td", {}, b.material), h("td", {}, b.unit),
            h("td", { class: "num " + (b.qty < 0 ? "neg" : "") }, fmtQty(b.qty)))))))
          : h("p", { class: "muted" }, "Üres a raktár.")),
      h("div", { class: "card" }, h("h2", {}, "Mozgások"),
        mvs.length ? h("div", { class: "scroll" }, h("table", {},
          h("thead", {}, h("tr", {}, h("th", {}, "Dátum"), h("th", {}, "Anyag"), h("th", { class: "num" }, "Mennyiség"), h("th", {}, "Projekt"), h("th", {}, "Megjegyzés"), h("th", {}, "Rögzítette"), h("th", {}, ""))),
          h("tbody", {}, mvs.map((m) => h("tr", {},
            h("td", {}, dateHu(m.moved_on)), h("td", {}, m.material),
            h("td", { class: "num " + (m.qty < 0 ? "neg" : "") }, (m.qty > 0 ? "+" : "") + fmtQty(m.qty) + " " + m.unit),
            h("td", {}, m.project || "—"), h("td", {}, m.note), h("td", {}, m.creator),
            h("td", {}, (m.created_by === state.user.id || state.user.is_admin)
              ? h("button", { class: "btn small danger", onclick: async () => {
                if (confirm("Törlöd ezt a mozgást?")) { await api("DELETE", "/warehouse/" + m.id); loadLists(); }
              } }, "Törlés") : null))))))
          : h("p", { class: "muted" }, "Nincs mozgás.")));
  };

  const submit = async () => {
    try {
      const payload = {
        text: items.value, date: date.value, note: note.value,
        out: outChk.checked, project_id: projSel.value ? parseInt(projSel.value, 10) : 0,
      };
      const res = await api("POST", "/warehouse", payload);
      msgBox.replaceChildren(msg("ok", `${res.created} tétel rögzítve.`), (res.warnings || []).map((w) => msg("warn", w)));
      items.value = ""; await loadLists();
    } catch (ex) { msgBox.replaceChildren(msg("err", ex.message)); }
  };
  items.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); submit(); } });
  projSel.addEventListener("change", () => { if (projSel.value) outChk.checked = true; });

  main.replaceChildren(
    h("div", { class: "card accent" }, h("h2", {}, "Raktár bevétel / kiadás"),
      h("p", { class: "muted small" }, "Céges készlet. Kiadás projektre: a raktárból levon, és a projekt anyagrendelésébe is beírja."),
      h("div", { class: "row" }, h("label", { class: "grow" }, "Tételek", items), h("label", {}, "Dátum", date)),
      h("div", { class: "row", style: "margin-top:.5rem" },
        h("label", { class: "grow" }, "Megjegyzés", note),
        h("label", { class: "grow" }, "Projekt (kiadáskor)", projSel),
        h("label", { style: "flex-direction:row;align-items:center;gap:.4rem;color:var(--text)" }, outChk, "Kiadás"),
        h("button", { class: "btn blue", onclick: submit }, "Rögzítés")),
      msgBox),
    listBox);
  await loadLists();
}

// ---------- Import ----------
async function viewImport(main) {
  const ta = h("textarea", { class: "desc", style: "min-height:12rem;font-family:monospace;font-size:.85rem", placeholder: "Illeszd be az Excel táblát (Dátum, Elvégzett munka, Anyagok, Túlóra, ESZKÖZLISTA) vagy tölts fel TSV/CSV fájlt", "aria-label": "Import szöveg" });
  const file = h("input", { type: "file", accept: ".tsv,.csv,.txt,text/tab-separated-values,text/csv,text/plain", "aria-label": "Fájl" });
  const structured = h("input", { type: "checkbox" });
  const out = h("div");
  file.addEventListener("change", async () => {
    if (file.files[0]) ta.value = await file.files[0].text();
  });
  const run = async (dry) => {
    if (!ta.value.trim()) { out.replaceChildren(msg("err", "Nincs mit importálni")); return; }
    if (!dry && !confirm("Biztosan importálod a bejegyzéseket?")) return;
    out.replaceChildren(h("p", { class: "muted" }, "Feldolgozás…"));
    try {
      const rep = await api("POST", "/import", { text: ta.value, dry_run: dry, structured_materials: structured.checked });
      draw(rep);
    } catch (ex) { out.replaceChildren(msg("err", ex.message)); }
  };
  const draw = (rep) => {
    const s = rep.stats;
    const projects = (rep.projects || []);
    out.replaceChildren(
      msg(rep.dry_run ? "warn" : "ok", (rep.dry_run ? "Próba (még nem mentett semmit): " : "Importálva: ") +
        `${s.entries} bejegyzés, ${s.projects} projekt (${s.new_projects} új), ${s.duplicates} már megvolt, ${s.skipped} kihagyott sor, ${s.warnings} figyelmeztetés.`),
      h("p", { class: "small muted" }, `Túlórás: ${s.with_overtime}, eszközlistás: ${s.with_tools}, szöveges anyag: ${s.with_materials_text}, strukturált anyag: ${s.structured_materials}`),
      rep.dry_run && s.entries ? h("button", { class: "btn", onclick: () => run(false) }, "Import véglegesítése") : null,
      (rep.skipped || []).length ? h("div", { class: "card" }, h("h2", {}, "Kihagyott sorok"),
        h("table", {}, h("thead", {}, h("tr", {}, h("th", {}, "Sor"), h("th", {}, "Ok"), h("th", {}, "Tartalom"))),
          h("tbody", {}, rep.skipped.map((k) => h("tr", {}, h("td", {}, k.row), h("td", {}, k.reason), h("td", { class: "small muted" }, k.raw.replaceAll("\t", " | ")))))) ) : null,
      projects.map((p) => h("div", { class: "card" },
        h("div", {}, h("strong", {}, p.name), " ", h("span", { class: "pill " + (p.new ? "amber" : "green") }, p.new ? "új projekt" : "meglévő"),
          p.similar ? h("span", { class: "muted small" }, ` hasonló meglévő: ${p.similar}`) : null,
          h("span", { class: "muted small" }, ` — ${p.imported} új, ${p.duplicates} duplikált`)),
        p.status ? h("div", { class: "small muted" }, "Állapot: " + p.status) : null,
        (p.warnings || []).map((w) => msg("warn", w)))));
  };
  main.replaceChildren(
    h("div", { class: "card accent" }, h("h2", {}, "Régi Excel import"),
      h("p", { class: "muted small" }, "Projekt blokkok: fejlécsor (projekt neve, állapot, anyagok), alatta dátumos sorok. Először mindig próbaimport fut, semmi nem mentődik, amíg nem véglegesíted. Ugyanaz a bejegyzés (projekt + dátum + leírás) nem kerül be kétszer."),
      h("label", {}, "Fájl", file), ta,
      h("label", { style: "flex-direction:row;align-items:center;gap:.5rem;color:var(--text);font-size:.95rem;margin-top:.5rem" }, structured, "Tisztán olvasható anyagokat az anyagegyenlegbe is számoljon (alapból csak szövegként tárolja)"),
      h("div", { class: "row", style: "margin-top:.5rem" }, h("button", { class: "btn", onclick: () => run(true) }, "Próbaimport"))),
    out);
}

// ---------- Beállítások ----------
async function viewBeallitasok(main) {
  const name = h("input", { type: "text", value: state.user.display_name });
  const punch = h("input", { type: "checkbox", checked: state.user.punches_enabled });
  const pmsg = h("div");
  const cur = h("input", { type: "password", autocomplete: "current-password" });
  const nw = h("input", { type: "password", autocomplete: "new-password" });
  const pwmsg = h("div");
  const sections = [
    h("div", { class: "card accent" }, h("h2", {}, "Saját beállítások"),
      h("div", { class: "row" }, h("label", { class: "grow" }, "Megjelenített név", name),
        h("label", { style: "flex-direction:row;align-items:center;gap:.5rem;color:var(--text);font-size:1rem" }, punch, "Indítás / szünet / befejezés gombok használata"),
        h("button", { class: "btn", onclick: async () => { try { state.user = await api("PUT", "/me", { display_name: name.value, punches_enabled: punch.checked }); pmsg.replaceChildren(msg("ok", "Mentve")); await loadUsers(); } catch (ex) { pmsg.replaceChildren(msg("err", ex.message)); } } }, "Mentés")), pmsg),
    h("div", { class: "card" }, h("h2", {}, "Jelszó módosítása"),
      h("div", { class: "row" }, h("label", {}, "Jelenlegi jelszó", cur), h("label", {}, "Új jelszó (min. 8 karakter)", nw),
        h("button", { class: "btn", onclick: async () => { try { await api("POST", "/me/password", { current: cur.value, new: nw.value }); cur.value = nw.value = ""; pwmsg.replaceChildren(msg("ok", "Jelszó módosítva")); } catch (ex) { pwmsg.replaceChildren(msg("err", ex.message)); } } }, "Módosítás")), pwmsg),
  ];
  if (state.user.is_admin) sections.push(await adminSection());
  main.replaceChildren(...sections);
}

async function adminSection() {
  await loadUsers();
  const wrap = h("div");
  const draw = async () => {
    await loadUsers();
    const un = h("input", { type: "text", placeholder: "felhasználónév", autocapitalize: "none" });
    const dn = h("input", { type: "text", placeholder: "Teljes név" });
    const pw = h("input", { type: "password", placeholder: "jelszó (min. 8)", autocomplete: "new-password" });
    const adm = h("input", { type: "checkbox" });
    const err = h("div");
    const year = new Date().getFullYear();
    const hol = (await api("GET", "/holidays?year=" + year)) || [];
    const hd = h("input", { type: "date" }), hn = h("input", { type: "text", placeholder: "Név (pl. áthelyezett pihenőnap)" });
    wrap.replaceChildren(
      h("div", { class: "card" }, h("h2", {}, "Felhasználók (admin)"),
        h("div", { class: "scroll" }, h("table", { id: "users-table" }, h("thead", {}, h("tr", {}, h("th", {}, "Név"), h("th", {}, "Belépési név"), h("th", {}, "Admin"), h("th", {}, "Időbélyeg gombok"), h("th", {}, "Aktív"), h("th", {}, "Új jelszó"))),
          h("tbody", {}, state.users.map((u) => {
            const np = h("input", { type: "password", placeholder: "új jelszó", autocomplete: "new-password" });
            const toggle = (field) => async (e) => { try { await api("PUT", "/users/" + u.id, { [field]: e.target.checked }); draw(); } catch (ex) { alert(ex.message); e.target.checked = !e.target.checked; } };
            return h("tr", {}, h("td", {}, u.display_name), h("td", {}, u.username),
              h("td", {}, h("input", { type: "checkbox", checked: u.is_admin, onchange: toggle("is_admin") })),
              h("td", {}, h("input", { type: "checkbox", checked: u.punches_enabled, onchange: toggle("punches_enabled") })),
              h("td", {}, h("input", { type: "checkbox", checked: u.active, onchange: toggle("active") })),
              h("td", {}, h("div", { class: "row" }, np, h("button", { class: "btn small ghost", onclick: async () => { try { await api("PUT", "/users/" + u.id, { password: np.value }); np.value = ""; alert("Jelszó módosítva"); } catch (ex) { alert(ex.message); } } }, "Beállít"))));
          })))),
        h("h3", { style: "margin-top:1rem" }, "Új felhasználó"),
        h("div", { class: "row" }, h("label", {}, "Belépési név", un), h("label", {}, "Név", dn), h("label", {}, "Jelszó", pw),
          h("label", { style: "flex-direction:row;align-items:center;gap:.4rem" }, adm, "admin"),
          h("button", { class: "btn", onclick: async () => { try { await api("POST", "/users", { username: un.value, display_name: dn.value, password: pw.value, is_admin: adm.checked }); draw(); } catch (ex) { err.replaceChildren(msg("err", ex.message)); } } }, "Létrehozás")), err),
      h("div", { class: "card" }, h("h2", {}, `Ünnepnapok ${year} (hétvégeként számítanak)`),
        h("p", { class: "muted small" }, "A törvényes ünnepnapok automatikusak. Áthelyezett pihenőnapokat itt kézzel add hozzá. (Az ünnepnap = hétvége szabály feltételezés, még nincs megerősítve.)"),
        h("div", { class: "scroll" }, h("table", {}, h("tbody", {}, hol.map((x) => h("tr", {}, h("td", {}, dateHu(x.date)), h("td", {}, x.name), h("td", {}, x.custom ? h("button", { class: "btn small danger", onclick: async () => { await api("DELETE", "/holidays/" + x.date); draw(); } }, "Töröl") : h("span", { class: "muted small" }, "automatikus"))))))),
        h("div", { class: "row", style: "margin-top:.6rem" }, h("label", {}, "Dátum", hd), h("label", { class: "grow" }, "Név", hn),
          h("button", { class: "btn", onclick: async () => { try { await api("POST", "/holidays", { date: hd.value, name: hn.value }); draw(); } catch (ex) { alert(ex.message); } } }, "Hozzáadás"))));
  };
  await draw();
  return wrap;
}

boot();
