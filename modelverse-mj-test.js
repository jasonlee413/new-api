// ModelVerse Midjourney 插件联调测试脚本
//
// 用法:
//   NEW_API_BASE=http://localhost:3000 NEW_API_KEY=sk-xxx node modelverse-mj-test.js
//
// 环境变量:
//   NEW_API_BASE      new-api 地址（默认 http://localhost:3000）
//   NEW_API_KEY       客户令牌（必填）
//   PROMPT            自定义提示词（可选）
//   RUN_OPENAI=1      启用 OpenAI 图片接口测试（默认跳过）
//   TIMEOUT_MS        轮询超时毫秒（默认 600000，即 10 分钟）
//   POLL_INTERVAL_MS  轮询间隔毫秒（默认 5000，即 5 秒）
//   SELECTOR          二次操作按钮（默认 U1，可选 U1~U4 / V1~V4 / reroll）
//   ACTION            二次操作类型（默认按 SELECTOR 推导：U→upscale，V→variation）
//   ORIGIN_TASK_ID    指定原任务的公开 task_id（仅配合 SKIP_IMAGINE=1 复用旧任务）
//   SKIP_IMAGINE=1    跳过文生图（此时步骤 5 用 ORIGIN_TASK_ID 作为原任务）
//
// 需要 Node 18 及以上（使用内置 fetch）。

const BASE_URL = (process.env.NEW_API_BASE || "http://localhost:3000").replace(/\/+$/, "");
const API_KEY = process.env.NEW_API_KEY || "";
const PLUGIN_KEY = "modelverse-mj";
const IMAGINE_MODEL = "midjourney-fast-imagine";
const UPSCALE_MODEL = "midjourney-fast-upscale";
const VARIATION_MODEL = "midjourney-fast-variation";
const REROLL_MODEL = "midjourney-fast-reroll";
const PROMPT = process.env.PROMPT || "a cute deer sitting on a cloud --v 8";
const POLL_INTERVAL_MS = Number(process.env.POLL_INTERVAL_MS || 5000);
const TIMEOUT_MS = Number(process.env.TIMEOUT_MS || 600000);

const TERMINAL = ["SUCCESS", "FAILURE"];

function authHeaders() {
  return {
    Authorization: "Bearer " + API_KEY,
    "Content-Type": "application/json",
  };
}

function step(title) {
  console.log("\n=== " + title + " ===");
}

function log(message) {
  console.log(message);
}

function fail(message) {
  console.log("[FAIL] " + message);
}

function ok(message) {
  console.log("[OK] " + message);
}

function mark(value) {
  return value === null ? "跳过" : value ? "通过" : "失败";
}

async function request(method, url, body) {
  const options = { method: method, headers: authHeaders() };
  if (body !== undefined) options.body = JSON.stringify(body);
  const started = Date.now();
  const response = await fetch(url, options);
  const elapsed = Date.now() - started;
  const text = await response.text();
  let parsed = text;
  try {
    parsed = JSON.parse(text);
  } catch (e) {
    // 非 JSON（例如图片二进制或纯文本错误），保持原始文本
  }
  return { status: response.status, contentType: response.headers.get("content-type") || "", body: parsed, elapsed: elapsed };
}

async function submitTask(model, body, url) {
  const target = url || BASE_URL + "/v1/tasks/" + PLUGIN_KEY;
  log(method_line("POST", target));
  log("body: " + JSON.stringify(body));
  const response = await request("POST", target, body);
  if (response.status !== 200) {
    fail("提交失败 HTTP " + response.status + ": " + JSON.stringify(response.body));
    return null;
  }
  const taskId = response.body && (response.body.task_id || response.body.id);
  if (!taskId) {
    fail("提交响应里没有 task_id: " + JSON.stringify(response.body));
    return null;
  }
  ok("model=" + model + " task_id=" + taskId + " status=" + (response.body.status || ""));
  return taskId;
}

function method_line(method, url) {
  return method + " " + url;
}

async function pollTask(taskId) {
  const url = BASE_URL + "/v1/tasks/" + encodeURIComponent(taskId);
  const started = Date.now();
  let lastStatus = "";
  while (true) {
    const response = await request("GET", url);
    if (response.status !== 200) {
      fail("查询失败 HTTP " + response.status + ": " + JSON.stringify(response.body));
      return null;
    }
    const data = response.body || {};
    const status = String(data.status || "");
    const progress = String(data.progress || "");
    if (status !== lastStatus || TERMINAL.indexOf(status) !== -1) {
      log("[" + Math.round((Date.now() - started) / 1000) + "s] status=" + status + " progress=" + progress);
      lastStatus = status;
    }
    if (TERMINAL.indexOf(status) !== -1) {
      const elapsed = Math.round((Date.now() - started) / 1000);
      if (status === "FAILURE") {
        fail("任务失败（" + elapsed + "s），原因: " + String(data.fail_reason || "(无)"));
      } else {
        ok("任务完成（耗时 " + elapsed + "s）status=" + status);
      }
      return data;
    }
    if (Date.now() - started > TIMEOUT_MS) {
      fail("轮询超时（" + TIMEOUT_MS / 1000 + "s），最后状态: " + status);
      return null;
    }
    await new Promise(function (resolve) {
      setTimeout(resolve, POLL_INTERVAL_MS);
    });
  }
}

async function listArtifacts(taskId) {
  const url = BASE_URL + "/v1/tasks/" + encodeURIComponent(taskId) + "/artifacts";
  log(method_line("GET", url));
  const response = await request("GET", url);
  if (response.status !== 200) {
    fail("获取产物列表失败 HTTP " + response.status + ": " + JSON.stringify(response.body));
    return [];
  }
  const items = (response.body && response.body.artifacts) || [];
  if (!items.length) {
    fail("产物列表为空: " + JSON.stringify(response.body));
    return [];
  }
  for (const item of items) {
    ok("artifact: key=" + item.key + " type=" + item.type + " content_url=" + item.content_url);
  }
  return items;
}

// 原生查询路由，返回平铺后的任务视图。
async function fetchTaskView(taskId) {
  const url = BASE_URL + "/modelverse-mj/v1/tasks/" + encodeURIComponent(taskId);
  log(method_line("GET", url));
  const response = await request("GET", url);
  if (response.status !== 200) {
    fail("原生路由查询失败 HTTP " + response.status + ": " + JSON.stringify(response.body));
    return null;
  }
  return response.body || {};
}

// 按 selector 在按钮里挑 custom_id，逻辑与插件一致。
function pickCustomId(buttons, selector) {
  const target = String(selector || "").trim().toLowerCase();
  for (const button of buttons) {
    const customId = String(button.custom_id || button.customId || "").trim();
    if (!customId) continue;
    const label = String(button.label || "").trim();
    if (target && label && label.toLowerCase() === target) return customId;
    if (target && !label && customId.toLowerCase().indexOf(target) !== -1) return customId;
  }
  return "";
}

// 从原任务里解析出上游任务 ID 和按钮 custom_id，用于打印核验。
async function fetchOriginInfo(taskId, selector) {
  const data = await fetchTaskView(taskId);
  if (!data) return { taskId: "", customId: "" };
  return {
    taskId: String(data.upstream_task_id || "").trim(),
    customId: pickCustomId(Array.isArray(data.buttons) ? data.buttons : [], selector),
  };
}

// 走原生查询路由拿平铺出来的远程图片地址，不下载到本地。
async function fetchRemoteURL(taskId, label) {
  const data = await fetchTaskView(taskId);
  if (!data) return "";
  const remote = String(data.url || "").trim();
  if (!remote) {
    fail("返回里没有 url（任务可能未完成）");
    return "";
  }
  ok((label || "image") + " 远程地址: " + remote);
  return remote;
}

async function testOpenAIImage() {
  step("4. OpenAI 图片接口 /v1/images/generations");
  const url = BASE_URL + "/v1/images/generations";
  const body = { model: IMAGINE_MODEL, prompt: PROMPT, size: "1024x1024" };
  log(method_line("POST", url));
  log("body: " + JSON.stringify(body));
  const started = Date.now();
  const response = await request("POST", url, body);
  if (response.status !== 200) {
    fail("OpenAI 图片接口失败 HTTP " + response.status + ": " + JSON.stringify(response.body));
    return false;
  }
  const images = (response.body && response.body.data) || [];
  if (!images.length || !images[0].url) {
    fail("返回里没有图片地址: " + JSON.stringify(response.body));
    return false;
  }
  ok("出图成功（耗时 " + Math.round((Date.now() - started) / 1000) + "s）url=" + images[0].url);
  return true;
}

// 按按钮名推导动作类型：U1~U4 是放大，V1~V4 是变体，reroll 是重做。
function actionFromSelector(selector) {
  const text = String(selector || "").trim().toLowerCase();
  if (text.indexOf("v") === 0) return "variation";
  if (text === "reroll") return "reroll";
  return "upscale";
}

function modelNameForAction(action) {
  const name = String(action || "").toLowerCase();
  if (name === "variation" || name === "v") return VARIATION_MODEL;
  if (name === "reroll" || name === "r") return REROLL_MODEL;
  return UPSCALE_MODEL;
}

async function testUpscale(options) {
  step("5. 二次操作测试");
  const selector = options.selector || "U1";
  const action = options.action || actionFromSelector(selector);
  const model = modelNameForAction(action);
  log("动作: " + action + " (" + model + ")  按钮: " + selector);
  let body;
  let targetUrl = "";
  if (options.mjTaskId && options.mjCustomId) {
    log("模式: 通用任务接口 + 手工传 mj_task_id / mj_custom_id");
    log("originTaskId: " + (options.originTaskId || "(未使用)"));
    log("mjTaskId:     " + options.mjTaskId);
    log("mjCustomId:   " + options.mjCustomId);
    body = { model: model, mj_task_id: options.mjTaskId, mj_custom_id: options.mjCustomId };
  } else if (options.originTaskId) {
    log("模式: 原生路由 actions（插件自动解析 custom_id）");
    const info = await fetchOriginInfo(options.originTaskId, selector);
    log("originTaskId: " + options.originTaskId);
    log("mjTaskId:     " + (info.taskId || "(未取到)"));
    log("mjCustomId:   " + (info.customId || "(未取到)"));
    body = { action: action, origin_task_id: options.originTaskId, selector: selector };
    targetUrl = BASE_URL + "/modelverse-mj/v1/tasks/actions";
  } else {
    fail("放大测试缺少参数");
    return false;
  }
  const taskId = await submitTask(model, body, targetUrl);
  if (!taskId) return false;
  const result = await pollTask(taskId);
  if (!result || result.status !== "SUCCESS") return false;
  const items = await listArtifacts(taskId);
  if (!items.length) return false;
  const remote = await fetchRemoteURL(taskId, options.selector || options.action || "upscale");
  return Boolean(remote);
}

async function testNativeQuery(taskId) {
  const url = BASE_URL + "/modelverse-mj/v1/tasks/" + encodeURIComponent(taskId);
  log(method_line("GET", url));
  const response = await request("GET", url);
  if (response.status !== 200) {
    fail("原生路由查询失败 HTTP " + response.status + ": " + JSON.stringify(response.body));
    return false;
  }
  const data = response.body || {};
  if (data.task_id) {
    ok("task_id=" + data.task_id + " status=" + (data.status || "") + " progress=" + (data.progress || ""));
  }
  if (data.url) {
    ok("url=" + data.url);
  } else {
    fail("返回里没有 url（任务可能未完成）");
  }
  const buttons = Array.isArray(data.buttons) ? data.buttons : [];
  ok("buttons 数量: " + buttons.length);
  if (buttons.length) log("  示例按钮: " + JSON.stringify(buttons[0]));
  return Boolean(data.url);
}

async function main() {
  console.log("ModelVerse Midjourney 联调测试");
  console.log("地址: " + BASE_URL);
  console.log("提示词: " + PROMPT);

  if (!API_KEY) {
    fail("请设置环境变量 NEW_API_KEY（客户令牌）");
    process.exit(1);
  }
  if (typeof fetch === "undefined") {
    fail("当前 Node 版本不支持 fetch，请使用 Node 18 及以上");
    process.exit(1);
  }

  const results = {};
  const presetTaskId = process.env.ORIGIN_TASK_ID || "";
  let taskId = "";

  if (process.env.SKIP_IMAGINE === "1" && presetTaskId) {
    step("1. 提交文生图任务");
    log("[跳过] SKIP_IMAGINE=1，复用已有任务 " + presetTaskId);
    taskId = presetTaskId;
    results.submit = null;
    results.poll = null;
    results.artifacts = null;
    results.remoteUrl = null;
  } else {
    step("1. 提交文生图任务");
    taskId = await submitTask(IMAGINE_MODEL, { model: IMAGINE_MODEL, prompt: PROMPT });
    if (!taskId) {
      console.log("\n测试中止：提交失败");
      process.exit(1);
    }
    results.submit = true;

    step("2. 轮询任务状态");
    const finished = await pollTask(taskId);
    results.poll = Boolean(finished && finished.status === "SUCCESS");

    if (results.poll) {
      step("3. 获取生成图");
      const items = await listArtifacts(taskId);
      results.artifacts = items.length > 0;
      results.remoteUrl = await fetchRemoteURL(taskId, "imagine");
    } else {
      results.artifacts = false;
      results.remoteUrl = false;
    }
  }

  if (process.env.RUN_OPENAI === "1") {
    results.openai = await testOpenAIImage();
  } else {
    step("4. OpenAI 图片接口");
    log("[跳过] 默认跳过，需要测试请设置 RUN_OPENAI=1");
    results.openai = null;
  }

  const mjTaskId = process.env.MJ_TASK_ID || "";
  const mjCustomId = process.env.MJ_CUSTOM_ID || "";
  const originForUpscale = taskId;
  if (mjTaskId && mjCustomId) {
    results.upscale = await testUpscale({ mjTaskId: mjTaskId, mjCustomId: mjCustomId });
  } else if (originForUpscale) {
    results.upscale = await testUpscale({
      originTaskId: originForUpscale,
      action: process.env.ACTION || "",
      selector: process.env.SELECTOR || "U1",
    });
  } else {
    step("5. 放大测试");
    log("[跳过] 没有可作为原任务的任务 ID");
    results.upscale = null;
  }

  if (taskId) {
    step("6. 原生路由查询（平铺 url 与 buttons）");
    results.native = await testNativeQuery(taskId);
  } else {
    results.native = false;
  }

  console.log("\n=== 测试汇总 ===");
  console.log("提交任务:    " + mark(results.submit));
  console.log("轮询完成:    " + mark(results.poll));
  console.log("产物列表:    " + mark(results.artifacts));
  console.log("远程地址:    " + mark(results.remoteUrl));
  console.log("OpenAI接口:  " + mark(results.openai));
  console.log("放大测试:    " + mark(results.upscale));
  console.log("原生路由:    " + (results.native ? "通过" : "失败"));
}

main().catch(function (error) {
  console.error("脚本异常: " + (error && error.message ? error.message : String(error)));
  process.exit(1);
});
