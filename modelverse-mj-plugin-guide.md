# ModelVerse Midjourney 插件接入与操作指南

本文档说明如何把 ModelVerse 的 Midjourney 异步任务协议接入 new-api，并开放给客户调用。

## 一、插件能做什么

插件 `modelverse-mj` 对接 ModelVerse 的以下四个上游模型：

| 模型 | 动作 | 说明 |
| --- | --- | --- |
| `midjourney-fast-imagine` | 文生图 | 提交提示词生成四宫格图片 |
| `midjourney-fast-upscale` | 放大 | 对四宫格中某一张放大（U1~U4） |
| `midjourney-fast-variation` | 变体 | 对某一张做变体（V1~V4） |
| `midjourney-fast-reroll` | 重做 | 重新生成四宫格 |

插件提供了两套调用入口：

1. 通用任务 API：`POST /v1/tasks/modelverse-mj`，四个动作都支持。
2. OpenAI 图片 API：`POST /v1/images/generations`，只支持文生图（`midjourney-fast-imagine`）。

文件位置：`plugins/tasks/modelverse-mj/plugin.js`。

## 二、前置条件

1. 已获取 ModelVerse 的 API Key。
2. new-api 版本支持任务插件机制（渠道类型 61 / Task Plugin）。
3. 具备 Root 管理员权限（上传和激活插件需要）。

## 三、上传并激活插件

后台「任务插件」页面，或调用接口：

1. 上传：`POST /api/plugin/task`，Body 中 `source` 字段放 `plugin.js` 的完整源码文本，`remark` 填备注。
2. 激活：`POST /api/plugin/task/modelverse-mj/activate`。

也可以选择内置方式：文件已放在 `plugins/tasks/modelverse-mj/plugin.js`，该目录被 `go:embed` 自动打包，重建镜像后会自动注册（key 即 `modelverse-mj`）。内置方式如果插件编译失败会导致程序启动 panic，所以建议先在后台上传方式里 dryrun 通过，再决定是否内置。

## 四、dryrun 验证

激活前先用 dryrun 验证各钩子，接口为 `POST /api/plugin/task/modelverse-mj/dryrun`，Body 形如 `{"hook":"函数名","args":[...]}`。

建议逐个验证：

1. `buildSubmitRequest`：
   ```json
   {"hook":"buildSubmitRequest","args":[{"requestBody":{"model":"midjourney-fast-imagine","prompt":"a cat"},"upstreamModel":"midjourney-fast-imagine","baseUrl":"https://api.modelverse.cn","apiKey":"test-key"}]}
   ```
   确认返回的 `url`、`body` 正确。

2. `parseSubmitResponse`：
   ```json
   {"hook":"parseSubmitResponse","args":[{},{"statusCode":200,"body":{"output":{"task_id":"t1"}}}]}
   ```
   确认返回 `taskId` 为 `t1`。

3. `parseTaskResult`：
   ```json
   {"hook":"parseTaskResult","args":[{"taskId":"t1"},{"output":{"task_id":"t1","task_status":"Success","urls":["https://x/y.png"],"buttons":[]}},{"status":200}]}
   ```
   确认返回 `status` 为 `SUCCESS`、`url` 取到图片地址。

4. `openai_image.decodeRequest`（OpenAI 图片协议）：
   ```json
   {"hook":"decodeRequest","path":["protocols","openai_image"],"args":[{"model":"midjourney-fast-imagine","operation":"create","body":{"kind":"json","value":{"prompt":"a cat","size":"1024x1024"}}}]}
   ```
   确认 `requestBody.prompt` 带上 ` --ar 1:1`。

## 五、新建渠道

1. 渠道类型选 `61 Task Plugin`。
2. 渠道设置里绑定插件 key：`task_plugin_key` = `modelverse-mj`。
3. API 地址（base_url）填 `https://api.modelverse.cn`。
4. 密钥填 ModelVerse 的 API Key。
5. 模型列表勾选四个 `midjourney-fast-*` 模型。

## 六、配置计费

插件按次计费，用量字段为 `images`（每次 1）。

到「模型倍率」里给这四个模型配置 `images` 的单价即可。提交任务时按次预扣，任务失败会自动退款。

## 七、客户端调用

统一鉴权：所有接口都要带 `Authorization: Bearer <令牌>`，令牌需包含这四个模型的权限，且所属分组未禁用这些模型。

### 7.1 文生图（通用任务 API）

```
POST /v1/tasks/modelverse-mj
Content-Type: application/json

{"model":"midjourney-fast-imagine","prompt":"a cat sitting on a cloud --v 8"}
```

`prompt` 里可直接带 MJ 参数（`--v`、`--ar`、`--style` 等）。也可以写成 `{"model":"...","input":{"prompt":"..."}}`。

成功返回（HTTP 200）里取 `task_id`（公开任务 ID，形如 `task_xxx`），用于后续轮询和取图。

### 7.2 文生图（OpenAI 图片 API）

```
POST /v1/images/generations
Content-Type: application/json

{"model":"midjourney-fast-imagine","prompt":"a cat --v 8","size":"1024x1024"}
```

- `size` 会被自动转成 MJ 的 `--ar` 参数（如 `1024x1024` 转 `--ar 1:1`），不传则不加。
- `n` 只允许 1，`response_format` 只允许 `url`。
- 该接口会阻塞到出图完成才返回，返回标准 OpenAI images 格式：`{"created":..., "data":[{"url":"..."}]}`。
- `/v1/images/edits`（编辑）不支持，会被拒绝。

### 7.3 查询任务状态

```
GET /v1/tasks/{task_id}
```

返回中 `data.status` 取值：`NOT_START` / `SUBMITTED` / `QUEUED` / `IN_PROGRESS` / `SUCCESS` / `FAILURE`；`data.progress` 为带百分号的字符串。

轮询直到 `status` 为 `SUCCESS` 或 `FAILURE`（建议间隔 5 秒）。

### 7.4 取图（走代理）

先列产物：

```
GET /v1/tasks/{task_id}/artifacts
```

再取图（`image` 为产物 key）：

```
GET /v1/tasks/{task_id}/artifacts/image/content
```

建议走产物代理，避免客户端直连上游图床。

### 7.5 二次操作（放大 / 变体 / 重做）

前提：文生图任务已 `SUCCESS`，并从查询返回的 `data.data.output.buttons` 里拿到目标按钮的 `custom_id`（形如 `MJ::JOB::upsample::1::xxxx`）。

```
POST /v1/tasks/modelverse-mj
Content-Type: application/json

{"model":"midjourney-fast-upscale","mj_task_id":"<上游任务ID>","mj_custom_id":"<按钮的 custom_id>"}
```

- 放大用 `midjourney-fast-upscale`，变体用 `midjourney-fast-variation`，重做用 `midjourney-fast-reroll`。
- `mj_task_id` 是上游任务 ID（查询返回 `data.data.output.task_id` 的值），`mj_custom_id` 是按钮里的 `custom_id`。**注意是下划线写法，不是 `customId`**。
- `buttons` 里 U1~U4 对应放大、V1~V4 对应变体；重做那一项没有 `label`，靠 `emoji` 为 `🔄` 或 `custom_id` 含 `reroll` 来识别。
- 提交后同样用返回的 `task_id` 去轮询、取图。

简化方式（推荐）：走插件的原生提交路由，客户端只给原任务的公开 ID 加一个选择器，插件自动从原任务结果里解析出 `mj_task_id` 和 `mj_custom_id`，不用手工传 `custom_id`。

```
POST /modelverse-mj/v1/tasks/actions
Content-Type: application/json

{"action":"upscale","origin_task_id":"task_xxx","selector":"U1"}
```

- `action` 用 `upscale`（放大）、`variation`（变体）、`reroll`（重做）；也可以直接写 `model`（如 `midjourney-fast-upscale`）代替 `action`。
- `origin_task_id` 是上一步文生图返回的公开 `task_id`，必填。
- `selector` 用 `U1`~`U4`、`V1`~`V4`、`reroll`；也可以用 `index`（1~4）配合 action 推导，例如 `{"action":"variation","origin_task_id":"task_xxx","index":2}` 等价于 V2。
- 返回 `{"task_id":"task_xxx","status":"...","progress":"..."}`，之后照常用 `GET /v1/tasks/{task_id}` 轮询、用 artifacts 取图。

注意：这条能力只在原生提交路由上生效。通用任务接口 `POST /v1/tasks/modelverse-mj` 不解析 `originTaskIds`，走那条路必须自己传 `mj_task_id` 和 `mj_custom_id`。

### 7.6 原生查询路由（平铺 url 与 buttons）

通用查询接口 `GET /v1/tasks/{task_id}` 只返回扁平状态，不含图片地址和按钮。插件额外提供一条原生路由，把这些信息平铺到顶层：

```
GET /modelverse-mj/v1/tasks/{task_id}
Authorization: Bearer <令牌>
```

返回示例：

```json
{
  "task_id": "task_xxx",
  "status": "SUCCESS",
  "progress": "100%",
  "fail_reason": "",
  "created_at": 1775203239,
  "finished_at": 1775203250,
  "upstream_task_id": "1775203239196609",
  "upstream_status": "Success",
  "url": "https://example.com/midjourney-grid.png",
  "buttons": [
    {"custom_id": "MJ::JOB::upsample::1::431a5822-...", "label": "U1"},
    {"custom_id": "MJ::JOB::reroll::0::431a5822-...::SOLO", "emoji": "🔄"}
  ]
}
```

客户可以直接读 `url` 拿图片地址，读 `buttons[].custom_id` 做二次操作，不用再挖两层 `data`。

## 八、任务状态流转

| 上游 task_status | 插件映射 status | progress |
| --- | --- | --- |
| Pending | QUEUED | 0% |
| Running | IN_PROGRESS | 50% |
| Success | SUCCESS | 100% |
| Failure | FAILURE | 100% |

失败时 `fail_reason` 会透传上游的 `error_message`，额度自动退回。

## 九、常见问题排查

1. 提交 400：通常是请求体字段和 ModelVerse schema 不符。ModelVerse 请求体是 `additionalProperties: false`，插件构造的 body 必须严格匹配，多字段会 400。
2. 提交被 SSRF 拦截：确认 `meta.allowedHosts` 包含 `api.modelverse.cn`。
3. 任务一直处理中：检查环境变量 `UPDATE_TASK` 是否为 `true`（控制任务轮询是否开启）。
4. 放大/变体报参数缺失：`mj_custom_id` 必须来自上一步 `buttons`，不能自行拼造；`mj_task_id` 与 `mj_custom_id` 需成对传入。
5. 二次操作失败：如果 `buttons` 缓存或透传丢失，会导致 `custom_id` 失效，需要重新做文生图。

## 十、字段名核对结果

已用上游真实返回核对，插件实现与之一致，无需修改 `plugin.js`：

1. `task_id`：字符串任务 ID。
2. `task_status`：取值 `Pending` / `Running` / `Success` / `Failure`，插件已兼容。
3. `urls`：结果图片地址数组，插件取 `urls[0]`。
4. `buttons`：按钮数组，字段为 `custom_id`（下划线）加 `label` 或 `emoji`。
5. `submit_time`：秒级时间戳。

上游返回示例（已核对）：

```json
{
  "output": {
    "task_id": "1775203239196609",
    "task_status": "Success",
    "urls": ["https://example.com/midjourney-grid.png"],
    "submit_time": 1775203239,
    "buttons": [
      {"custom_id": "MJ::JOB::upsample::1::431a5822-...", "label": "U1"},
      {"custom_id": "MJ::JOB::reroll::0::431a5822-...::SOLO", "emoji": "🔄"},
      {"custom_id": "MJ::JOB::variation::1::431a5822-...", "label": "V1"}
    ]
  }
}
```

仍需确认：二次操作请求体 `parameters` 里的字段名是否为 `mj_task_id` / `mj_custom_id`。首次真实调用放大时验证，若上游返回 400，改 `buildSubmitRequest` 里的 `parameters` 即可。
