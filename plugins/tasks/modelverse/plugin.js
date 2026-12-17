const KLING = "kling-v4-flash";
const KLING_V4 = "kling-v4";
const KLING_V4_MAX_DURATION = 30;
const KLING_V4_MAX_VIDEOS = 5;
const KLING_V4_RESOLUTIONS = ["720p", "1080p"];
const TRIPO = "tripo-h3.1";
const TRIPO_MODES = ["text-to-model", "image-to-model", "multiview-to-model"];
const SEEDANCE_PIXELS = { "480p": 864 * 496, "720p": 1280 * 720, "1080p": 1920 * 1088, "4k": 3840 * 2160 };
const SEEDANCE_RESOLUTIONS = Object.keys(SEEDANCE_PIXELS);
const SEEDANCE_SHORT_RESOLUTIONS = ["480p", "720p"];
const SEEDANCE_MODELS = {
  "doubao-seedance-2-0-260128": { resolutions: SEEDANCE_RESOLUTIONS, maxDuration: 15, rawKey: true },
  "doubao-seedance-2-0-mini-260615": { resolutions: SEEDANCE_SHORT_RESOLUTIONS, maxDuration: 15, rawKey: true },
  "doubao-seedance-2-5-260628": { resolutions: SEEDANCE_RESOLUTIONS, maxDuration: 30 },
  // Flash uses the Seedance 2.5 task shape; limits are from Volcengine Ark, not a ModelVerse availability check.
  "doubao-seedance-2-5-flash-261115": { resolutions: SEEDANCE_SHORT_RESOLUTIONS, maxDuration: 30 },
};
const MIDJOURNEY = "midjourney-fast-imagine";
const HAPPYWAN_MODELS = ["happywan", "happywan-prime"];
const HAPPYWAN_MAX_DURATION = 45;
const HAPPYWAN_RESOLUTIONS = ["480p", "720p", "1080p"];
const HAPPYWAN_MEDIA_LIMITS = { first_frame: 1, last_frame: 1, reference_image: 50, reference_video: 10, reference_audio: 10 };
const MODELS = [KLING, KLING_V4, ...Object.keys(SEEDANCE_MODELS), TRIPO, MIDJOURNEY, ...HAPPYWAN_MODELS];
const VIDEO_INPUT = {
  enum: ["none", "video"],
  enumLabels: { none: { en: "No reference video", zh: "无参考视频" }, video: { en: "With reference video", zh: "有参考视频" } },
  description: { en: "Reference video input", zh: "参考视频输入" },
};
const VIDEO_USAGE = {
  seconds: { type: "number", unit: "second", description: { en: "Video generation unit price", zh: "视频生成单价" } },
};
const TRIPO_USAGE = {
  models: { type: "number", unit: "count", description: { en: "3D model generation unit price", zh: "3D 模型生成单价" } },
  mode: { enum: TRIPO_MODES, description: { en: "3D generation mode", zh: "3D 生成模式" } },
  model3d_image_count: { type: "number", unit: "count", description: { en: "Image-based 3D generation unit price", zh: "图片生成 3D 模型单价" } },
  model3d_texture_count: { type: "number", unit: "count", description: { en: "3D texture generation unit price", zh: "3D 纹理生成单价" } },
  model3d_texture_detailed_count: { type: "number", unit: "count", description: { en: "Detailed 3D texture generation unit price", zh: "精细 3D 纹理生成单价" } },
  quad: { type: "boolean", description: { en: "Whether quad mesh is generated", zh: "是否生成四边面网格" } },
};

function videoProfile(resolutions) {
  return {
    ...VIDEO_USAGE,
    output_resolution: { enum: resolutions, description: { en: "Output video resolution", zh: "输出视频分辨率" } },
    video_input: VIDEO_INPUT,
  };
}

function seedanceProfile(model, { resolutions }) {
  return {
    models: [model],
    schema: {
      ...videoProfile(resolutions),
      tokens: { type: "number", unit: "token", description: { en: "Video generation token unit price", zh: "视频生成 Token 单价" } },
    },
    examples: [{ label: "720p · 5s", facts: { seconds: 5, tokens: 108900, output_resolution: "720p", video_input: "none" } }],
  };
}

export const meta = {
  apiVersion: 1,
  key: "modelverse",
  name: "UCloud ModelVerse",
  icon: "text:MV",
  version: "1.1.0",
  author: { name: "QuantumNous" },
  description: { en: "Asynchronous video, image and 3D generation via UCloud ModelVerse", zh: "通过 UCloud ModelVerse 异步生成视频、图片与 3D 模型" },
  models: MODELS,
  baseUrl: "https://api.modelverse.cn",
  fetchMode: "per_task",
  requiredCapabilities: ["duration-auto@1"],
  usageSchema: VIDEO_USAGE,
  usageProfiles: [
    ...Object.entries(SEEDANCE_MODELS).map(([model, config]) => seedanceProfile(model, config)),
    { models: [KLING_V4], schema: videoProfile(KLING_V4_RESOLUTIONS) },
    { models: HAPPYWAN_MODELS, schema: {
      ...videoProfile(HAPPYWAN_RESOLUTIONS),
      input_seconds: { type: "number", unit: "second", description: { en: "Input video unit price", zh: "输入视频单价" } },
      output_seconds: { type: "number", unit: "second", description: { en: "Output video unit price", zh: "输出视频单价" } },
    } },
    { models: [TRIPO], schema: TRIPO_USAGE },
    { models: [MIDJOURNEY], schema: {
      images: { type: "number", unit: "count", description: { en: "Image generation unit price", zh: "图片生成单价" } },
    } },
  ],
};

function object(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function text(value) {
  return typeof value === "string" ? value.trim() : "";
}

function authorization(ctx) {
  const key = text(ctx.apiKey || ctx.authHeader);
  if (SEEDANCE_MODELS[ctx.upstreamModel || ctx.model]?.rawKey || /^Bearer /i.test(key)) return key;
  return "Bearer " + key;
}

function validateVideoParameters(params, minDuration, maxDuration, resolutions, autoDuration = false) {
  const { duration, resolution } = params;
  if (duration !== undefined && !(autoDuration && (duration === 0 || duration === -1)) &&
      (!Number.isInteger(duration) || duration < minDuration || duration > maxDuration)) {
    throw new Error(`parameters.duration must be an integer from ${minDuration} to ${maxDuration}${autoDuration ? ", 0 or -1" : ""}`);
  }
  if (resolution !== undefined && !resolutions.includes(text(resolution).toLowerCase())) {
    throw new Error("Unsupported parameters.resolution");
  }
}

function klingVideoCount(input, contents = []) {
  const listedVideos = contents.filter((item) => item?.type === "base_video" || item?.type === "feature_video").length;
  // The legacy video_url is an alternative to listing the same base video in contents.
  return Math.max(listedVideos, text(input.video_url) ? 1 : 0);
}

export function buildSubmitRequest(ctx) {
  const model = ctx.upstreamModel || ctx.model;
  const request = ctx.requestBody;
  if (!MODELS.includes(model)) throw new Error("Unsupported ModelVerse model");
  if (!object(request) || !object(request.input)) throw new Error("input must be an object");
  if (request.parameters !== undefined && !object(request.parameters)) throw new Error("parameters must be an object");
  const { input, parameters } = request;
  const params = parameters || {};
  let action = "video";
  if (model === TRIPO) {
    if (!TRIPO_MODES.includes(params.type)) throw new Error("parameters.type must be text-to-model, image-to-model, or multiview-to-model");
    if (params.type === "text-to-model" && !text(input.prompt)) throw new Error("input.prompt is required");
    if (params.type === "image-to-model" && !text(input.img_url)) throw new Error("input.img_url is required");
    if (params.type === "multiview-to-model") {
      const views = input.views;
      if (!(Array.isArray(views) || object(views)) || !Object.keys(views).length) throw new Error("input.views is required");
    }
    for (const field of ["texture", "pbr", "quad"]) {
      if (params[field] !== undefined && typeof params[field] !== "boolean") throw new Error("parameters." + field + " must be a boolean");
    }
    action = params.type;
  } else if (model === MIDJOURNEY) {
    if (!text(input.prompt)) throw new Error("input.prompt is required for Midjourney imagine");
    if (Object.keys(params).length) throw new Error("Midjourney imagine accepts no parameters");
    action = "imagine";
  } else if (SEEDANCE_MODELS[model]) {
    const { maxDuration, resolutions } = SEEDANCE_MODELS[model];
    validateVideoParameters(params, 4, maxDuration, resolutions);
    if (!Array.isArray(input.content) || !input.content.length) throw new Error("input.content must be a non-empty array");
  } else if (model === KLING_V4) {
    validateVideoParameters(params, 3, KLING_V4_MAX_DURATION, KLING_V4_RESOLUTIONS);
    if (params.contents !== undefined && !Array.isArray(params.contents)) throw new Error("parameters.contents must be an array");
    if (klingVideoCount(input, params.contents) > KLING_V4_MAX_VIDEOS) throw new Error("Kling v4 accepts at most 5 input videos");
  } else if (HAPPYWAN_MODELS.includes(model)) {
    action = "happywan-video";
    validateVideoParameters(params, 2, HAPPYWAN_MAX_DURATION, HAPPYWAN_RESOLUTIONS, true);
    const media = input.media === undefined ? [] : input.media;
    if (!Array.isArray(media) || media.length > 70) throw new Error("input.media must be an array of at most 70 items");
    if (!text(input.prompt) && !media.length) throw new Error("input.prompt or input.media is required");
    const counts = Object.create(null);
    for (const item of media) {
      const type = item?.type;
      if (typeof type !== "string" || !Object.hasOwn(HAPPYWAN_MEDIA_LIMITS, type) || !mediaURL(item.url)) {
        throw new Error("HappyWan media requires a supported type and an HTTP(S) URL");
      }
      counts[type] = (counts[type] || 0) + 1;
      if (counts[type] > HAPPYWAN_MEDIA_LIMITS[type]) throw new Error("Too many HappyWan media items of type " + type);
    }
    const frames = counts.first_frame || counts.last_frame;
    const references = counts.reference_image || counts.reference_video || counts.reference_audio;
    if (frames && references) throw new Error("HappyWan keyframes cannot be combined with reference media");
    const mode = params.reference_task_type;
    if (mode !== undefined && !["auto", "reference", "edit", "extend"].includes(mode)) throw new Error("Unsupported parameters.reference_task_type");
    if (mode === "edit" || mode === "extend") {
      if (!counts.reference_video || (params.ratio !== undefined && params.ratio !== "adaptive")) {
        throw new Error("HappyWan editing and extension require a reference video and adaptive ratio");
      }
      if (mode === "edit" && params.duration > 0) throw new Error("HappyWan editing requires automatic duration");
      if (mode === "extend" && media.length !== counts.reference_video) throw new Error("HappyWan extension accepts only reference videos");
    }
  } else if (params.duration !== undefined && (!Number.isInteger(params.duration) || params.duration < 1)) {
    throw new Error("parameters.duration must be a positive integer");
  }
  const body = { model, input };
  if (parameters !== undefined) body.parameters = parameters;
  return {
    url: ctx.baseUrl + "/v1/tasks/submit",
    method: "POST",
    headers: { Authorization: authorization(ctx), Accept: "application/json", "Content-Type": "application/json" },
    body,
    action,
  };
}

export function parseSubmitResponse(ctx, response) {
  const body = response.body;
  const taskId = text(body?.output?.task_id);
  if (!taskId) throw new Error(text(body?.error?.message) || text(body?.message) || "ModelVerse submission did not return a task ID");
  return { taskId, taskData: body };
}

export function buildQueryRequest(ctx) {
  return {
    url: ctx.baseUrl + "/v1/tasks/status?task_id=" + encodeURIComponent(ctx.taskId),
    method: "GET",
    headers: { Authorization: authorization(ctx), Accept: "application/json" },
  };
}

function mediaURL(value) {
  const url = text(value);
  return /^https?:\/\/[^/?#\s]+/i.test(url) ? url : "";
}

function resultURLs(output) {
  return Array.isArray(output?.urls) ? output.urls.map(mediaURL).filter(Boolean) : [];
}

export function parseTaskResult(ctx, body, response) {
  if (response?.status >= 400) return { status: "UNKNOWN", reason: "ModelVerse task query failed" };
  const output = body?.output;
  const taskId = text(output?.task_id);
  if (taskId && taskId !== ctx.taskId) return { status: "UNKNOWN", reason: "ModelVerse returned a different task ID" };
  const status = text(output?.task_status).toLowerCase();
  switch (status) {
    case "pending":
    case "queued":
      return { status: "QUEUED", progress: "0%" };
    case "running": {
      const progress = output.data?.progress;
      return { status: "IN_PROGRESS", progress: Number.isInteger(progress) && progress >= 0 && progress < 100 ? progress + "%" : "0%" };
    }
    case "success": {
      const model = ctx.upstreamModel || ctx.model;
      const hasResult = model === MIDJOURNEY || HAPPYWAN_MODELS.includes(model)
        ? Array.isArray(output.urls) && mediaURL(output.urls[0])
        : resultURLs(output).length > 0;
      if (!hasResult) return { status: "UNKNOWN", reason: "ModelVerse success did not include a result URL" };
      return { status: "SUCCESS", progress: "100%" };
    }
    case "failure":
    case "failed":
    case "expired":
    case "canceled":
    case "cancelled":
      return { status: "FAILURE", progress: "100%", reason: text(output.error_message) || text(body?.message) || "ModelVerse task " + status };
    default:
      return { status: "UNKNOWN", reason: "Unrecognized ModelVerse task status" };
  }
}

export function extractUsage(ctx) {
  // A legacy per-call price is not a unit price. Only task expressions use these facts.
  if (ctx.usagePurpose === "billing_ratios") return null;
  const model = ctx.upstreamModel || ctx.model;
  const { input, parameters = {} } = ctx.requestBody;
  if (model === TRIPO) {
    const texture = parameters.texture !== false || parameters.pbr !== false;
    return {
      models: 1,
      mode: parameters.type,
      model3d_image_count: parameters.type === "text-to-model" ? 0 : 1,
      model3d_texture_count: texture ? 1 : 0,
      model3d_texture_detailed_count: texture && parameters.texture_quality === "detailed" ? 1 : 0,
      quad: parameters.quad === true,
    };
  }
  if (model === MIDJOURNEY) return { images: 1 };
  if (model === KLING_V4) {
    const outputSeconds = parameters.duration ?? KLING_V4_MAX_DURATION;
    const videos = klingVideoCount(input, parameters.contents);
    // Input clip lengths are not known at submit time. Reserve their per-clip upper bound.
    const seconds = videos ? outputSeconds + Math.max(outputSeconds, videos * KLING_V4_MAX_DURATION) : outputSeconds;
    return { seconds, output_resolution: text(parameters.resolution).toLowerCase() || "1080p", video_input: videos ? "video" : "none" };
  }
  if (HAPPYWAN_MODELS.includes(model)) {
    const outputSeconds = parameters.duration > 0 ? parameters.duration : HAPPYWAN_MAX_DURATION;
    const hasVideo = input.media?.some((item) => item.type === "reference_video");
    const inputSeconds = hasVideo ? HAPPYWAN_MAX_DURATION : 0;
    return {
      seconds: inputSeconds + outputSeconds, input_seconds: inputSeconds, output_seconds: outputSeconds,
      output_resolution: text(parameters.resolution).toLowerCase() || "1080p", video_input: hasVideo ? "video" : "none",
    };
  }
  const config = SEEDANCE_MODELS[model];
  if (!config) return model === KLING ? { seconds: parameters.duration ?? 5 } : null;
  const draft = input.content.some((item) => item?.type === "draft_task");
  const seconds = !config.rawKey && draft ? config.maxDuration : parameters.duration ?? 5;
  const resolution = text(parameters.resolution).toLowerCase() || "720p";
  const hasVideo = draft || input.content.some((item) => item?.type === "video_url");
  // Use the Seedance frame estimate for reservation and the returned tokens for settlement.
  const frames = (seconds + (hasVideo ? 15 : 0)) * 24 + 1;
  return { seconds, tokens: Math.ceil(frames * SEEDANCE_PIXELS[resolution] / 1024), output_resolution: resolution, video_input: hasVideo ? "video" : "none" };
}

export function extractUsageOnComplete(ctx, result, body) {
  if (result.status !== "SUCCESS") return null;
  const model = ctx.upstreamModel || ctx.model;
  if (model === MIDJOURNEY) {
    const urls = body?.output?.urls;
    return Array.isArray(urls) && mediaURL(urls[0]) ? { images: 1 } : null;
  }
  const usage = body?.usage;
  if (!object(usage)) return null;
  const facts = {};
  if (model === TRIPO) {
    for (const key of ["model3d_image_count", "model3d_texture_count", "model3d_texture_detailed_count"]) {
      const count = usage[key];
      if (Number.isInteger(count) && count >= 0 && count <= (key === "model3d_image_count" ? 4 : 1)) facts[key] = count;
    }
    return facts;
  }
  if (HAPPYWAN_MODELS.includes(model)) {
    const inputSeconds = usage.input_video_duration === undefined ? 0 : usage.input_video_duration;
    const outputSeconds = usage.output_video_duration;
    const validTotal = Number.isInteger(usage.duration) && usage.duration > 0 && usage.duration <= 2 * HAPPYWAN_MAX_DURATION;
    if (validTotal) facts.seconds = usage.duration;
    if (Number.isFinite(inputSeconds) && inputSeconds >= 0 && inputSeconds <= HAPPYWAN_MAX_DURATION &&
        Number.isFinite(outputSeconds) && outputSeconds > 0 && outputSeconds <= HAPPYWAN_MAX_DURATION &&
        (usage.duration === undefined || (validTotal && Math.ceil(inputSeconds + outputSeconds) === usage.duration))) {
      facts.seconds = Math.ceil(inputSeconds + outputSeconds);
      facts.input_seconds = inputSeconds;
      facts.output_seconds = outputSeconds;
      facts.video_input = inputSeconds ? "video" : "none";
    }
    const resolution = Number.isInteger(usage.SR) ? usage.SR + "p" : "";
    if (HAPPYWAN_RESOLUTIONS.includes(resolution)) facts.output_resolution = resolution;
    return facts;
  }
  const maxSeconds = model === KLING_V4 ? (1 + KLING_V4_MAX_VIDEOS) * KLING_V4_MAX_DURATION : 3600;
  if (Number.isFinite(usage.duration) && usage.duration > 0 && usage.duration <= maxSeconds) facts.seconds = usage.duration;
  if (SEEDANCE_MODELS[model]) {
    for (const tokens of [usage.completion_tokens, usage.total_tokens]) {
      if (Number.isInteger(tokens) && tokens > 0 && tokens <= 2147483647) {
        facts.tokens = tokens;
        break;
      }
    }
  }
  return facts;
}

function artifacts(task) {
  if (task.status !== "SUCCESS") return [];
  const output = task.data?.output;
  if (task.action === "imagine" || task.action === "happywan-video") {
    const urls = output?.urls;
    const url = Array.isArray(urls) && mediaURL(urls[0]);
    if (!url) return [];
    if (task.action === "imagine") return [{ url, key: "image", type: "image" }];
    const isMOV = task.data?.usage?.output_format === "mov" || url.split(/[?#]/, 1)[0].toLowerCase().endsWith(".mov");
    const items = [{ url, key: "video", type: "video", mimeType: isMOV ? "video/quicktime" : "video/mp4" }];
    const lastFrame = mediaURL(urls[1]);
    if (lastFrame) items.push({ url: lastFrame, key: "last-frame", type: "image", mimeType: "image/jpeg" });
    return items;
  }
  const model3d = TRIPO_MODES.includes(task.action);
  const key = model3d ? "model" : "video";
  const items = resultURLs(output).slice(0, model3d ? 63 : 64).map((url, index) => {
    const path = url.split(/[?#]/, 1)[0].toLowerCase();
    return {
      url,
      key: index ? key + "-" + (index + 1) : key,
      type: model3d ? "file" : "video",
      mimeType: model3d ? (path.endsWith(".glb") ? "model/gltf-binary" : "application/octet-stream") : "video/mp4",
    };
  });
  const preview = model3d && mediaURL(output?.data?.output?.rendered_image_url);
  if (preview) items.push({ url: preview, key: "preview", type: "image" });
  return items;
}

export function listArtifacts(task) {
  return artifacts(task).map(({ url, ...artifact }) => artifact);
}

export function buildContentRequest(ctx) {
  const artifact = artifacts(ctx).find((item) => item.key === ctx.artifactKey);
  if (!artifact) throw new Error("ModelVerse artifact not found");
  return { url: artifact.url, method: ctx.clientRequest.method, credentialless: true };
}
