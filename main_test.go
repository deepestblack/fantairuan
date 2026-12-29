package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/generated/go/protocol"
	vodconformance "github.com/deepestblack/fantairuan/internal/conformance/vod"
	"github.com/deepestblack/fantairuan/sdk/spider"
)

type fakeRoute struct {
	method    string
	contains  string
	responses []spider.HTTPResponse
	calls     int
}

type fakeHost struct {
	t           *testing.T
	routes      []*fakeRoute
	requests    []spider.HTTPRequest
	secrets     map[string]string
	secretReads []string
	cloudCalls  []spider.CapabilityRequest
	cloudFn     func(spider.CapabilityRequest) (map[string]any, error)
}

func newFakeHost(t *testing.T) *fakeHost {
	t.Helper()
	return &fakeHost{t: t}
}

func (f *fakeHost) route(method, contains string, responses ...spider.HTTPResponse) *fakeHost {
	f.routes = append(f.routes, &fakeRoute{method: method, contains: contains, responses: responses})
	return f
}

func (f *fakeHost) HTTP(_ context.Context, request spider.HTTPRequest) (spider.HTTPResponse, error) {
	copied := request
	copied.Headers = cloneHeaders(request.Headers)
	f.requests = append(f.requests, copied)
	for _, route := range f.routes {
		if route.method != "" && route.method != request.Method {
			continue
		}
		if !strings.Contains(request.URL, route.contains) {
			continue
		}
		index := route.calls
		if index >= len(route.responses) {
			index = len(route.responses) - 1
		}
		route.calls++
		return route.responses[index], nil
	}
	f.t.Errorf("unexpected HTTP request: %s %s", request.Method, request.URL)
	return spider.HTTPResponse{Status: 500, BodyBase64: encodeBody("unexpected request")}, nil
}

func (f *fakeHost) Secret(_ context.Context, field string) (string, error) {
	f.secretReads = append(f.secretReads, field)
	return f.secrets[field], nil
}

func (f *fakeHost) CloudDrive(_ context.Context, request spider.CapabilityRequest) (map[string]any, error) {
	f.cloudCalls = append(f.cloudCalls, request)
	if f.cloudFn == nil {
		return nil, &spider.BusinessError{DomainCode: "UNSUPPORTED_CAPABILITY", Message: "cloud drive not configured"}
	}
	return f.cloudFn(request)
}

func encodeBody(body string) string {
	return base64.StdEncoding.EncodeToString([]byte(body))
}

func cloneHeaders(headers map[string]string) map[string]string {
	if headers == nil {
		return nil
	}
	copied := make(map[string]string, len(headers))
	for key, value := range headers {
		copied[key] = value
	}
	return copied
}

func jsonResponse(body string) spider.HTTPResponse {
	return spider.HTTPResponse{Status: 200, BodyBase64: encodeBody(body)}
}

func htmlResponse(body string) spider.HTTPResponse {
	return spider.HTTPResponse{Status: 200, BodyBase64: encodeBody(body)}
}

func statusResponse(status int, body string) spider.HTTPResponse {
	return spider.HTTPResponse{Status: status, BodyBase64: encodeBody(body)}
}

func newTestPlugin() *vodPlugin {
	return newVodPlugin()
}

func configureSource(t *testing.T, ctx context.Context, plugin *vodPlugin, sourceID, definitionID string, config map[string]any) spider.SourceInfo {
	t.Helper()
	info, err := plugin.SourceConfigure(ctx, spider.Request[spider.SourceConfigureInput]{
		Params: spider.Params[spider.SourceConfigureInput]{
			Context: spider.RequestContext{SourceID: sourceID},
			Input:   spider.SourceConfigureInput{SourceDefinitionID: definitionID, Config: config},
		},
	})
	if err != nil {
		t.Fatalf("configure %s/%s: %v", sourceID, definitionID, err)
	}
	return info
}

func codeOf(err error) string {
	var businessErr *spider.BusinessError
	if errors.As(err, &businessErr) {
		return businessErr.DomainCode
	}
	return ""
}

const (
	testSourceA = "instance-a"
	testSourceB = "instance-b"
)

func TestDefinitionsAndDescriptor(t *testing.T) {
	expected := []struct {
		id   string
		name string
	}{
		{"fantairuan-wogg", "👽玩偶哥哥┃4K弹幕"},
		{"fantairuan-guangying", "🌞光影┃不卡"},
		{"fantairuan-libo", "🌟立播┃不卡"},
		{"fantairuan-guazi", "👀瓜子┃不卡"},
		{"fantairuan-bite", "🍄比特┃不卡"},
		{"fantairuan-huasheng", "🥜花生┃不卡"},
		{"fantairuan-nuomi", "🍓糯米┃秒播"},
		{"fantairuan-wencai", "💮文采┃秒播"},
		{"fantairuan-nailao", "🧀奶酪┃秒播"},
		{"fantairuan-rebo", "📺热播┃多线"},
		{"fantairuan-fengyun", "☁️风云┃多线"},
		{"fantairuan-pidan", "🏝皮蛋┃多线"},
		{"fantairuan-hanju", "🐱韩迷┃外剧"},
		{"fantairuan-yuemi", "🦊粤迷┃港剧"},
		{"fantairuan-bili", "🅱哔哔合集┃弹幕"},
		{"fantairuan-zpan", "🎈盘搜┃四盘"},
		{"fantairuan-jpan", "🦋易搜┃四盘"},
		{"fantairuan-ypanso", "🐌盘她┃夸父"},
		{"fantairuan-bpanso", "🐞盘他┃嘟嘟"},
		{"fantairuan-seed", "💡聚剧┃四盘"},
		{"fantairuan-huya", "🐯虎牙┃直播"},
		{"fantairuan-douyu", "🐟斗鱼┃直播"},
	}
	if len(vodSourceDefinitions) != len(expected) || len(expected) != 22 {
		t.Fatalf("definitions = %d, want 22", len(vodSourceDefinitions))
	}
	seenIDs := make(map[string]bool, len(expected))
	seenNames := make(map[string]bool, len(expected))
	for index, definition := range vodSourceDefinitions {
		want := expected[index]
		if definition.ID != want.id || definition.Name != want.name {
			t.Fatalf("definition %d = %s/%s, want %s/%s", index, definition.ID, definition.Name, want.id, want.name)
		}
		if seenIDs[definition.ID] || seenNames[definition.Name] {
			t.Fatalf("duplicate definition: %+v", definition)
		}
		seenIDs[definition.ID] = true
		seenNames[definition.Name] = true
		if len(definition.Capabilities) == 0 {
			t.Fatalf("definition %s has no capabilities", definition.ID)
		}
	}
	for _, removed := range []string{
		"fantairuan-jumi", "fantairuan-aidj", "fantairuan-mdrive", "fantairuan-kousou",
		"fantairuan-uc", "fantairuan-dm84", "fantairuan-cc", "fantairuan-changzhang",
		"fantairuan-jianpian", "fantairuan-xin6v",
	} {
		if _, ok := sourceDefinitionByID(removed); ok {
			t.Fatalf("removed definition %s still exists", removed)
		}
	}
	if _, ok := sourceDefinitionByID("fantairuan-vod"); ok {
		t.Fatal("legacy aggregated definition fantairuan-vod must not exist")
	}

	descriptor := pluginDescriptor()
	if descriptor.Vod == nil || len(descriptor.Vod.SourceDefinitions) != 22 {
		t.Fatalf("descriptor vod = %+v", descriptor.Vod)
	}
	for index, definition := range descriptor.Vod.SourceDefinitions {
		source := vodSourceDefinitions[index]
		if definition.Id != source.ID || definition.Name != source.Name {
			t.Fatalf("descriptor definition %d = %+v, want %s/%s", index, definition, source.ID, source.Name)
		}
		if definition.Search.Supported != source.hasCapability("search") {
			t.Fatalf("definition %s search supported = %v", definition.Id, definition.Search.Supported)
		}
		if len(definition.Capabilities) != len(source.Capabilities) {
			t.Fatalf("definition %s capabilities = %v, want %v", definition.Id, definition.Capabilities, source.Capabilities)
		}
		for capIndex, capability := range definition.Capabilities {
			if string(capability) != source.Capabilities[capIndex] {
				t.Fatalf("definition %s capability %d = %s, want %s", definition.Id, capIndex, capability, source.Capabilities[capIndex])
			}
		}
	}
}

func TestUnsupportedCapabilities(t *testing.T) {
	plugin := newTestPlugin()
	configureSource(t, context.Background(), plugin, "wogg", "fantairuan-wogg", nil)

	ctx := context.Background()
	if _, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "guazi"}},
	}); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("unconfigured home error = %v", err)
	}

	if _, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "wogg"},
			Input:   spider.PlaybackGetSourcesInput{MediaExternalID: "fantairuan-wogg:1"},
		},
	}); codeOf(err) != "UNSUPPORTED_CAPABILITY" {
		t.Fatalf("wogg play_sources error = %v", err)
	}
	if _, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "wogg"},
			Input:   spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{Kind: "sniff_page"}},
		},
	}); codeOf(err) != "UNSUPPORTED_CAPABILITY" {
		t.Fatalf("wogg resolve error = %v", err)
	}
	if _, err := plugin.CatalogGetFilters(ctx, spider.Request[spider.CatalogGetFiltersInput]{}); codeOf(err) != "UNSUPPORTED_CAPABILITY" {
		t.Fatalf("filters error = %v", err)
	}
	if _, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "missing"}},
	}); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("missing source error = %v", err)
	}
	if _, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "wogg"},
			Input:   spider.CatalogGetContentInput{CategoryExternalID: "fantairuan-wogg:999"},
		},
	}); codeOf(err) != "INVALID_ARGUMENT" {
		t.Fatalf("unknown category error = %v", err)
	}
}

func TestAvailableDefinitionsConfigure(t *testing.T) {
	plugin := newTestPlugin()
	ctx := context.Background()
	for _, definition := range vodSourceDefinitions {
		info := configureSource(t, ctx, plugin, definition.ID, definition.ID, nil)
		if info.SourceID != definition.ID || info.SourceDefinitionID != definition.ID ||
			info.Name != definition.Name || info.BaseURL != definition.BaseURL ||
			info.EpisodeLoading != "eager" ||
			info.Search.Supported != definition.hasCapability("search") ||
			len(info.Capabilities) != len(definition.Capabilities) {
			t.Fatalf("configure %s = %+v", definition.ID, info)
		}
		for index, capability := range info.Capabilities {
			if capability != definition.Capabilities[index] {
				t.Fatalf("configure %s capability = %s, want %s", definition.ID, capability, definition.Capabilities[index])
			}
		}
	}
}

func TestNetdiskSourceKeepsCapabilityBoundary(t *testing.T) {
	plugin := newTestPlugin()
	info := configureSource(t, context.Background(), plugin, "zpan", "fantairuan-zpan", nil)
	if len(info.Capabilities) != 2 || info.Capabilities[0] != "search" ||
		info.Capabilities[1] != "detail" || !info.Search.Supported {
		t.Fatalf("netdisk info = %+v", info)
	}
	ctx := context.Background()
	if _, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "zpan"}},
	}); codeOf(err) != "UNSUPPORTED_CAPABILITY" {
		t.Fatalf("netdisk home error = %v", err)
	}
	if _, err := plugin.CatalogGetCategories(ctx, spider.Request[spider.CatalogGetCategoriesInput]{
		Params: spider.Params[spider.CatalogGetCategoriesInput]{Context: spider.RequestContext{SourceID: "zpan"}},
	}); codeOf(err) != "UNSUPPORTED_CAPABILITY" {
		t.Fatalf("netdisk categories error = %v", err)
	}
}

func TestManifestMatchesPlugin(t *testing.T) {
	vodconformance.ValidateManifestFile(t, "manifest.json")
	raw, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifestHead struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &manifestHead); err != nil {
		t.Fatalf("decode manifest version: %v", err)
	}
	if manifestHead.Name != pluginMetadata().Name {
		t.Fatalf("manifest name = %q, want %q", manifestHead.Name, pluginMetadata().Name)
	}
	if manifestHead.Version != pluginVersion {
		t.Fatalf("manifest version = %q, want %q", manifestHead.Version, pluginVersion)
	}
	var stored protocol.PluginDescriptor
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if !reflect.DeepEqual(stored, pluginDescriptor()) {
		storedJSON, _ := json.Marshal(stored)
		descriptorJSON, _ := json.Marshal(pluginDescriptor())
		t.Fatalf("manifest descriptor != Describe()\nmanifest: %s\nplugin: %s", storedJSON, descriptorJSON)
	}
}

func TestSourceConfigureIsolationAndSecrets(t *testing.T) {
	hostA := newFakeHost(t).route("GET", "apibfzy.com", jsonResponse(`{"code":1,"total":1,"pagecount":1,"list":[{"vod_id":1,"vod_name":"A片","vod_play_url":""}]}`))
	hostA.secrets = map[string]string{"cookie": "test-cookie-a"}
	hostB := newFakeHost(t).route("GET", "api.dyttcj.com", jsonResponse(`{"code":1,"total":1,"pagecount":1,"list":[{"vod_id":2,"vod_name":"B片","vod_play_url":""}]}`))
	hostB.secrets = map[string]string{"cookie": "test-cookie-b"}

	plugin := newTestPlugin()
	ctxA := spider.WithCapabilities(context.Background(), hostA)
	ctxB := spider.WithCapabilities(context.Background(), hostB)
	configA := map[string]any{
		"cookie":     "from-config",
		"timeout_ms": float64(12000),
		"user_agent": "TestAgent/1.0",
	}
	info := configureSource(t, ctxA, plugin, testSourceA, "fantairuan-guangying", configA)
	if info.SourceID != testSourceA || info.SourceDefinitionID != "fantairuan-guangying" || !info.Search.Supported || len(info.Capabilities) != 6 {
		t.Fatalf("info = %+v", info)
	}
	configureSource(t, ctxB, plugin, testSourceB, "fantairuan-nailao", nil)

	plugin.mu.RLock()
	stateA := plugin.state[testSourceA]
	plugin.mu.RUnlock()
	if stateA.cookie != "test-cookie-a" || stateA.timeoutMs != 12000 || stateA.userAgent != "TestAgent/1.0" {
		t.Fatalf("stateA = %+v", stateA)
	}
	if len(hostA.secretReads) == 0 || hostA.secretReads[len(hostA.secretReads)-1] != "cookie" {
		t.Fatalf("secret reads = %v", hostA.secretReads)
	}

	configureSource(t, ctxA, plugin, testSourceA, "fantairuan-guangying", configA)
	plugin.mu.RLock()
	reconfigured := plugin.state[testSourceA]
	plugin.mu.RUnlock()
	if reconfigured != stateA {
		t.Fatalf("reconfigure changed state: %+v vs %+v", reconfigured, stateA)
	}

	result, err := plugin.Search(ctxA, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: testSourceA},
			Input:   spider.SearchInput{Keyword: "alpha"},
		},
	})
	if err != nil || len(result.Items) != 1 || result.Items[0].Title != "A片" {
		t.Fatalf("search A = %+v err=%v", result, err)
	}
	result, err = plugin.Search(ctxB, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: testSourceB},
			Input:   spider.SearchInput{Keyword: "beta"},
		},
	})
	if err != nil || len(result.Items) != 1 || result.Items[0].Title != "B片" {
		t.Fatalf("search B = %+v err=%v", result, err)
	}
	if len(hostA.requests) != 1 || len(hostB.requests) != 1 {
		t.Fatalf("requests A=%d B=%d", len(hostA.requests), len(hostB.requests))
	}
	requestA := hostA.requests[0]
	if requestA.Headers["Cookie"] != "test-cookie-a" || requestA.Headers["User-Agent"] != "TestAgent/1.0" || requestA.TimeoutMs != 12000 {
		t.Fatalf("request A = %+v", requestA)
	}
	if strings.Contains(requestA.Headers["Cookie"], "config") || strings.Contains(requestA.Headers["Cookie"], "2rqldq4j") {
		t.Fatalf("config cookie leaked into request: %+v", requestA.Headers)
	}
	requestB := hostB.requests[0]
	if requestB.Headers["Cookie"] != "test-cookie-b" || requestB.Headers["User-Agent"] != browserUserAgent {
		t.Fatalf("request B = %+v", requestB)
	}

	hostErr := newFakeHost(t).route("GET", "apibfzy.com", statusResponse(403, "forbidden"))
	hostErr.secrets = map[string]string{"cookie": "secret-cookie-xyz"}
	ctxErr := spider.WithCapabilities(context.Background(), hostErr)
	configureSource(t, ctxErr, plugin, "inst-err", "fantairuan-guangying", map[string]any{"cookie": "config-cookie-xyz"})
	_, err = plugin.Search(ctxErr, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "inst-err"},
			Input:   spider.SearchInput{Keyword: "x"},
		},
	})
	if codeOf(err) != "AUTHENTICATION_REQUIRED" {
		t.Fatalf("403 error = %v", err)
	}
	if strings.Contains(err.Error(), "secret-cookie-xyz") || strings.Contains(err.Error(), "config-cookie-xyz") {
		t.Fatalf("cookie leaked into error: %v", err)
	}

	released, err := plugin.SourceRelease(context.Background(), spider.Request[spider.SourceReleaseInput]{
		Params: spider.Params[spider.SourceReleaseInput]{Context: spider.RequestContext{SourceID: testSourceA}},
	})
	if err != nil || !released.Released {
		t.Fatalf("release = %+v err=%v", released, err)
	}
	if _, err := plugin.Search(ctxA, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: testSourceA},
			Input:   spider.SearchInput{Keyword: "alpha"},
		},
	}); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("released source error = %v", err)
	}
	if _, err := plugin.Search(ctxB, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: testSourceB},
			Input:   spider.SearchInput{Keyword: "beta"},
		},
	}); err != nil {
		t.Fatalf("other source affected by release: %v", err)
	}

	if _, err := plugin.SourceConfigure(context.Background(), spider.Request[spider.SourceConfigureInput]{
		Params: spider.Params[spider.SourceConfigureInput]{
			Context: spider.RequestContext{SourceID: "bad"},
			Input:   spider.SourceConfigureInput{SourceDefinitionID: "fantairuan-vod"},
		},
	}); codeOf(err) != "INVALID_ARGUMENT" {
		t.Fatalf("legacy definition error = %v", err)
	}
	if _, err := plugin.SourceConfigure(context.Background(), spider.Request[spider.SourceConfigureInput]{
		Params: spider.Params[spider.SourceConfigureInput]{
			Context: spider.RequestContext{},
			Input:   spider.SourceConfigureInput{SourceDefinitionID: "fantairuan-guangying"},
		},
	}); codeOf(err) != "INVALID_ARGUMENT" {
		t.Fatalf("empty source scope error = %v", err)
	}
	if _, err := plugin.SourceConfigure(context.Background(), spider.Request[spider.SourceConfigureInput]{
		Params: spider.Params[spider.SourceConfigureInput]{
			Context: spider.RequestContext{SourceID: "bad-config"},
			Input:   spider.SourceConfigureInput{SourceDefinitionID: "fantairuan-guangying", Config: map[string]any{"timeout_ms": "not-a-number"}},
		},
	}); codeOf(err) != "INVALID_ARGUMENT" {
		t.Fatalf("bad config error = %v", err)
	}
}

func TestSourceConfigureSlowSourceMinimumTimeout(t *testing.T) {
	host := newFakeHost(t).route("GET", "apibfzy.com", jsonResponse(`{"code":1,"total":0,"pagecount":0,"list":[]}`))
	plugin := newTestPlugin()
	ctx := spider.WithCapabilities(context.Background(), host)

	configureSource(t, ctx, plugin, "slow", "fantairuan-guangying", nil)
	plugin.mu.RLock()
	got := plugin.state["slow"].timeoutMs
	plugin.mu.RUnlock()
	if got != 40000 {
		t.Fatalf("default timeout for slow source = %d, want 40000", got)
	}

	configureSource(t, ctx, plugin, "fast-override", "fantairuan-guangying", map[string]any{"timeout_ms": float64(12000)})
	plugin.mu.RLock()
	got = plugin.state["fast-override"].timeoutMs
	plugin.mu.RUnlock()
	if got != 12000 {
		t.Fatalf("explicit timeout for slow source = %d, want 12000", got)
	}
}

func TestNormalizedMediaKind(t *testing.T) {
	cases := map[spider.MediaKind]spider.MediaKind{
		"":                          spider.MediaKindOther,
		"vod":                       spider.MediaKindOther,
		"电影":                        spider.MediaKindMovie,
		"电视剧":                       spider.MediaKindSeries,
		"动漫":                        spider.MediaKindAnime,
		"综艺":                        spider.MediaKindVariety,
		"纪录片":                       spider.MediaKindDocumentary,
		spider.MediaKindSeries:      spider.MediaKindSeries,
		spider.MediaKind("unknown"): spider.MediaKindOther,
	}
	for input, want := range cases {
		if got := normalizedMediaKind(input); got != want {
			t.Fatalf("normalizedMediaKind(%q) = %q, want %q", input, got, want)
		}
	}
	home := spider.HomeResult{Sections: []spider.HomeSection{{
		MediaItems: []spider.MediaItem{{Kind: "vod"}, {Kind: spider.MediaKindMovie}},
	}}}
	normalizeHomeResult(&home)
	if home.Sections[0].MediaItems[0].Kind != spider.MediaKindOther ||
		home.Sections[0].MediaItems[1].Kind != spider.MediaKindMovie {
		t.Fatalf("normalized home kinds = %v", home.Sections[0].MediaItems)
	}
}

func TestNormalizeMediaItemDropsEmptyLists(t *testing.T) {
	year := 1700
	items := []spider.MediaItem{{
		Kind:   "vod",
		Year:   &year,
		Area:   []string{" ", ""},
		Genres: []string{"", " 动作 "},
	}}
	normalizeMediaItems(items)
	item := items[0]
	if item.Kind != spider.MediaKindOther {
		t.Fatalf("kind = %q, want other", item.Kind)
	}
	if item.Year != nil {
		t.Fatalf("year = %d, want dropped invalid year", *item.Year)
	}
	if len(item.Area) != 0 {
		t.Fatalf("area = %v, want empty", item.Area)
	}
	if len(item.Genres) != 1 || item.Genres[0] != "动作" {
		t.Fatalf("genres = %v, want [动作]", item.Genres)
	}
}

func TestMacCMSFlowPaginationAndResolve(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "wd=", jsonResponse(`{"code":1,"total":1,"pagecount":1,"list":[{"vod_id":301,"vod_name":"战狼 2","vod_pic":"https://img.example.com/w.jpg","vod_remarks":"HD","vod_type_name":"动作片","vod_year":2017,"vod_play_url":"第1集$https://cdn.example.com/w.m3u8"}]}`))
	host.route("GET", "ac=detail&pg=1&t=1",
		jsonResponse(`{"code":1,"total":42,"pagecount":3,"list":[{"vod_id":101,"vod_name":"流浪地球","vod_type_name":"电影片","vod_remarks":"高清","vod_pic":"https://img.example.com/1.jpg","vod_play_url":"第1集$https://cdn.example.com/a.m3u8"}]}`),
	)
	host.route("GET", "ac=detail&pg=2&t=1",
		jsonResponse(`{"code":1,"total":42,"pagecount":3,"list":[{"vod_id":102,"vod_name":"第二页","vod_type_name":"电影片"}]}`),
	)
	host.route("GET", "ac=detail&pg=3&t=1",
		jsonResponse(`{"code":1,"total":42,"pagecount":3,"list":[{"vod_id":103,"vod_name":"第三页","vod_type_name":"电影片"}]}`),
	)
	host.route("GET", "ids=101", jsonResponse(`{"code":1,"list":[{"vod_id":101,"vod_name":"流浪地球","vod_type_name":"电影片","vod_pic":"https://img.example.com/1.jpg","vod_content":"剧情简介","vod_play_from":"线路A$$$线路B","vod_play_url":"第1集$https://cdn.example.com/a.m3u8#第2集$https://cdn.example.com/b.mp4#坏链接$https://example.com/page$$$第2集$https://cdn.example.com/c.m3u8"}]}`))
	host.route("GET", "ids=102", jsonResponse(`{"code":1,"list":[{"vod_id":102,"vod_name":"没有直链","vod_type_name":"电影片","vod_play_from":"线路A","vod_play_url":"第1集$https://example.com/watch/1"}]}`))
	host.route("GET", "ac=list", jsonResponse(`{"code":1,"class":[{"type_id":1,"type_name":"电影片"},{"type_id":2,"type_name":"连续剧"},{"type_id":0,"type_name":"忽略"}]}`))
	host.route("GET", "ac=detail&pg=1", jsonResponse(`{"code":1,"total":1,"pagecount":1,"list":[{"vod_id":101,"vod_name":"流浪地球","vod_type_name":"电影片","vod_pic":"https://img.example.com/1.jpg","vod_remarks":"高清"}]}`))

	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "gy", "fantairuan-guangying", map[string]any{})

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "gy"}},
	})
	if err != nil || len(home.Sections) != 2 {
		t.Fatalf("home = %+v err=%v", home, err)
	}
	if len(home.Sections[0].MediaItems) != 1 || home.Sections[0].MediaItems[0].Title != "流浪地球" {
		t.Fatalf("home media = %+v", home.Sections[0])
	}
	if len(home.Sections[1].Categories) != 2 || home.Sections[1].Categories[0].ExternalID != "fantairuan-guangying:1" {
		t.Fatalf("home categories = %+v", home.Sections[1])
	}

	categories, err := plugin.CatalogGetCategories(ctx, spider.Request[spider.CatalogGetCategoriesInput]{
		Params: spider.Params[spider.CatalogGetCategoriesInput]{Context: spider.RequestContext{SourceID: "gy"}},
	})
	if err != nil || len(categories) != 2 || categories[1].Name != "连续剧" {
		t.Fatalf("categories = %+v err=%v", categories, err)
	}

	for _, testCase := range []struct {
		page     string
		wantName string
	}{{"", "流浪地球"}, {"2", "第二页"}, {"3", "第三页"}} {
		page, wantName := testCase.page, testCase.wantName
		result, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
			Params: spider.Params[spider.CatalogGetContentInput]{
				Context: spider.RequestContext{SourceID: "gy"},
				Input: spider.CatalogGetContentInput{
					CategoryExternalID: "fantairuan-guangying:1",
					PageRequest:        spider.PageRequest{Cursor: page},
				},
			},
		})
		if err != nil || len(result.Items) != 1 || result.Items[0].Title != wantName {
			t.Fatalf("catalog page %q = %+v err=%v", page, result, err)
		}
		switch page {
		case "":
			if !result.HasMore || result.NextCursor != "2" || result.Total == nil || *result.Total != 42 {
				t.Fatalf("catalog page 1 pagination = %+v", result)
			}
		case "2":
			if !result.HasMore || result.NextCursor != "3" {
				t.Fatalf("catalog page 2 pagination = %+v", result)
			}
		case "3":
			if result.HasMore || result.NextCursor != "" {
				t.Fatalf("catalog page 3 pagination = %+v", result)
			}
		}
	}
	var catalogURL string
	for _, request := range host.requests {
		if strings.Contains(request.URL, "t=1") {
			catalogURL = request.URL
			break
		}
	}
	if parsed, err := url.Parse(catalogURL); err != nil || parsed.Query().Get("pg") != "1" || parsed.Query().Get("t") != "1" {
		t.Fatalf("catalog URL = %q err=%v", catalogURL, err)
	}

	search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "gy"},
			Input:   spider.SearchInput{Keyword: " 战狼   2 "},
		},
	})
	if err != nil || len(search.Items) != 1 || search.Items[0].Title != "战狼 2" {
		t.Fatalf("search = %+v err=%v", search, err)
	}
	if search.Items[0].ExternalID != "fantairuan-guangying:301" || search.Items[0].CoverURL != "https://img.example.com/w.jpg" {
		t.Fatalf("search item = %+v", search.Items[0])
	}
	var searchURL string
	for _, request := range host.requests {
		if strings.Contains(request.URL, "wd=") {
			searchURL = request.URL
		}
	}
	if parsed, err := url.Parse(searchURL); err != nil || parsed.Query().Get("wd") != "战狼 2" || parsed.Query().Get("pg") != "1" {
		t.Fatalf("search URL = %q err=%v", searchURL, err)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "gy"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-guangying:101"},
		},
	})
	if err != nil || detail.Media.Title != "流浪地球" || len(detail.EpisodeGroups) != 2 {
		t.Fatalf("detail = %+v err=%v", detail, err)
	}
	groupA := detail.EpisodeGroups[0]
	if groupA.Name != "线路A" || len(groupA.Episodes) != 2 {
		t.Fatalf("group A = %+v", groupA)
	}
	if groupA.Episodes[0].Name != "第1集" || groupA.Episodes[1].Name != "第2集" {
		t.Fatalf("group A episodes = %+v", groupA.Episodes)
	}
	groupB := detail.EpisodeGroups[1]
	if groupB.Name != "线路B" || len(groupB.Episodes) != 1 {
		t.Fatalf("group B = %+v", groupB)
	}
	if len(groupA.ExternalID) > 256 || len(groupA.Episodes[0].ExternalID) > 256 || len(groupA.Episodes[0].Resource.ID) > 256 {
		t.Fatalf("episode IDs exceed schema limit: %+v", groupA.Episodes[0])
	}

	beforeResolve := countRequests(host, "ids=101")
	playSources, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "gy"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        "fantairuan-guangying:101",
				EpisodeGroupExternalID: "fantairuan-guangying:101:1",
			},
		},
	})
	if err != nil || playSources.Name != "线路B" || len(playSources.Episodes) != 1 {
		t.Fatalf("play sources = %+v err=%v", playSources, err)
	}
	if countRequests(host, "ids=101") != beforeResolve+1 {
		t.Fatalf("play_sources did not re-request upstream")
	}
	if _, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "gy"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        "fantairuan-guangying:101",
				EpisodeGroupExternalID: "missing",
			},
		},
	}); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("missing group error = %v", err)
	}

	beforeResolve = countRequests(host, "ids=101")
	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "gy"},
			Input:   spider.PlaybackResolveInput{ResourceRef: groupA.Episodes[1].Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 {
		t.Fatalf("resolve = %+v err=%v", resolved, err)
	}
	candidate := resolved.Candidates[0]
	if candidate.URL != "https://cdn.example.com/b.mp4" || candidate.Delivery != "direct" || candidate.Protocol != "progressive" || candidate.Container != "mp4" || candidate.MIMEType != "video/mp4" {
		t.Fatalf("candidate = %+v", candidate)
	}
	if candidate.Headers["Referer"] != "https://apibfzy.com/" || candidate.Headers["User-Agent"] != browserUserAgent {
		t.Fatalf("candidate headers = %+v", candidate.Headers)
	}
	if countRequests(host, "ids=101") != beforeResolve+1 {
		t.Fatalf("resolve did not re-request upstream")
	}
	if _, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "gy"},
			Input:   spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{Kind: "spider_play_id", ExternalID: "fantairuan-guangying:101:9:1"}},
		},
	}); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("out of range line error = %v", err)
	}

	detail, err = plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "gy"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-guangying:102"},
		},
	})
	if err != nil || detail.EpisodeGroups == nil || len(detail.EpisodeGroups) != 0 {
		t.Fatalf("non-direct detail = %+v err=%v", detail, err)
	}
	if _, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "gy"},
			Input:   spider.PlaybackGetSourcesInput{MediaExternalID: "fantairuan-guangying:102"},
		},
	}); codeOf(err) != "FILE_NOT_PLAYABLE" {
		t.Fatalf("non-direct play_sources error = %v", err)
	}
}

func countRequests(host *fakeHost, contains string) int {
	count := 0
	for _, request := range host.requests {
		if strings.Contains(request.URL, contains) {
			count++
		}
	}
	return count
}

func TestMacCMSLongIDsPrefixAndErrors(t *testing.T) {
	longURL := "https://cdn.example.com/" + strings.Repeat("a", 400) + ".m3u8"
	host := newFakeHost(t)
	host.route("GET", "ids=201", jsonResponse(`{"code":1,"list":[{"vod_id":201,"vod_name":"长链接","vod_type_name":"电影片","vod_play_from":"线路1","vod_play_url":"第1集$`+longURL+`"}]}`))
	host.route("GET", "ac=list", jsonResponse("\xef\xbb\xbf<html>debug</html>{\"code\":1,\"class\":[{\"type_id\":7,\"type_name\":\"短剧\"}]}"))
	host.route("GET", "ac=detail&pg=1", htmlResponse(`<html>not json</html>`), jsonResponse(`{"code":0,"msg":"拒绝请求"}`))

	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "gy", "fantairuan-guangying", nil)

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "gy"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-guangying:201"},
		},
	})
	if err != nil || len(detail.EpisodeGroups) != 1 || len(detail.EpisodeGroups[0].Episodes) != 1 {
		t.Fatalf("long detail = %+v err=%v", detail, err)
	}
	if len(detail.Media.ExternalID) > 256 || len(detail.EpisodeGroups[0].ExternalID) > 256 {
		t.Fatalf("long media IDs exceed limit: %+v", detail)
	}
	episode := detail.EpisodeGroups[0].Episodes[0]
	if len(episode.ExternalID) > 256 || len(episode.Resource.ID) > 256 || len(episode.Resource.ExternalID) > 256 {
		t.Fatalf("long episode IDs exceed limit: %+v", episode.Resource)
	}
	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "gy"},
			Input:   spider.PlaybackResolveInput{ResourceRef: episode.Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 || resolved.Candidates[0].URL != longURL {
		t.Fatalf("long resolve = %+v err=%v", resolved, err)
	}

	categories, err := plugin.CatalogGetCategories(ctx, spider.Request[spider.CatalogGetCategoriesInput]{
		Params: spider.Params[spider.CatalogGetCategoriesInput]{Context: spider.RequestContext{SourceID: "gy"}},
	})
	if err != nil || len(categories) != 1 || categories[0].Name != "短剧" || categories[0].ExternalID != "fantairuan-guangying:7" {
		t.Fatalf("BOM/prefix categories = %+v err=%v", categories, err)
	}

	if _, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "gy"}},
	}); codeOf(err) != "PARSE_ERROR" {
		t.Fatalf("malformed JSON error = %v", err)
	}
	if _, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "gy"}},
	}); codeOf(err) != "PROVIDER_UNAVAILABLE" {
		t.Fatalf("upstream code 0 error = %v", err)
	}
}
