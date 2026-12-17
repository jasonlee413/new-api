package plugins

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay/channel"
	taskplugin "github.com/QuantumNous/new-api/relay/channel/task/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var expectedResponsesKeys = []string{"alibaba", "doubao", "google", "hailuo", "jimeng", "kling", "sora", "sunoapi", "vertex-ai", "vidu", "xai"}

func TestBuiltInVendorPluginsDeclareNativeRoutesAndLegacyChannelTypes(t *testing.T) {
	generation := jsplugin.DefaultRegistry.Generation()
	require.NotNil(t, generation)

	routes := []struct {
		method    string
		path      string
		key       string
		routeType jsplugin.RouteType
		action    string
		renderer  string
	}{
		{"POST", "/kling/v1/videos/text2video", "kling", jsplugin.RouteTypeSubmit, "text_to_video", "taskCreated"},
		{"POST", "/kling/v1/videos/image2video", "kling", jsplugin.RouteTypeSubmit, "image_to_video", "taskCreated"},
		{"GET", "/kling/v1/videos/text2video/:task_id", "kling", jsplugin.RouteTypeQuery, "", "taskStatus"},
		{"GET", "/kling/v1/videos/image2video/:task_id", "kling", jsplugin.RouteTypeQuery, "", "taskStatus"},
		{"POST", "/jimeng/", "jimeng", jsplugin.RouteTypeDynamic, "", "renderTask"},
		{"POST", "/suno/submit/:action", "sunoapi", jsplugin.RouteTypeSubmit, "", "renderSubmit"},
		{"POST", "/suno/fetch", "sunoapi", jsplugin.RouteTypeDynamic, "", "renderTasks"},
		{"GET", "/suno/fetch/:task_id", "sunoapi", jsplugin.RouteTypeQuery, "", "renderTask"},
		{"POST", "/doubao/api/v3/contents/generations/tasks", "doubao", jsplugin.RouteTypeSubmit, "", "taskCreated"},
		{"GET", "/doubao/api/v3/contents/generations/tasks/:task_id", "doubao", jsplugin.RouteTypeQuery, "", "taskStatus"},
		{"POST", "/doubao/api/v3/images/generations", "doubao", jsplugin.RouteTypeSubmit, "", "imageCreated"},
		{"POST", "/xai/v1/videos/generations", "xai", jsplugin.RouteTypeSubmit, "", "videoCreated"},
		{"POST", "/xai/v1/videos/edits", "xai", jsplugin.RouteTypeSubmit, "", "videoCreated"},
		{"POST", "/xai/v1/videos/extensions", "xai", jsplugin.RouteTypeSubmit, "", "videoCreated"},
		{"GET", "/xai/v1/videos/:request_id", "xai", jsplugin.RouteTypeQuery, "", "videoStatus"},
		{"POST", "/hailuo/v1/video_generation", "hailuo", jsplugin.RouteTypeSubmit, "", "taskCreated"},
		{"GET", "/hailuo/v1/query/video_generation/:task_id", "hailuo", jsplugin.RouteTypeQuery, "", "taskStatus"},
		{"POST", "/hailuo/v2/video_generation", "hailuo", jsplugin.RouteTypeSubmit, "", "taskCreated"},
		{"GET", "/hailuo/v2/query/video_generation/:task_id", "hailuo", jsplugin.RouteTypeQuery, "", "h3TaskStatus"},
		{"POST", "/vidu/ent/v2/text2video", "vidu", jsplugin.RouteTypeSubmit, "", "taskCreated"},
		{"POST", "/vidu/ent/v2/img2video", "vidu", jsplugin.RouteTypeSubmit, "", "taskCreated"},
		{"POST", "/vidu/ent/v2/start-end2video", "vidu", jsplugin.RouteTypeSubmit, "", "taskCreated"},
		{"POST", "/vidu/ent/v2/reference2video", "vidu", jsplugin.RouteTypeSubmit, "", "taskCreated"},
		{"GET", "/vidu/ent/v2/tasks/:task_id/creations", "vidu", jsplugin.RouteTypeQuery, "", "taskStatus"},
		{"POST", "/google/v1beta/models/:model", "google", jsplugin.RouteTypeSubmit, "", "operation"},
		{"GET", "/google/v1beta/models/:model/operations/:task_id", "google", jsplugin.RouteTypeQuery, "", "operation"},
		{"POST", "/vertex-ai/v1/projects/:project/locations/:location/publishers/google/models/:model", "vertex-ai", jsplugin.RouteTypeDynamic, "", "operation"},
	}
	for _, expected := range routes {
		t.Run(expected.method+" "+expected.path, func(t *testing.T) {
			binding, found := generation.LookupDeclaredRoute(expected.method, expected.path)
			require.True(t, found)
			require.Equal(t, expected.key, binding.Plugin.Meta.Key)
			require.Equal(t, expected.routeType, binding.Route.Type)
			require.Equal(t, expected.action, binding.Route.Action)
			require.Equal(t, expected.renderer, binding.Route.Render)
		})
	}

	// The legacy Wan edit route serves both the wan2.5 image-list body and the
	// wanx2.1-imageedit function API.
	imageEdit, found := generation.LookupDeclaredRoute("POST", "/ali/api/v1/services/aigc/image2image/image-synthesis")
	require.True(t, found)
	assert.Equal(t, "alibaba", imageEdit.Plugin.Meta.Key)
	assert.ElementsMatch(t, []string{"wan2.5-i2i-preview", "wanx2.1-imageedit"}, imageEdit.Route.Models)

	channelTypes := []struct {
		value int
		key   string
	}{
		{1, "sora"},
		{36, "sunoapi"},
		{45, "doubao"},
		{50, "kling"},
		{51, "jimeng"},
		{54, "doubao"},
		{55, "sora"},
		{48, "xai"},
	}
	for _, channelType := range channelTypes {
		plugin, found := generation.GetByChannelType(channelType.value)
		require.True(t, found)
		require.Equal(t, channelType.key, plugin.Meta.Key)
	}
}

func TestBuiltInTaskPluginResponsesAndUsageContracts(t *testing.T) {
	generation := jsplugin.DefaultRegistry.Generation()
	require.NotNil(t, generation)

	entries, err := fs.ReadDir(taskPlugins, "tasks")
	require.NoError(t, err)
	actualKeys := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			actualKeys = append(actualKeys, entry.Name())
		}
	}
	assert.ElementsMatch(t, append(append([]string{}, expectedResponsesKeys...), "modelverse", "modelverse-mj"), actualKeys)
	for _, key := range actualKeys {
		_, found := generation.Get(key)
		assert.True(t, found, "factory plugin %s was excluded from the active generation", key)
	}

	for _, key := range expectedResponsesKeys {
		t.Run(key, func(t *testing.T) {
			source, sourceErr := Source(key)
			require.NoError(t, sourceErr)
			registry := jsplugin.NewRegistry()
			plugin, registerErr := registry.RegisterFactory(source, jsplugin.Options{Key: key})
			require.NoError(t, registerErr)

			var responsesClaim jsplugin.ProtocolClaim
			foundResponses := false
			for _, claim := range plugin.Meta.Protocols {
				if claim.Name == "openai_responses" {
					responsesClaim = claim
					foundResponses = true
					break
				}
			}
			require.True(t, foundResponses, "openai_responses claim must be present")
			assert.Equal(t, []string{"stream", "sync", "background"}, responsesClaim.Supports)
			for _, model := range plugin.Meta.Models {
				binding, claimed := registry.Generation().LookupEndpoint("POST", "/v1/responses", model)
				require.True(t, claimed, model)
				assert.Same(t, plugin, binding.Plugin)
			}
			for _, hook := range []string{"decodeRequest", "renderEvents", "renderFinal"} {
				callable, callableErr := plugin.Engine.HasCallablePath(t.Context(), "protocols", "openai_responses", hook)
				require.NoError(t, callableErr)
				assert.True(t, callable, hook)
			}
			for _, hook := range []string{"extractUsage", "extractUsageOnComplete"} {
				assert.True(t, plugin.Engine.HasExport(hook), hook)
			}
			require.NotEmpty(t, plugin.Meta.UsageSchema)
			for usageKey, schema := range plugin.Meta.UsageSchema {
				assert.NotEmpty(t, schema.Description, usageKey)
			}
		})
	}
}

func TestModelVerseTaskSubmission(t *testing.T) {
	plugin, found := jsplugin.DefaultRegistry.Generation().Get("modelverse")
	require.True(t, found)
	const base = "https://api.modelverse.cn"
	for _, tc := range []struct {
		name, model, action, auth string
		body                      string
		want                      map[string]any
	}{
		{"Kling Flash", "kling-v4-flash", "video", "Bearer api-key", `{"input":{"prompt":"a cat"},"parameters":{"kling_type":"t2v","duration":5}}`, map[string]any{"seconds": float64(5)}},
		{"Kling v4 without target duration", "kling-v4", "video", "Bearer api-key", `{"input":{"prompt":"a cat"}}`, map[string]any{"seconds": float64(30), "output_resolution": "1080p", "video_input": "none"}},
		{"Kling v4 Omni", "kling-v4", "video", "Bearer api-key", `{"input":{"prompt":"combine @a and @b"},"parameters":{"duration":5,"resolution":"720P","contents":[{"type":"base_video","id":"a","url":"https://example.com/a.mp4"},{"type":"feature_video","id":"b","url":"https://example.com/b.mp4"}]}}`, map[string]any{"seconds": float64(65), "output_resolution": "720p", "video_input": "video"}},
		{"Kling v4 duration limit", "kling-v4", "", "", `{"input":{"prompt":"a cat"},"parameters":{"duration":31}}`, nil},
		{"Seedance 2.5 standard", "doubao-seedance-2-5-260628", "video", "Bearer api-key", `{"input":{"content":[{"type":"text","text":"a cat"}]},"parameters":{"duration":30,"resolution":"4k"}}`, map[string]any{"seconds": float64(30), "tokens": float64(5840100), "output_resolution": "4k", "video_input": "none"}},
		{"Seedance 2.5 Flash", "doubao-seedance-2-5-flash-261115", "video", "Bearer api-key", `{"input":{"content":[{"type":"text","text":"a cat"}]},"parameters":{"duration":30,"resolution":"720p"}}`, map[string]any{"seconds": float64(30), "tokens": float64(648900), "output_resolution": "720p", "video_input": "none"}},
		{"Seedance 2.5 Flash rejects 1080p", "doubao-seedance-2-5-flash-261115", "", "", `{"input":{"content":[{"type":"text","text":"a cat"}]},"parameters":{"resolution":"1080p"}}`, nil},
		{"HappyWan automatic duration", "happywan", "happywan-video", "Bearer api-key", `{"input":{"prompt":"a cat"},"parameters":{"duration":0,"audio":false}}`, map[string]any{"seconds": float64(45), "input_seconds": float64(0), "output_seconds": float64(45), "output_resolution": "1080p", "video_input": "none"}},
		{"HappyWan Prime automatic editing", "happywan-prime", "happywan-video", "Bearer api-key", `{"input":{"media":[{"type":"reference_video","url":"https://example.com/ref.mp4"}]},"parameters":{"duration":-1,"ratio":"adaptive","reference_task_type":"edit","resolution":"720P"}}`, map[string]any{"seconds": float64(90), "input_seconds": float64(45), "output_seconds": float64(45), "output_resolution": "720p", "video_input": "video"}},
		{"HappyWan rejects fixed duration editing", "happywan", "", "", `{"input":{"media":[{"type":"reference_video","url":"https://example.com/ref.mp4"}]},"parameters":{"duration":5,"reference_task_type":"edit"}}`, nil},
		{"HappyWan rejects mixed keyframes and references", "happywan", "", "", `{"input":{"media":[{"type":"first_frame","url":"https://example.com/start.jpg"},{"type":"reference_video","url":"https://example.com/ref.mp4"}]}}`, nil},
		{"Midjourney imagine", "midjourney-fast-imagine", "imagine", "Bearer api-key", `{"input":{"prompt":"a cat"}}`, map[string]any{"images": float64(1)}},
		{"Midjourney follow-ups require the legacy plugin", "midjourney-fast-upscale", "", "", `{"input":{},"parameters":{"mj_task_id":"private-id","mj_custom_id":"button-id"}}`, nil},
		{"unlisted ModelVerse model", "doubao-seedance-2-5-260628-global", "", "", `{"input":{"prompt":"a cat"}}`, nil},
		{"Seedance reference video", "doubao-seedance-2-0-260128", "video", "api-key", `{"input":{"content":[{"type":"video_url","role":"reference_video","video_url":{"url":"https://example.com/ref.mp4"}}]},"parameters":{"duration":5,"generate_audio":false,"seed":0}}`, map[string]any{"seconds": float64(5), "tokens": float64(432900), "output_resolution": "720p", "video_input": "video"}},
		{"Seedance mini", "doubao-seedance-2-0-mini-260615", "video", "api-key", `{"input":{"content":[{"type":"text","text":"a cat"}]}}`, map[string]any{"seconds": float64(5), "tokens": float64(108900), "output_resolution": "720p", "video_input": "none"}},
		{"Seedance standard 4K", "doubao-seedance-2-0-260128", "video", "api-key", `{"input":{"content":[{"type":"text","text":"a cat"}]},"parameters":{"resolution":"4K"}}`, map[string]any{"seconds": float64(5), "tokens": float64(980100), "output_resolution": "4k", "video_input": "none"}},
		{"Seedance mini rejects 4K", "doubao-seedance-2-0-mini-260615", "", "", `{"input":{"content":[{"type":"text","text":"a cat"}]},"parameters":{"resolution":"4K"}}`, nil},
		{"Tripo text", "tripo-h3.1", "text-to-model", "Bearer api-key", `{"input":{"prompt":"a chair"},"parameters":{"type":"text-to-model","texture":false,"pbr":false}}`, map[string]any{"models": float64(1), "mode": "text-to-model", "model3d_image_count": float64(0), "model3d_texture_count": float64(0), "model3d_texture_detailed_count": float64(0), "quad": false}},
		{"Tripo image", "tripo-h3.1", "image-to-model", "Bearer api-key", `{"input":{"img_url":"https://example.com/front.png"},"parameters":{"type":"image-to-model","quad":true}}`, nil},
		{"Tripo multiview", "tripo-h3.1", "multiview-to-model", "Bearer api-key", `{"input":{"views":["https://example.com/front.png","https://example.com/side.png"]},"parameters":{"type":"multiview-to-model"}}`, nil},
		{"out of range Seedance duration", "doubao-seedance-2-0-260128", "", "", `{"input":{"content":[{"type":"text","text":"a cat"}]},"parameters":{"duration":16}}`, nil},
		{"oversized nested duration", "kling-v4-flash", "", "", `{"input":{"prompt":"a cat"},"parameters":{"contents":[{"duration":3601}]}}`, nil},
		{"missing Tripo view", "tripo-h3.1", "", "", `{"input":{"views":[]},"parameters":{"type":"multiview-to-model"}}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const alias = "custom-alias"
			info := &relaycommon.RelayInfo{
				OriginModelName: alias,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeTaskPlugin, ChannelBaseUrl: base,
					ApiKey: "api-key", UpstreamModelName: tc.model, IsModelMapped: true},
				TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_public"},
			}
			adaptor := taskplugin.New(plugin)
			adaptor.Init(info)
			var request map[string]any
			require.NoError(t, common.UnmarshalJsonStr(tc.body, &request))
			request["model"] = alias
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/tasks/modelverse", nil)
			c.Set("task_request", request)
			taskErr := adaptor.ValidateRequestAndSetAction(c, info)
			if tc.action == "" {
				require.NotNil(t, taskErr)
				assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
				return
			}
			require.Nil(t, taskErr)
			assert.Equal(t, alias, info.OriginModelName)
			assert.Equal(t, tc.action, info.Action)
			url, err := adaptor.BuildRequestURL(info)
			require.NoError(t, err)
			assert.Equal(t, base+"/v1/tasks/submit", url)
			upstream := httptest.NewRequest(http.MethodPost, url, nil)
			require.NoError(t, adaptor.BuildRequestHeader(c, upstream, info))
			assert.Equal(t, tc.auth, upstream.Header.Get("Authorization"))
			reader, err := adaptor.BuildRequestBody(c, info)
			require.NoError(t, err)
			encoded, err := io.ReadAll(reader)
			require.NoError(t, err)
			var body map[string]any
			require.NoError(t, common.Unmarshal(encoded, &body))
			request["model"] = tc.model
			assert.Equal(t, request, body)
			if tc.want != nil {
				facts, err := adaptor.ExtractUsageFactsValidated(c, info)
				require.NoError(t, err)
				assert.Equal(t, tc.want, facts)
			}
			ratios, err := adaptor.EstimateBillingValidated(c, info)
			require.NoError(t, err)
			assert.Empty(t, ratios, "legacy per-call pricing must not multiply unrelated usage quantities")
			submitted, taskErr := adaptor.ParseResponse(c, &http.Response{
				StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"upstream-task"}}`)),
			}, info)
			require.Nil(t, taskErr)
			assert.Equal(t, "upstream-task", submitted.UpstreamTaskID)
			assert.Nil(t, submitted.Immediate)
		})
	}
}

func TestModelVersePollingAndArtifacts(t *testing.T) {
	plugin, found := jsplugin.DefaultRegistry.Generation().Get("modelverse")
	require.True(t, found)
	const tripo = "tripo-h3.1"
	const seedance = "doubao-seedance-2-0-260128"
	const glb = "https://cdn.example/result.glb?auth_key=abc"
	const fbx = "https://cdn.example/result.fbx?auth_key=def"
	const preview = "https://cdn.example/preview.webp?auth_key=abc"
	const video = "https://cdn.example/video.mp4"
	for _, tc := range []struct {
		name, model, action, body, status, reason string
		facts                                     map[string]any
		artifacts                                 []channel.TaskArtifact
		urls                                      []string
	}{
		{"queued", tripo, "text-to-model", `{"output":{"task_status":"Pending"}}`, "QUEUED", "", nil, nil, nil},
		{"running", tripo, "text-to-model", `{"output":{"task_status":"Running","data":{"progress":42}}}`, "IN_PROGRESS", "", nil, nil, nil},
		{"expired", seedance, "video", `{"output":{"task_status":"Expired","error_message":"Upstream timed out"}}`, "FAILURE", "Upstream timed out", nil, nil, nil},
		{"mismatched task", tripo, "image-to-model", `{"output":{"task_id":"other-task","task_status":"Success"}}`, "UNKNOWN", "ModelVerse returned a different task ID", nil, nil, nil},
		{"missing asset", tripo, "image-to-model", `{"output":{"task_status":"Success","urls":["file:///tmp/result.glb"]}}`, "UNKNOWN", "ModelVerse success did not include a result URL", nil, nil, nil},
		{"Tripo model and preview", tripo, "image-to-model", `{"output":{"task_status":"Success","urls":["` + glb + `","` + fbx + `"],"data":{"output":{"rendered_image_url":"` + preview + `"}}},"usage":{"model3d_image_count":1,"model3d_texture_count":1,"model3d_texture_detailed_count":0}}`, "SUCCESS", "",
			map[string]any{"model3d_image_count": float64(1), "model3d_texture_count": float64(1), "model3d_texture_detailed_count": float64(0)},
			[]channel.TaskArtifact{{Key: "model", Type: "file", MimeType: "model/gltf-binary"}, {Key: "model-2", Type: "file", MimeType: "application/octet-stream"}, {Key: "preview", Type: "image"}}, []string{glb, fbx, preview}},
		{"Seedance measured usage", seedance, "video", `{"output":{"task_status":"Success","urls":["` + video + `"]},"usage":{"duration":5,"completion_tokens":108900}}`, "SUCCESS", "",
			map[string]any{"seconds": float64(5), "tokens": float64(108900)}, []channel.TaskArtifact{{Key: "video", Type: "video", MimeType: "video/mp4"}}, []string{video}},
		{"malformed usage keeps reservation", seedance, "video", `{"output":{"task_status":"Success","urls":["` + video + `"]},"usage":{"duration":4000,"completion_tokens":2147483648,"total_tokens":1.5}}`, "SUCCESS", "",
			nil, []channel.TaskArtifact{{Key: "video", Type: "video", MimeType: "video/mp4"}}, []string{video}},
		{"Kling v4 settles on billable seconds", "kling-v4", "video", `{"output":{"task_status":"Success","urls":["` + video + `"]},"usage":{"duration":20}}`, "SUCCESS", "",
			map[string]any{"seconds": float64(20)}, []channel.TaskArtifact{{Key: "video", Type: "video", MimeType: "video/mp4"}}, []string{video}},
		{"Seedance 2.5 falls back to total tokens", "doubao-seedance-2-5-260628", "video", `{"output":{"task_status":"Success","urls":["` + video + `"]},"usage":{"duration":30,"total_tokens":650000}}`, "SUCCESS", "",
			map[string]any{"seconds": float64(30), "tokens": float64(650000)}, []channel.TaskArtifact{{Key: "video", Type: "video", MimeType: "video/mp4"}}, []string{video}},
		{"HappyWan Prime settles measured input and output with JPEG tail frame", "happywan-prime", "happywan-video", `{"output":{"task_status":"Success","urls":["https://cdn.example/signed-video?x=1","https://cdn.example/tail.jpg"]},"usage":{"duration":10,"input_video_duration":4.25,"output_video_duration":5.5,"SR":720,"output_format":"mov"}}`, "SUCCESS", "",
			map[string]any{"seconds": float64(10), "input_seconds": 4.25, "output_seconds": 5.5, "output_resolution": "720p", "video_input": "video"},
			[]channel.TaskArtifact{{Key: "video", Type: "video", MimeType: "video/quicktime"}, {Key: "last-frame", Type: "image", MimeType: "image/jpeg"}}, []string{"https://cdn.example/signed-video?x=1", "https://cdn.example/tail.jpg"}},
		{"HappyWan preserves reserved split when reported usage disagrees", "happywan", "happywan-video", `{"output":{"task_status":"Success","urls":["` + video + `"]},"usage":{"duration":10,"output_video_duration":2}}`, "SUCCESS", "",
			map[string]any{"seconds": float64(10)}, []channel.TaskArtifact{{Key: "video", Type: "video", MimeType: "video/mp4"}}, []string{video}},
		{"HappyWan tail frame is not a video", "happywan", "happywan-video", `{"output":{"task_status":"Success","urls":["","https://cdn.example/tail.jpg"]}}`, "UNKNOWN", "ModelVerse success did not include a result URL", nil, nil, nil},
		{"Midjourney returns one image artifact", "midjourney-fast-imagine", "imagine", `{"output":{"task_status":"Success","urls":["` + preview + `"]}}`, "SUCCESS", "",
			map[string]any{"images": float64(1)}, []channel.TaskArtifact{{Key: "image", Type: "image"}}, []string{preview}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adaptor := taskplugin.New(plugin)
			adaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ApiKey: "private-api-key"}})
			task := &model.Task{TaskID: "task_public", Action: tc.action,
				Properties:  model.Properties{OriginModelName: "custom-alias", UpstreamModelName: tc.model},
				PrivateData: model.TaskPrivateData{UpstreamTaskID: "upstream-task"}}
			result, err := adaptor.ParseTaskResult(task, &http.Response{StatusCode: http.StatusOK}, []byte(tc.body))
			require.NoError(t, err)
			assert.Equal(t, tc.status, result.Status)
			assert.Equal(t, tc.reason, result.Reason)
			assert.Equal(t, tc.facts, result.UsageFacts)
			task.Status = model.TaskStatus(result.Status)
			task.Data = []byte(tc.body)
			items, err := adaptor.ListArtifacts(task)
			require.NoError(t, err)
			assert.ElementsMatch(t, tc.artifacts, items)
			for i, artifact := range tc.artifacts {
				content, err := adaptor.BuildContentRequest(t.Context(), task, artifact.Key, channel.TaskArtifactClientRequest{Method: http.MethodHead})
				require.NoError(t, err)
				assert.Equal(t, tc.urls[i], content.URL)
				assert.Equal(t, http.MethodHead, content.Method)
				assert.True(t, content.Credentialless)
				assert.Empty(t, content.Headers)
			}
		})
	}

	for _, tc := range []struct{ model, authorization string }{
		{tripo, "Bearer api-key"},
		{seedance, "api-key"},
		{"doubao-seedance-2-5-260628", "Bearer api-key"},
	} {
		t.Run("poll authentication for "+tc.model, func(t *testing.T) {
			var query struct {
				URL     string
				Method  string
				Headers map[string]string
			}
			require.NoError(t, plugin.Engine.CallInto(t.Context(), &query, "buildQueryRequest", map[string]any{
				"taskId": "upstream+id&value", "baseUrl": "https://api.modelverse.cn", "apiKey": "api-key", "upstreamModel": tc.model,
			}))
			assert.Equal(t, "https://api.modelverse.cn/v1/tasks/status?task_id=upstream%2Bid%26value", query.URL)
			assert.Equal(t, http.MethodGet, query.Method)
			assert.Equal(t, tc.authorization, query.Headers["Authorization"])
		})
	}
}

func TestBuiltInResponsesDecodersEchoChannelMappedAlias(t *testing.T) {
	bodyOverrides := map[string]map[string]any{}
	for _, key := range expectedResponsesKeys {
		t.Run(key, func(t *testing.T) {
			source, sourceErr := Source(key)
			require.NoError(t, sourceErr)
			registry := jsplugin.NewRegistry()
			plugin, registerErr := registry.RegisterFactory(source, jsplugin.Options{Key: key})
			require.NoError(t, registerErr)
			require.NotEmpty(t, plugin.Meta.Models)

			alias := "alias-under-test"
			upstreamModel := plugin.Meta.Models[0]
			body := map[string]any{"model": alias, "input": "a cat walking on the beach"}
			if override, ok := bodyOverrides[key]; ok {
				body = override
			}
			value, callErr := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_responses", "decodeRequest"}, map[string]any{
				"model": alias, "upstreamModel": upstreamModel, "stream": false,
				"body": map[string]any{"kind": "json", "value": body},
			})
			require.NoError(t, callErr)
			encoded, marshalErr := common.Marshal(value)
			require.NoError(t, marshalErr)
			var decoded map[string]any
			require.NoError(t, common.Unmarshal(encoded, &decoded))
			assert.Equal(t, "submit", decoded["kind"])
			assert.Equal(t, alias, decoded["model"])
		})
	}
}

func TestBuiltInPluginsAddressNewAPIUpstreamOnNativeRoutes(t *testing.T) {
	generation := jsplugin.DefaultRegistry.Generation()
	require.NotNil(t, generation)

	const base = "https://upstream.example"
	cases := []struct {
		key                string
		driver             map[string]any
		vendorKey          string
		vendorAuthPrefix   string
		vendorSubmit       string
		gatewaySubmit      string
		vendorQuery        string
		gatewayQuery       string
		content            string
		legacyKeyHeuristic bool
	}{
		{
			key:              "doubao",
			driver:           map[string]any{"action": "text_to_video", "model": "doubao-seedance-1-0-pro-250528", "upstreamModel": "doubao-seedance-1-0-pro-250528", "requestBody": map[string]any{"model": "doubao-seedance-1-0-pro-250528", "prompt": "a cat"}},
			vendorKey:        "vendor-key",
			vendorAuthPrefix: "Bearer vendor-key",
			vendorSubmit:     "/api/v3/contents/generations/tasks",
			gatewaySubmit:    "/doubao/api/v3/contents/generations/tasks",
			vendorQuery:      "/api/v3/contents/generations/tasks/tid",
			gatewayQuery:     "/doubao/api/v3/contents/generations/tasks/tid",
		},
		{
			key:              "alibaba",
			driver:           map[string]any{"action": "text_to_video", "model": "wan2.2-t2v-plus", "upstreamModel": "wan2.2-t2v-plus", "requestBody": map[string]any{"model": "wan2.2-t2v-plus", "prompt": "a cat"}},
			vendorKey:        "vendor-key",
			vendorAuthPrefix: "Bearer vendor-key",
			vendorSubmit:     "/api/v1/services/aigc/video-generation/video-synthesis",
			gatewaySubmit:    "/ali/api/v1/services/aigc/video-generation/video-synthesis",
			vendorQuery:      "/api/v1/tasks/tid",
			gatewayQuery:     "/ali/api/v1/tasks/tid",
		},
		{
			key:                "kling",
			driver:             map[string]any{"action": "text_to_video", "model": "kling-v1", "upstreamModel": "kling-v1", "requestBody": map[string]any{"prompt": "a cat"}},
			vendorKey:          "ak|sk",
			vendorAuthPrefix:   "Bearer ey",
			vendorSubmit:       "/v1/videos/text2video",
			gatewaySubmit:      "/kling/v1/videos/text2video",
			vendorQuery:        "/v1/videos/text2video/tid",
			gatewayQuery:       "/kling/v1/videos/text2video/tid",
			legacyKeyHeuristic: true,
		},
		{
			key:                "jimeng",
			driver:             map[string]any{"action": "text_to_video", "model": "jimeng_vgfm_t2v_l20", "upstreamModel": "jimeng_vgfm_t2v_l20", "requestBody": map[string]any{"prompt": "a cat"}},
			vendorKey:          "ak|sk",
			vendorAuthPrefix:   "HMAC-SHA256",
			vendorSubmit:       "/?Action=CVSync2AsyncSubmitTask&Version=2022-08-31",
			gatewaySubmit:      "/jimeng/?Action=CVSync2AsyncSubmitTask&Version=2022-08-31",
			vendorQuery:        "/?Action=CVSync2AsyncGetResult&Version=2022-08-31",
			gatewayQuery:       "/jimeng/?Action=CVSync2AsyncGetResult&Version=2022-08-31",
			legacyKeyHeuristic: true,
		},
		{
			key:              "sunoapi",
			driver:           map[string]any{"action": "MUSIC", "model": "suno_music", "upstreamModel": "suno_music", "requestBody": map[string]any{"prompt": "a song"}},
			vendorKey:        "vendor-key",
			vendorAuthPrefix: "Bearer vendor-key",
			vendorSubmit:     "/suno/submit/MUSIC",
			gatewaySubmit:    "/suno/submit/MUSIC",
			vendorQuery:      "/suno/fetch",
			gatewayQuery:     "/suno/fetch",
		},
		{
			key:              "sora",
			driver:           map[string]any{"action": "text_to_video", "model": "sora-2", "upstreamModel": "sora-2", "requestBody": map[string]any{"prompt": "a cat"}},
			vendorKey:        "vendor-key",
			vendorAuthPrefix: "Bearer vendor-key",
			vendorSubmit:     "/v1/videos",
			gatewaySubmit:    "/v1/videos",
			vendorQuery:      "/v1/videos/tid",
			gatewayQuery:     "/v1/videos/tid",
			content:          "/v1/videos/tid/content",
		},
		{
			key:              "xai",
			driver:           map[string]any{"action": "text_to_video", "model": "grok-imagine-video", "upstreamModel": "grok-imagine-video", "requestBody": map[string]any{"model": "grok-imagine-video", "prompt": "a cat"}},
			vendorKey:        "vendor-key",
			vendorAuthPrefix: "Bearer vendor-key",
			vendorSubmit:     "/v1/videos/generations",
			gatewaySubmit:    "/xai/v1/videos/generations",
			vendorQuery:      "/v1/videos/tid",
			gatewayQuery:     "/xai/v1/videos/tid",
		},
		{
			key:              "hailuo",
			driver:           map[string]any{"action": "text_to_video", "model": "MiniMax-Hailuo-2.3", "upstreamModel": "MiniMax-Hailuo-2.3", "requestBody": map[string]any{"model": "MiniMax-Hailuo-2.3", "prompt": "a cat"}},
			vendorKey:        "vendor-key",
			vendorAuthPrefix: "Bearer vendor-key",
			vendorSubmit:     "/v1/video_generation",
			gatewaySubmit:    "/hailuo/v1/video_generation",
			vendorQuery:      "/v1/query/video_generation?task_id=tid",
			gatewayQuery:     "/hailuo/v1/query/video_generation/tid",
		},
		{
			key:              "vidu",
			driver:           map[string]any{"action": "text_to_video", "model": "viduq2", "upstreamModel": "viduq2", "requestBody": map[string]any{"model": "viduq2", "prompt": "a cat"}},
			vendorKey:        "vendor-key",
			vendorAuthPrefix: "Token vendor-key",
			vendorSubmit:     "/ent/v2/text2video",
			gatewaySubmit:    "/vidu/ent/v2/text2video",
			vendorQuery:      "/ent/v2/tasks/tid/creations",
			gatewayQuery:     "/vidu/ent/v2/tasks/tid/creations",
		},
	}
	variants := []struct {
		name      string
		upstream  map[string]any
		gateway   bool
		legacyKey bool
	}{
		{"vendor signal", map[string]any{"kind": "vendor"}, false, false},
		{"no signal from an older host", nil, false, false},
		{"new_api signal", map[string]any{"kind": "new_api"}, true, false},
		{"legacy sk- key without a signal", nil, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			plugin, found := generation.Get(tc.key)
			require.True(t, found)
			require.True(t, plugin.Meta.SupportsUpstream(jsplugin.UpstreamKindNewAPI), "%s must declare new_api to be bindable to a New API channel", tc.key)
			call := func(hook string, args ...any) map[string]any {
				value, err := plugin.Engine.Call(t.Context(), hook, args...)
				require.NoError(t, err, hook)
				encoded, err := common.Marshal(value)
				require.NoError(t, err)
				var descriptor map[string]any
				require.NoError(t, common.Unmarshal(encoded, &descriptor))
				return descriptor
			}
			for _, variant := range variants {
				if variant.legacyKey && !tc.legacyKeyHeuristic {
					continue
				}
				t.Run(variant.name, func(t *testing.T) {
					apiKey := tc.vendorKey
					if variant.legacyKey {
						apiKey = "sk-legacy"
					} else if variant.gateway {
						apiKey = "sk-gateway"
					}
					authHeader := apiKey
					if variant.gateway && !variant.legacyKey {
						authHeader = "Bearer " + apiKey
					}
					ctx := map[string]any{"baseUrl": base, "apiKey": apiKey, "authHeader": authHeader, "publicTaskId": "task_pub", "requestHeaders": map[string]any{}, "files": []any{}}
					for key, value := range tc.driver {
						ctx[key] = value
					}
					if variant.upstream != nil {
						ctx["upstream"] = variant.upstream
					}
					wantSubmit, wantQuery := tc.vendorSubmit, tc.vendorQuery
					if variant.gateway {
						wantSubmit, wantQuery = tc.gatewaySubmit, tc.gatewayQuery
					}

					submit := call("buildSubmitRequest", ctx)
					assert.Equal(t, base+wantSubmit, submit["url"])
					headers, _ := submit["headers"].(map[string]any)
					authorization, _ := headers["Authorization"].(string)
					if variant.gateway {
						assert.Equal(t, "Bearer "+apiKey, authorization, "a gateway receives its own token as a Bearer header")
					} else {
						assert.True(t, strings.HasPrefix(authorization, tc.vendorAuthPrefix), "vendor Authorization %q", authorization)
					}

					queryCtx := map[string]any{"taskId": "tid", "publicTaskId": "task_pub", "action": tc.driver["action"], "model": tc.driver["model"], "upstreamModel": tc.driver["upstreamModel"], "baseUrl": base, "apiKey": apiKey, "authHeader": authHeader, "data": nil, "state": nil}
					if variant.upstream != nil {
						queryCtx["upstream"] = variant.upstream
					}
					var query map[string]any
					if plugin.Meta.FetchMode == "batch" {
						query = call("buildBatchQueryRequest", queryCtx, []any{queryCtx})
					} else {
						query = call("buildQueryRequest", queryCtx)
					}
					assert.Equal(t, base+wantQuery, query["url"])

					if tc.content == "" {
						return
					}
					contentCtx := map[string]any{"baseUrl": base, "apiKey": apiKey, "authHeader": authHeader, "artifactKey": "video", "upstreamTaskId": "tid", "data": map[string]any{}, "clientRequest": map[string]any{"method": "GET", "headers": map[string]any{}}}
					if variant.upstream != nil {
						contentCtx["upstream"] = variant.upstream
					}
					assert.Equal(t, base+tc.content, call("buildContentRequest", contentCtx)["url"])
				})
			}
		})
	}

	t.Run("alibaba asks only DashScope for an interleaved image stream", func(t *testing.T) {
		plugin, found := generation.Get("alibaba")
		require.True(t, found)
		for _, variant := range []struct {
			name             string
			upstream         map[string]any
			wantResponseType string
			wantSSEHeader    bool
		}{
			{"vendor", map[string]any{"kind": "vendor"}, "sse", true},
			{"new_api", map[string]any{"kind": "new_api"}, "json", false},
		} {
			t.Run(variant.name, func(t *testing.T) {
				value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
					"baseUrl": base, "apiKey": "key", "authHeader": "key", "publicTaskId": "task_pub", "upstream": variant.upstream,
					"model": "wan2.6-image", "upstreamModel": "wan2.6-image",
					"requestBody": map[string]any{"model": "wan2.6-image", "prompt": "a cat", "metadata": map[string]any{"upstream_mode": "sync", "parameters": map[string]any{"enable_interleave": true}}},
				})
				require.NoError(t, err)
				encoded, err := common.Marshal(value)
				require.NoError(t, err)
				var descriptor struct {
					URL          string            `json:"url"`
					ResponseType string            `json:"responseType"`
					Headers      map[string]string `json:"headers"`
				}
				require.NoError(t, common.Unmarshal(encoded, &descriptor))
				assert.Equal(t, variant.wantResponseType, descriptor.ResponseType, "a gateway native route aggregates the vendor stream and answers with JSON")
				_, hasSSEHeader := descriptor.Headers["X-DashScope-Sse"]
				assert.Equal(t, variant.wantSSEHeader, hasSSEHeader)
			})
		}
	})
}
