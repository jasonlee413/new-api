// ModelVerse Midjourney task plugin.
// Upstream protocol: https://astraflow.ucloud.cn/reference/modelverse-api-protocol/image/midjourney/midjourney/submit-midjourney-task
//
// Flow:
//   submit  POST {baseUrl}/v1/tasks/submit
//   poll    GET  {baseUrl}/v1/tasks/status?task_id={id}
//
// Models map 1:1 to the vendor actions:
//   midjourney-fast-imagine    -> text prompt (imagine)
//   midjourney-fast-upscale    -> upscale a previous grid image
//   midjourney-fast-variation  -> variation of a previous grid image
//   midjourney-fast-reroll     -> reroll a previous prompt
//
// Upscale / variation / reroll need the previous task's custom id, which only
// exists in the upstream buttons. The client passes it back in the request body
// (mj_task_id + mj_custom_id), and this plugin forwards it verbatim.
export const meta = {
  apiVersion: 1,
  key: "modelverse-mj",
  name: "ModelVerse Midjourney",
  icon: "text",
  description: {
    en: "ModelVerse Midjourney image generation (imagine, upscale, variation, reroll)",
    zh: "ModelVerse Midjourney 图像生成（文生图、放大、变体、重做）",
  },
  version: "1.2.0",
  author: { name: "QuantumNous" },
  models: [
    "midjourney-fast-imagine",
    "midjourney-fast-upscale",
    "midjourney-fast-variation",
    "midjourney-fast-reroll",
  ],
  fetchMode: "per_task",
  upstreams: ["vendor", "new_api"],
  allowedHosts: ["api.modelverse.cn"],
  usageSchema: {
    // Per-call generation price; configure the ratio for this field.
    images: {
      type: "number",
      unit: "count",
      description: { en: "Per-call generation unit price", zh: "按次生成单价" },
    },
  },
  usageExamples: [{ label: "imagine", facts: { images: 1 } }],
  // 只有 imagine 走 OpenAI 图片接口；放大/变体/重做仍走 /v1/tasks
  protocols: [{ name: "openai_image", models: ["midjourney-fast-imagine"] }],
  // 原生路由：查询把图片地址和按钮平铺到顶层；二次操作走 actions，由宿主解析原任务
  routes: [
    { method: "GET", path: "/modelverse-mj/v1/tasks/:task_id", type: "query", render: "renderTask" },
    { method: "POST", path: "/modelverse-mj/v1/tasks/actions", type: "submit", decode: "decodeAction", render: "renderSubmit" },
  ],
};

const IMAGINE = "midjourney-fast-imagine";
const UPSCALE = "midjourney-fast-upscale";
const VARIATION = "midjourney-fast-variation";
const REROLL = "midjourney-fast-reroll";
const KNOWN_MODELS = [IMAGINE, UPSCALE, VARIATION, REROLL];

function trimmed(value) {
  return String(value || "").trim();
}

function pick(object, keys) {
  if (!object || typeof object !== "object" || Array.isArray(object)) return "";
  for (const key of keys) {
    const value = trimmed(object[key]);
    if (value) return value;
  }
  return "";
}

function bearer(ctx) {
  const key = trimmed(ctx.apiKey);
  if (key) return "Bearer " + key;
  const header = trimmed(ctx.authHeader);
  if (!header) return "";
  return header.indexOf("Bearer ") === 0 ? header : "Bearer " + header;
}

function resolveModel(model) {
  const name = trimmed(model);
  if (KNOWN_MODELS.indexOf(name) === -1) throw new Error("unsupported model: " + (name || "(empty)"));
  return name;
}

function actionFor(model) {
  if (model === IMAGINE) return "imagine";
  if (model === UPSCALE) return "upscale";
  if (model === VARIATION) return "variation";
  return "reroll";
}

function errorMessage(body, fallback) {
  if (body && typeof body === "object" && body.error && body.error.message) return trimmed(body.error.message);
  if (body && typeof body === "object" && body.message) return trimmed(body.message);
  return fallback || "";
}

function firstURL(data) {
  const urls = data && Array.isArray(data.urls) ? data.urls : [];
  return urls.length ? trimmed(urls[0]) : "";
}

// 从宿主传入的原任务里取出上游任务 ID 和按钮列表。宿主已把 data 反序列化
// 成对象，其内容就是该任务最后一次轮询拿到的上游响应（含 output.buttons）。
function originButtonSource(ctx) {
  const tasks = Array.isArray(ctx.originTasks) ? ctx.originTasks : [];
  for (const origin of tasks) {
    if (!origin || typeof origin.data !== "object" || origin.data === null) continue;
    const output = origin.data.output && typeof origin.data.output === "object" ? origin.data.output : origin.data;
    const buttons = Array.isArray(output.buttons) ? output.buttons : [];
    if (!buttons.length) continue;
    return { taskId: trimmed(origin.upstreamTaskId) || trimmed(output.task_id), buttons: buttons };
  }
  return null;
}

// 按 selector（U1 / V2 / reroll）在按钮里找 custom_id。
function buttonCustomId(buttons, selector) {
  const target = trimmed(selector).toLowerCase();
  for (const button of buttons) {
    const customId = trimmed(button.custom_id || button.customId);
    if (!customId) continue;
    const label = trimmed(button.label);
    if (target && label && label.toLowerCase() === target) return customId;
    // 重做按钮没有 label，只能靠 custom_id 里的 reroll 识别
    if (target && !label && customId.toLowerCase().indexOf(target) !== -1) return customId;
  }
  if (!target && buttons.length) return trimmed(buttons[0].custom_id || buttons[0].customId);
  return "";
}

// 客户端可以传 selector（U1）、button、label 或 index（配合动作推导出 U1/V1）。
function actionSelector(req, action) {
  const selector = trimmed(req.selector || req.button || req.label);
  if (selector) return selector;
  const index = req.index;
  if (index !== undefined && index !== null && index !== "") {
    const number = Number(index);
    if (Number.isInteger(number) && number >= 1 && number <= 4) {
      if (action === "upscale") return "U" + number;
      if (action === "variation") return "V" + number;
    }
  }
  if (action === "reroll") return "reroll";
  return "";
}

export function buildSubmitRequest(ctx) {
  const req = ctx.requestBody || {};
  const model = resolveModel(pick(req, ["model"]) || trimmed(ctx.upstreamModel) || trimmed(ctx.model));
  const action = actionFor(model);
  const headers = {
    "Content-Type": "application/json",
    Accept: "application/json",
    Authorization: bearer(ctx),
  };
  let body;
  if (action === "imagine") {
    const prompt = trimmed(pick(req, ["prompt"])) || trimmed(pick(req.input, ["prompt"]));
    if (!prompt) throw new Error("prompt is required");
    body = { model: model, input: { prompt: prompt } };
  } else {
    const source = originButtonSource(ctx);
    let mjTaskId = pick(req, ["mj_task_id", "task_id", "taskId"]);
    let mjCustomId = pick(req, ["mj_custom_id", "custom_id", "customId"]);
    // 客户端只传 originTaskIds + selector/index 时，自动从原任务的 buttons 里解析
    if (!mjTaskId && source) mjTaskId = source.taskId;
    if (!mjCustomId && source) mjCustomId = buttonCustomId(source.buttons, actionSelector(req, action));
    if (!mjTaskId) throw new Error("mj_task_id is required for " + action + " (or pass originTaskIds)");
    if (!mjCustomId) throw new Error("mj_custom_id is required for " + action + " (or pass originTaskIds with selector/index)");
    body = { model: model, input: {}, parameters: { mj_task_id: mjTaskId, mj_custom_id: mjCustomId } };
  }
  return {
    url: ctx.baseUrl + "/v1/tasks/submit",
    method: "POST",
    headers: headers,
    body: body,
    action: action,
  };
}

export function parseSubmitResponse(ctx, resp) {
  const body = resp && resp.body && typeof resp.body === "object" ? resp.body : {};
  if (resp && resp.statusCode && resp.statusCode >= 400) {
    throw new Error(errorMessage(body, "submit failed with status " + resp.statusCode));
  }
  const output = body.output && typeof body.output === "object" ? body.output : {};
  const taskId = trimmed(output.task_id);
  if (!taskId) throw new Error(errorMessage(body, "missing task_id in submit response"));
  return { taskId: taskId, taskData: body, state: { model: trimmed(body.model) } };
}

export function buildQueryRequest(ctx) {
  return {
    url: ctx.baseUrl + "/v1/tasks/status?task_id=" + encodeURIComponent(ctx.taskId),
    method: "GET",
    headers: { Accept: "application/json", Authorization: bearer(ctx) },
  };
}

export function parseTaskResult(ctx, body, httpResp) {
  const data = body && body.output && typeof body.output === "object" ? body.output : body || {};
  const raw = trimmed(data.task_status || data.status);
  const taskId = trimmed(data.task_id || ctx.taskId || "");
  const buttons = Array.isArray(data.buttons) ? data.buttons : [];
  const state = { buttons: buttons };
  const failureReason = trimmed(data.error_message || data.fail_reason || errorMessage(body, ""));
  let status;
  let progress = "0%";
  let reason = "";
  let url = "";
  switch (raw.toLowerCase()) {
    case "pending":
    case "queued":
      status = "QUEUED";
      break;
    case "running":
    case "in_progress":
    case "processing":
      status = "IN_PROGRESS";
      progress = "50%";
      break;
    case "success":
    case "succeed":
    case "completed":
      status = "SUCCESS";
      progress = "100%";
      url = firstURL(data);
      break;
    case "failure":
    case "failed":
      status = "FAILURE";
      progress = "100%";
      reason = failureReason || "task failed";
      break;
    default:
      return { taskId: taskId, status: "UNKNOWN", reason: "unknown task_status: " + (raw || "(empty)"), state: state };
  }
  return { taskId: taskId, status: status, progress: progress, reason: reason, url: url, state: state };
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  return { images: 1 };
}

function extractImageURL(data) {
  if (typeof data === "string") {
    try {
      data = JSON.parse(data);
    } catch (e) {
      return "";
    }
  }
  const output = data && data.output && typeof data.output === "object" ? data.output : data || {};
  return firstURL(output);
}

export function listArtifacts(task) {
  if (!task || task.status !== "SUCCESS") return [];
  return extractImageURL(task.data) ? [{ key: "image", type: "image" }] : [];
}

export function buildContentRequest(ctx) {
  const url = extractImageURL(ctx.data);
  if (!url) throw new Error("image url not available");
  return { url: url, method: "GET", credentialless: true };
}

// ---------------------------------------------------------------------------
// OpenAI Images API (/v1/images/generations) — imagine only.
// ---------------------------------------------------------------------------

function gcd(a, b) {
  return b ? gcd(b, a % b) : a;
}

function aspectFromSize(size, prompt) {
  const text = trimmed(size);
  if (!text) return "";
  const match = /^(\d+)\s*[xX*]\s*(\d+)$/.exec(text);
  if (!match) return "";
  const width = parseInt(match[1], 10);
  const height = parseInt(match[2], 10);
  if (!width || !height) return "";
  if (prompt && prompt.indexOf("--ar") !== -1) return "";
  const divisor = gcd(width, height);
  return " --ar " + width / divisor + ":" + height / divisor;
}

function openaiImageBody(ctx) {
  if (ctx.body && ctx.body.kind === "json") return ctx.body.value || {};
  if (ctx.body && ctx.body.kind === "multipart") {
    const fields = ctx.body.fields || {};
    const req = {};
    for (const name of Object.keys(fields)) {
      const values = fields[name] || [];
      if (values.length > 1) throw new Error(name + " must be provided once");
      req[name] = values[0];
    }
    return req;
  }
  return {};
}

export const protocols = {
  openai_image: {
    decodeRequest: function (ctx) {
      const model = trimmed(ctx.model);
      if (model !== IMAGINE) {
        throw new Error("only " + IMAGINE + " is supported via the images API; use /v1/tasks for other actions");
      }
      if (ctx.operation === "edit") throw new Error("image edits are not supported");
      const req = openaiImageBody(ctx);
      const prompt = trimmed(req.prompt);
      if (!prompt) throw new Error("prompt is required");
      if (req.n !== undefined && req.n !== null && Number(req.n) !== 1) throw new Error("n must be 1");
      if (req.response_format !== undefined && req.response_format !== "url") throw new Error("response_format must be url");
      const finalPrompt = prompt + aspectFromSize(req.size, prompt);
      return { kind: "submit", model: IMAGINE, requestBody: { model: IMAGINE, prompt: finalPrompt } };
    },
    render: function (ctx, task) {
      const url = extractImageURL(task && task.data);
      return { created: (task && task.created_at) || 0, data: url ? [{ url: url }] : [] };
    },
  },
};

// ---------------------------------------------------------------------------
// 原生查询路由 GET /modelverse-mj/v1/tasks/{task_id}
// 通用查询接口只返回扁平状态，这里把图片地址和按钮平铺到顶层。
// ---------------------------------------------------------------------------

// 动作名到模型的映射，客户端可以用 action 代替 model。
function modelForAction(action) {
  let name = trimmed(action).toLowerCase();
  if (name === "upsample") name = "upscale";
  if (name === "vary") name = "variation";
  if (name === "upscale" || name === "u") return UPSCALE;
  if (name === "variation" || name === "v") return VARIATION;
  if (name === "reroll" || name === "r") return REROLL;
  return "";
}

export const native = {
  renderTask: function (ctx, task) {
    const data = task && task.data && typeof task.data === "object" ? task.data : {};
    const output = data.output && typeof data.output === "object" ? data.output : {};
    return {
      task_id: (task && task.task_id) || "",
      status: (task && task.status) || "",
      progress: (task && task.progress) || "",
      fail_reason: (task && task.fail_reason) || "",
      created_at: (task && task.created_at) || 0,
      finished_at: (task && task.finished_at) || 0,
      upstream_task_id: trimmed(output.task_id),
      upstream_status: trimmed(output.task_status),
      url: extractImageURL(data),
      buttons: Array.isArray(output.buttons) ? output.buttons : [],
    };
  },

  // 二次操作入口：客户端只给原任务 ID 加一个选择器（U1 / V2 / reroll）。
  // 宿主解析 originTaskIds 后把原任务的 buttons 放进 ctx.originTasks，
  // buildSubmitRequest 就能自动挑出 custom_id。
  decodeAction: function (ctx) {
    const req = ctx.body && ctx.body.kind === "json" ? ctx.body.value || {} : {};
    let model = trimmed(req.model);
    if (!model) model = modelForAction(req.action);
    if (!model) throw new Error("model or action is required (upscale / variation / reroll)");
    resolveModel(model);
    const originTaskId = trimmed(req.origin_task_id || req.originTaskId || req.task_id);
    if (!originTaskId) throw new Error("origin_task_id is required");
    const body = { model: model };
    if (req.selector !== undefined) body.selector = req.selector;
    if (req.index !== undefined) body.index = req.index;
    if (req.label !== undefined) body.label = req.label;
    return {
      kind: "submit",
      model: model,
      action: actionFor(model),
      originTaskIds: [originTaskId],
      requestBody: body,
    };
  },

  renderSubmit: function (ctx, task) {
    return {
      task_id: (task && task.task_id) || "",
      status: (task && task.status) || "",
      progress: (task && task.progress) || "",
    };
  },
};
