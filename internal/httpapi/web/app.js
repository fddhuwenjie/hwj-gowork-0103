/* 机场助航灯光回路绝缘测试与夜航放行 —— 前端交互脚本（原生 JS，无外部依赖） */
"use strict";

const $ = (sel) => document.querySelector(sel);

/* ---------- 通用请求 ---------- */

async function api(method, path, body) {
  const opts = { method, headers: { "Content-Type": "application/json", "X-Actor": "web-user" } };
  if (body !== undefined) opts.body = JSON.stringify(body);
  let resp;
  try {
    resp = await fetch(path, opts);
  } catch (e) {
    throw { code: "NETWORK", message: "网络错误或服务不可达" };
  }
  let data = null;
  try { data = await resp.json(); } catch (e) { /* 空响应 */ }
  if (!resp.ok) {
    const err = (data && data.error) || { code: "UNKNOWN", message: "请求失败 " + resp.status };
    err.status = resp.status;
    throw err;
  }
  return data;
}

/* ---------- 全局提示 ---------- */

function showBanner(msg, isError) {
  const b = $("#banner");
  b.textContent = msg;
  b.classList.remove("hidden");
  b.classList.toggle("info", !isError);
  clearTimeout(b._timer);
  b._timer = setTimeout(() => b.classList.add("hidden"), 6000);
}

function describeError(e) {
  let msg = `[${e.code || "ERROR"}] ${e.message || "未知错误"}`;
  if (e.status === 409) msg = "冲突：" + msg;
  if (e.details) {
    const extra = Object.entries(e.details).map(([k, v]) => `${k}=${JSON.stringify(v)}`).join(" ");
    if (extra) msg += `（${extra}）`;
  }
  return msg;
}

/* ---------- 渲染辅助 ---------- */

const STATUS_LABEL = {
  active: "在用", disabled: "已停用", maintenance: "检修中",
  applied: "已申请", isolated: "已隔离", restored: "已恢复", voided: "已作废",
  draft: "草稿", submitted: "已申报", approved: "已批准", rejected: "已退回",
  cancelled: "已取消", expired: "已逾期/到期",
  in_progress: "进行中", completed: "已完成",
  open: "未处理", in_maintenance: "维护中", closed: "已关闭",
  issued: "已签发", revoked: "已撤销",
  pending: "待定", pass: "合格", fail: "不合格", none: "未判定",
  sealed: "已封存", archived: "已归档", valid: "有效",
};
const STATUS_CLASS = {
  active: "ok", isolated: "warn", approved: "ok", pass: "ok", sealed: "ok", issued: "ok", closed: "ok", completed: "ok", valid: "ok",
  disabled: "danger", fail: "danger", open: "danger", revoked: "danger", expired: "danger", rejected: "danger",
  in_progress: "info", in_maintenance: "info", submitted: "info", applied: "info",
};
const RISK_LABEL = { high: "高", medium: "中", low: "低" };

function label(s) { return STATUS_LABEL[s] || s || "-"; }
function tag(s) { return `<span class="tag ${STATUS_CLASS[s] || ""}">${label(s)}</span>`; }
function esc(s) { return String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c])); }
function shortId(id) { return id ? esc(id.slice(0, 18)) + "…" : "-"; }

function renderList(el, items, rowFn, cols) {
  if (!items || items.length === 0) {
    el.innerHTML = `<div class="empty">暂无数据</div>`;
    return;
  }
  const head = cols.map((c) => `<th>${esc(c)}</th>`).join("");
  const rows = items.map((it) => `<tr>${rowFn(it)}</tr>`).join("");
  el.innerHTML = `<table><thead><tr>${head}</tr></thead><tbody>${rows}</tbody></table>`;
}

function setLoading(el) { el.innerHTML = `<div class="loading">加载中</div>`; }

async function loadInto(el, fn, rowFn, cols) {
  setLoading(el);
  try {
    const items = await fn();
    renderList(el, items, rowFn, cols);
  } catch (e) {
    el.innerHTML = `<div class="empty">${esc(describeError(e))}</div>`;
  }
}

/* 提交按钮 loading 与禁用态 */
async function withBusy(form, fn) {
  const btn = form.querySelector('button[type="submit"]');
  btn.disabled = true;
  const old = btn.textContent;
  btn.textContent = "处理中…";
  try {
    await fn();
  } finally {
    btn.disabled = false;
    btn.textContent = old;
  }
}

function formData(form) {
  const data = {};
  new FormData(form).forEach((v, k) => { data[k] = v; });
  form.querySelectorAll('input[type="checkbox"]').forEach((c) => { data[c.name] = c.checked; });
  form.querySelectorAll('input[type="number"]').forEach((n) => { if (n.value !== "") data[n.name] = Number(n.value); });
  return data;
}

function bindForm(id, handler) {
  const form = $("#" + id);
  if (!form) return;
  form.addEventListener("submit", (ev) => {
    ev.preventDefault();
    withBusy(form, async () => {
      try {
        await handler(formData(form));
        form.reset();
      } catch (e) {
        showBanner(describeError(e), true);
      }
    });
  });
}

/* ---------- 页签切换 ---------- */

document.querySelectorAll(".tab").forEach((tab) => {
  tab.addEventListener("click", () => {
    document.querySelectorAll(".tab").forEach((t) => t.classList.remove("active"));
    document.querySelectorAll(".panel").forEach((p) => p.classList.add("hidden"));
    tab.classList.add("active");
    $("#tab-" + tab.dataset.tab).classList.remove("hidden");
    refreshTab(tab.dataset.tab);
  });
});

function refreshTab(name) {
  if (name === "windows") loadWindows();
  if (name === "anomaly") loadAnomalies();
  if (name === "release") loadReleases();
  if (name === "master") loadMaster();
}

/* ---------- 健康检查 ---------- */

async function checkHealth() {
  const badge = $("#healthBadge");
  try {
    await api("GET", "/healthz");
    badge.textContent = "服务正常";
    badge.className = "health ok";
  } catch (e) {
    badge.textContent = "服务异常";
    badge.className = "health bad";
  }
}

/* ---------- 主数据 ---------- */

bindForm("formRegion", async (d) => {
  const m = await api("POST", "/api/regions", d);
  showBanner(`区域已创建：${m.id}`, false);
  loadMaster();
});
bindForm("formCCR", async (d) => {
  const m = await api("POST", "/api/ccrs", d);
  showBanner(`调光器已创建：${m.id}`, false);
  loadMaster();
});
bindForm("formCircuit", async (d) => {
  const m = await api("POST", "/api/circuits", d);
  showBanner(`回路已创建：${m.id}`, false);
  loadMaster();
});
bindForm("formSegment", async (d) => {
  const cid = d.circuit_id; delete d.circuit_id;
  const m = await api("POST", `/api/circuits/${encodeURIComponent(cid)}/segments`, d);
  showBanner(`区段已创建：${m.id}`, false);
});
bindForm("formWeather", async (d) => {
  const rid = d.region_id; delete d.region_id;
  d.level = Number(d.level);
  await api("POST", `/api/regions/${encodeURIComponent(rid)}/weather`, d);
  showBanner("天气等级已填报", false);
});
bindForm("formRule", async (d) => {
  let content;
  try { content = JSON.parse(d.content); } catch (e) { showBanner("规则内容不是合法 JSON", true); return; }
  const m = await api("POST", "/api/rules", { code: d.code, created_by: d.created_by, content });
  showBanner(`规则已起草：${m.id}（需启用后生效）`, false);
  loadMaster();
});
bindForm("formRuleActivate", async (d) => {
  await api("POST", `/api/rules/${encodeURIComponent(d.id)}/activate`, { expected_version: d.expected_version });
  showBanner("规则已启用", false);
});
bindForm("formInstrument", async (d) => {
  const m = await api("POST", "/api/instruments", d);
  showBanner(`仪器已创建：${m.id}`, false);
  loadMaster();
});
bindForm("formCert", async (d) => {
  const iid = d.instrument_id; delete d.instrument_id;
  await api("POST", `/api/instruments/${encodeURIComponent(iid)}/certs`, d);
  showBanner("校准证书已登记", false);
});
bindForm("formIsolation", async (d) => {
  const m = await api("POST", "/api/isolations", d);
  showBanner(`隔离许可已申请：${m.id}`, false);
  loadMaster();
});
bindForm("formConfirmIsolation", async (d) => {
  await api("POST", `/api/isolations/${encodeURIComponent(d.id)}/confirm-isolate`, d);
  showBanner("回路已隔离（双人确认完成）", false);
  loadMaster();
});
bindForm("formRestoreIsolation", async (d) => {
  await api("POST", `/api/isolations/${encodeURIComponent(d.id)}/restore`, { expected_version: d.expected_version });
  showBanner("隔离已恢复", false);
  loadMaster();
});

function loadMaster() {
  loadInto($("#masterLists"), async () => {
    const [regions, ccrs, circuits] = await Promise.all([
      api("GET", "/api/regions?limit=50"), api("GET", "/api/ccrs?limit=50"), api("GET", "/api/circuits?limit=50"),
    ]);
    return [
      ...regions.items.map((x) => ({ kind: "区域", ...x })),
      ...ccrs.items.map((x) => ({ kind: "调光器", ...x })),
      ...circuits.items.map((x) => ({ kind: "回路", ...x })),
    ];
  }, (it) => `<td>${esc(it.kind)}</td><td class="mono" title="${esc(it.id)}">${shortId(it.id)}</td>
    <td>${esc(it.code)}</td><td>${esc(it.name)}</td><td>${it.risk_level ? RISK_LABEL[it.risk_level] : "-"}</td><td>${tag(it.status)}</td>`,
    ["类型", "ID", "编码", "名称", "风险", "状态"]);
  loadInto($("#masterExtra"), async () => {
    const [rules, insts, isos] = await Promise.all([
      api("GET", "/api/rules?limit=20"), api("GET", "/api/instruments?limit=20"), api("GET", "/api/isolations?limit=20"),
    ]);
    return [
      ...rules.items.map((x) => ({ kind: "规则", key: x.code, id: x.id, status: x.status })),
      ...insts.items.map((x) => ({ kind: "仪器", key: x.code, id: x.id, status: x.status })),
      ...isos.items.map((x) => ({ kind: "隔离", key: x.circuit_id, id: x.id, status: x.status })),
    ];
  }, (it) => `<td>${esc(it.kind)}</td><td class="mono" title="${esc(it.id)}">${shortId(it.id)}</td>
    <td class="mono">${esc(it.key)}</td><td>${tag(it.status)}</td>`,
    ["类型", "ID", "标识", "状态"]);
}

/* ---------- 窗口编排 ---------- */

bindForm("formWindow", async (d) => {
  if (!d.idempotency_key) delete d.idempotency_key;
  const m = await api("POST", "/api/windows", d);
  showBanner(`窗口已创建：${m.id}（草稿，需申报与批准）`, false);
  loadWindows();
});

async function windowAction(id, action, version) {
  try {
    await api("POST", `/api/windows/${encodeURIComponent(id)}/${action}`, { expected_version: version });
    showBanner("窗口操作成功", false);
  } catch (e) {
    showBanner(describeError(e), true);
  }
  loadWindows();
}

function loadWindows() {
  loadInto($("#windowList"), () => api("GET", "/api/windows?limit=50").then((p) => p.items), (w) => {
    const ops = [];
    if (w.status === "draft") ops.push(`<button class="small" data-act="submit" data-id="${esc(w.id)}" data-v="${w.version}">申报</button>`);
    if (w.status === "submitted") {
      ops.push(`<button class="small" data-act="approve" data-id="${esc(w.id)}" data-v="${w.version}">批准</button>`);
      ops.push(`<button class="small ghost" data-act="reject" data-id="${esc(w.id)}" data-v="${w.version}">退回</button>`);
    }
    if (["draft", "submitted", "approved"].includes(w.status))
      ops.push(`<button class="small danger" data-act="cancel" data-id="${esc(w.id)}" data-v="${w.version}">取消</button>`);
    if (ops.length === 0) ops.push(`<button class="small" disabled>无可操作</button>`);
    return `<td class="mono" title="${esc(w.id)}">${shortId(w.id)}</td>
      <td class="mono" title="${esc(w.circuit_id)}">${shortId(w.circuit_id)}</td>
      <td class="muted">${esc(w.planned_start)}<br>${esc(w.planned_end)}</td>
      <td>${tag(w.status)}</td><td>${esc(w.applicant)}</td>
      <td><div class="ops">${ops.join("")}</div></td>`;
  }, ["窗口", "回路", "计划时段", "状态", "申报人", "操作"]);
  $("#windowList").querySelectorAll("button[data-act]").forEach((b) =>
    b.addEventListener("click", () => windowAction(b.dataset.id, b.dataset.act, Number(b.dataset.v))));
}
$("#btnRefreshWindows").addEventListener("click", loadWindows);

/* ---------- 分级测试闭环 ---------- */

bindForm("formTask", async (d) => {
  if (!d.idempotency_key) delete d.idempotency_key;
  const m = await api("POST", "/api/tasks", d);
  showBanner(`任务已创建：${m.id}（第 ${m.round} 轮）`, false);
});
bindForm("formTaskStart", async (d) => {
  await api("POST", `/api/tasks/${encodeURIComponent(d.id)}/start`, { expected_version: d.expected_version });
  showBanner("任务已启用，拓扑/天气/规则快照已冻结", false);
});

let currentTask = null;

$("#formLoadTask").addEventListener("submit", (ev) => {
  ev.preventDefault();
  loadTask($("#formLoadTask").elements.id.value.trim());
});
$("#btnLoadTask").addEventListener("click", () => {
  if (currentTask) loadTask(currentTask.id);
});

async function loadTask(id) {
  if (!id) return;
  const el = $("#taskDetail");
  setLoading(el);
  try {
    const detail = await api("GET", `/api/tasks/${encodeURIComponent(id)}`);
    currentTask = detail.task;
    renderTask(detail);
  } catch (e) {
    el.innerHTML = `<div class="empty">${esc(describeError(e))}</div>`;
  }
}

function renderTask(detail) {
  const t = detail.task;
  const readings = detail.readings || [];
  const el = $("#taskDetail");
  const snap = t.topology_snapshot;
  const levels = t.rule_snapshot ? t.rule_snapshot.content.levels.map((l) => l.voltage).join(" → ") : "-";
  let html = `<dl class="kv">
    <dt>任务</dt><dd class="mono">${esc(t.id)}（第 ${t.round} 轮）</dd>
    <dt>状态 / 结论</dt><dd>${tag(t.status)} ${tag(t.conclusion)}</dd>
    <dt>电压级次</dt><dd>${esc(levels)}</dd>
    <dt>天气快照</dt><dd>${t.weather_snapshot ? t.weather_snapshot.level + " 级" : "-"}</dd>
    <dt>规则快照</dt><dd>${t.rule_snapshot ? esc(t.rule_snapshot.code) : "-"}</dd>
    <dt>必测区段</dt><dd>${snap ? snap.segments.filter((s) => s.required).length : 0} 个</dd>
  </dl>`;
  if (snap) {
    html += `<table><thead><tr><th>区段</th><th>必测</th>${t.rule_snapshot ? t.rule_snapshot.content.levels.map((l) => `<th>${l.voltage}V</th>`).join("") : ""}</tr></thead><tbody>`;
    for (const seg of snap.segments) {
      const cells = (t.rule_snapshot ? t.rule_snapshot.content.levels : []).map((l) => {
        const rd = readings.filter((x) => x.segment_id === seg.id && x.voltage_level === l.voltage).pop();
        if (!rd) return `<td class="muted">缺</td>`;
        const state = rd.status === "sealed" ? (rd.judged === "pass" ? "ok" : "danger") : "info";
        const txt = rd.status === "sealed" ? `${rd.resistance_mohm}MΩ` : `${rd.resistance_mohm}MΩ（${label(rd.status)}）`;
        const sealBtn = rd.status === "draft" && t.status === "in_progress"
          ? `<br><button class="small" data-seal="${esc(rd.id)}" data-v="${rd.version}">封存</button>` : "";
        return `<td><span class="tag ${state}">${txt}</span>${sealBtn}</td>`;
      }).join("");
      html += `<tr><td>${esc(seg.name)}<br><span class="mono muted">${shortId(seg.id)}</span></td>
        <td>${seg.required ? "是" : "否"}</td>${cells}</tr>`;
    }
    html += `</tbody></table>`;
  }
  if (t.status === "in_progress") {
    html += `<div style="margin-top:10px"><button id="btnFinishTask" class="ghost">完成任务并汇总结论</button></div>`;
  }
  el.innerHTML = html;
  $("#formReading").classList.toggle("hidden", t.status !== "in_progress" && t.status !== "completed");
  el.querySelectorAll("button[data-seal]").forEach((b) =>
    b.addEventListener("click", async () => {
      try {
        await api("POST", `/api/readings/${encodeURIComponent(b.dataset.seal)}/seal`, { expected_version: Number(b.dataset.v) });
        showBanner("读数已封存判定", false);
      } catch (e) { showBanner(describeError(e), true); }
      loadTask(t.id);
    }));
  const fin = el.querySelector("#btnFinishTask");
  if (fin) fin.addEventListener("click", async () => {
    try {
      const done = await api("POST", `/api/tasks/${encodeURIComponent(t.id)}/finish`, { expected_version: t.version });
      showBanner(`任务完成，结论：${label(done.conclusion)}`, false);
    } catch (e) { showBanner(describeError(e), true); }
    loadTask(t.id);
  });
}

bindForm("formReading", async (d) => {
  if (!currentTask) { showBanner("请先加载任务", true); return; }
  await api("POST", `/api/tasks/${encodeURIComponent(currentTask.id)}/readings`, d);
  showBanner("读数已采集", false);
  loadTask(currentTask.id);
});

/* ---------- 异常与复测 ---------- */

async function anomalyAction(id, action, body) {
  try {
    const res = await api("POST", `/api/anomalies/${encodeURIComponent(id)}/${action}`, body);
    if (res && res.retest) showBanner(`工单已关闭，复测任务已创建：${res.retest.id}`, false);
    else showBanner("操作成功", false);
  } catch (e) { showBanner(describeError(e), true); }
  loadAnomalies();
}

function loadAnomalies() {
  const status = $("#anomalyStatusFilter").value;
  loadInto($("#anomalyList"), () =>
    api("GET", "/api/anomalies?limit=50" + (status ? `&status=${status}` : "")).then((p) => p.items), (a) => {
    const ops = [];
    if (a.status === "open")
      ops.push(`<button class="small" data-act="start" data-id="${esc(a.id)}" data-v="${a.version}">接单</button>`);
    if (["open", "in_maintenance"].includes(a.status)) {
      ops.push(`<button class="small" data-act="close" data-id="${esc(a.id)}" data-v="${a.version}">关闭</button>`);
      ops.push(`<button class="small ghost" data-act="close-retest" data-id="${esc(a.id)}" data-v="${a.version}">关闭并复测</button>`);
    }
    if (ops.length === 0) ops.push(`<button class="small" disabled>已了结</button>`);
    return `<td class="mono" title="${esc(a.id)}">${shortId(a.id)}</td>
      <td>${esc(a.title)}</td><td>${RISK_LABEL[a.risk_level] || "-"}</td><td>${tag(a.status)}</td>
      <td class="muted">${esc(a.maintenance_note || "-")}</td>
      <td><div class="ops">${ops.join("")}</div></td>`;
  }, ["工单", "异常", "风险", "状态", "维护记录", "操作"]);
  $("#anomalyList").querySelectorAll("button[data-act]").forEach((b) =>
    b.addEventListener("click", () => {
      if (b.dataset.act === "start") {
        anomalyAction(b.dataset.id, "start-maintenance", { expected_version: Number(b.dataset.v) });
      } else {
        const note = prompt("维护记录（必填）", "更换受潮接头并复测绝缘恢复");
        if (!note) return;
        anomalyAction(b.dataset.id, "close", {
          maintenance_note: note, closed_by: "web-user",
          expected_version: Number(b.dataset.v), create_retest: b.dataset.act === "close-retest",
        });
      }
    }));
}
$("#btnRefreshAnomalies").addEventListener("click", loadAnomalies);
$("#anomalyStatusFilter").addEventListener("change", loadAnomalies);

/* ---------- 复核与放行 ---------- */

bindForm("formReview", async (d) => {
  d.check_items = d.check_items.split(/[,，]/).map((s) => s.trim()).filter(Boolean);
  const m = await api("POST", "/api/power-reviews", d);
  showBanner(`复核单已提交：${m.id}`, false);
});
bindForm("formReviewApprove", async (d) => {
  delete d.id;
  const id = $("#formReviewApprove").elements.id.value.trim();
  await api("POST", `/api/power-reviews/${encodeURIComponent(id)}/approve`, d);
  showBanner("复核已批准", false);
});
bindForm("formRelease", async (d) => {
  if (!d.idempotency_key) delete d.idempotency_key;
  const m = await api("POST", "/api/releases", d);
  showBanner(`夜航放行已签发：${m.id}`, false);
  loadReleases();
});

async function revokeRelease(id, version) {
  const reason = prompt("撤销原因（必填）", "天气恶化不满足夜航条件");
  if (!reason) return;
  try {
    await api("POST", `/api/releases/${encodeURIComponent(id)}/revoke`, { reason, expected_version: version });
    showBanner("放行已撤销", false);
  } catch (e) { showBanner(describeError(e), true); }
  loadReleases();
}

function loadReleases() {
  loadInto($("#releaseList"), () => api("GET", "/api/releases?limit=50").then((p) => p.items), (x) => {
    const ops = x.status === "issued"
      ? `<button class="small danger" data-revoke="${esc(x.id)}" data-v="${x.version}">撤销</button>`
      : `<button class="small" disabled>已了结</button>`;
    return `<td class="mono" title="${esc(x.id)}">${shortId(x.id)}</td>
      <td class="mono" title="${esc(x.circuit_id)}">${shortId(x.circuit_id)}</td>
      <td>${esc(x.issued_by)}</td><td class="muted">${esc(x.expires_at)}</td>
      <td>${tag(x.status)}</td><td>${ops}</td>`;
  }, ["放行单", "回路", "签发人", "截止时间", "状态", "操作"]);
  $("#releaseList").querySelectorAll("button[data-revoke]").forEach((b) =>
    b.addEventListener("click", () => revokeRelease(b.dataset.revoke, Number(b.dataset.v))));
}
$("#btnRefreshReleases").addEventListener("click", loadReleases);

/* ---------- 夜航风险查询 ---------- */

$("#btnAtRisk").addEventListener("click", () => {
  const h = Number($("#riskWithin").value) || 12;
  loadInto($("#atRiskList"), () =>
    api("GET", `/api/queries/at-risk-circuits?within_hours=${h}`).then((p) => p.items), (x) =>
    `<td>${esc(x.circuit_code)}</td><td>${RISK_LABEL[x.risk_level]}</td>
     <td class="muted">${esc(x.window_start)}</td><td>${esc(x.reason)}</td>
     <td>${x.latest_round ? "第 " + x.latest_round + " 轮 " + tag(x.latest_conclusion) : "无任务"}</td>`,
    ["回路", "风险", "窗口开始", "风险原因", "最新轮次"]);
});

let unreleasedCursor = "";
$("#btnUnreleased").addEventListener("click", () => {
  unreleasedCursor = "";
  loadUnreleased(false);
});
$("#btnUnreleasedMore").addEventListener("click", () => loadUnreleased(true));

async function loadUnreleased(append) {
  const el = $("#unreleasedList");
  if (!append) setLoading(el);
  const risk = $("#unreleasedRisk").value;
  try {
    const page = await api("GET", `/api/queries/unreleased-tasks?limit=5${risk ? `&risk_level=${risk}` : ""}${unreleasedCursor ? `&cursor=${encodeURIComponent(unreleasedCursor)}` : ""}`);
    unreleasedCursor = page.next_cursor || "";
    $("#btnUnreleasedMore").classList.toggle("hidden", !unreleasedCursor);
    const items = append ? (el._items || []).concat(page.items) : page.items;
    el._items = items;
    renderList(el, items, (x) =>
      `<td class="mono" title="${esc(x.task_id)}">${shortId(x.task_id)}</td>
       <td>${esc(x.circuit_code)}</td><td>${RISK_LABEL[x.risk_level]}</td>
       <td>第 ${x.round} 轮</td><td>${tag(x.conclusion)}</td>`,
      ["任务", "回路", "风险", "轮次", "结论"]);
  } catch (e) {
    el.innerHTML = `<div class="empty">${esc(describeError(e))}</div>`;
  }
}

$("#btnExpiring").addEventListener("click", () => {
  const days = Number($("#expiringDays").value) || 30;
  loadInto($("#expiringList"), () =>
    api("GET", `/api/queries/expiring-instruments?days=${days}`).then((p) => p.items), (x) =>
    `<td>${esc(x.instrument_code)} ${esc(x.instrument_name)}</td>
     <td class="mono">${esc(x.cert_no)}</td><td class="muted">${esc(x.cert_expires_at)}</td>
     <td>${x.future_task_ids.length} 个未来任务</td>`,
    ["仪器", "证书", "证书到期", "占用"]);
});

$("#btnTrend").addEventListener("click", () => {
  const ccr = $("#trendCcr").value.trim();
  if (!ccr) { showBanner("请输入调光器 ID", true); return; }
  loadInto($("#trendList"), () =>
    api("GET", `/api/queries/ccr-trend?ccr_id=${encodeURIComponent(ccr)}`).then((p) => {
      const rows = [];
      for (const c of p.circuits || []) {
        for (const pt of c.points) {
          rows.push({ code: c.circuit_code, declining: c.declining, ...pt });
        }
      }
      return rows;
    }), (x) => {
      const delta = x.delta_from_prev === null || x.delta_from_prev === undefined ? "-"
        : (x.delta_from_prev < 0 ? `↓ ${Math.abs(x.delta_from_prev).toFixed(1)}` : `↑ ${x.delta_from_prev.toFixed(1)}`);
      return `<td>${esc(x.code)}${x.declining ? ' <span class="tag danger">衰减</span>' : ""}</td>
        <td>第 ${x.round} 轮</td><td>${x.min_mohm} MΩ</td><td>${delta}</td>`;
    }, ["回路", "轮次", "最小绝缘", "较上轮"]);
});

$("#btnDiff").addEventListener("click", () => {
  const c = $("#diffCircuit").value.trim(), f = $("#diffFrom").value.trim(), t = $("#diffTo").value.trim();
  if (!c || !f || !t) { showBanner("回路 ID 与两个规则编码均必填", true); return; }
  const el = $("#diffResult");
  setLoading(el);
  api("GET", `/api/queries/rule-diff?circuit_id=${encodeURIComponent(c)}&from_rule=${encodeURIComponent(f)}&to_rule=${encodeURIComponent(t)}`)
    .then((res) => {
      if (!res.items || res.items.length === 0) {
        el.innerHTML = `<div class="empty">共 ${res.total} 条读数，两个版本判定一致</div>`;
        return;
      }
      renderList(el, res.items, (x) =>
        `<td class="mono">${shortId(x.segment_id)}</td><td>${x.voltage_level}V</td>
         <td>${x.resistance_mohm} MΩ</td><td>${tag(x.from_judged)} → ${tag(x.to_judged)}</td>`,
        ["区段", "级次", "电阻", "判定变化"]);
      el.insertAdjacentHTML("afterbegin", `<p class="muted">共 ${res.total} 条读数，${res.changed} 条判定发生变化：</p>`);
    })
    .catch((e) => { el.innerHTML = `<div class="empty">${esc(describeError(e))}</div>`; });
});

/* ---------- 启动 ---------- */

checkHealth();
setInterval(checkHealth, 30000);
loadMaster();
