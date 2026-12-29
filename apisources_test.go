package main

import (
	"context"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func TestHuyaSearchParsing(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "search.cdn.huya.com", jsonResponse(`{
		"response":{
			"1":{"docs":[{"profileRoom":"123","roomName":"虎牙直播间","nick":"主播甲","gameFullName":"英雄联盟","introduction":"直播简介","screenshot":"https://img.example.com/live.jpg"}],"numFound":"100"},
			"3":{"docs":[{"room_id":"123","roomName":"重复直播间"}],"numFound":"0"},
			"122":{"docs":[
				{"vid":"456","title":"虎牙视频","user_nickname":"UP主","cover":"https://img.example.com/v.jpg","url":"https://v.huya.com/play/456"}
			],"numFound":"20"}
		}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "huya", "fantairuan-huya", nil)

	result, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "huya"},
			Input:   spider.SearchInput{Keyword: "游戏"},
		},
	})
	if err != nil || len(result.Items) != 1 {
		t.Fatalf("huya search = %+v err=%v", result, err)
	}
	live := result.Items[0]
	if live.ExternalID != "fantairuan-huya:live:123" || live.Title != "虎牙直播间" ||
		live.Subtitle != "英雄联盟" ||
		live.CoverURL != "https://img.example.com/live.jpg" || live.Summary != "直播简介" {
		t.Fatalf("huya live = %+v", live)
	}
	if result.Total == nil || *result.Total != 100 || !result.HasMore || result.NextCursor != "2" {
		t.Fatalf("huya pagination = %+v", result)
	}
	if !strings.Contains(host.requests[0].URL, "q=%E6%B8%B8%E6%88%8F") ||
		!strings.Contains(host.requests[0].URL, "start=0") ||
		host.requests[0].Headers["Referer"] != "https://www.huya.com/" {
		t.Fatalf("huya request = %+v", host.requests[0])
	}
}

func TestDouyuSearchParsing(t *testing.T) {
	host := newFakeHost(t)
	host.route("POST", "m.douyu.com/api/search/liveRoom", jsonResponse(`{
		"error":0,
		"data":{"list":[
			{"roomId":123,"roomName":"斗鱼直播间","roomSrc":"https://img.example.com/d.jpg","nickname":"主播乙","hn":"1.2万","cateName":"英雄联盟"},
			{"roomId":123,"roomName":"重复直播间"},
			{"roomId":0,"roomName":"无效直播间"}
		]}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "douyu", "fantairuan-douyu", nil)

	result, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "douyu"},
			Input:   spider.SearchInput{Keyword: "视频"},
		},
	})
	if err != nil || len(result.Items) != 1 {
		t.Fatalf("douyu search = %+v err=%v", result, err)
	}
	item := result.Items[0]
	if item.ExternalID != "fantairuan-douyu:live:123" || item.Title != "斗鱼直播间" ||
		item.Subtitle != "主播乙 · 英雄联盟" || item.Summary != "热度 1.2万" ||
		item.CoverURL != "https://img.example.com/d.jpg" {
		t.Fatalf("douyu item = %+v", item)
	}
	if result.Total != nil || result.HasMore || result.NextCursor != "" {
		t.Fatalf("douyu pagination = %+v", result)
	}
	request := host.requests[0]
	body, decodeErr := base64.StdEncoding.DecodeString(request.BodyBase64)
	if request.Method != "POST" || decodeErr != nil ||
		!strings.Contains(request.URL, "/api/search/liveRoom") ||
		!strings.Contains(string(body), "sk=%E8%A7%86%E9%A2%91") ||
		!strings.Contains(string(body), "limit=20") ||
		!strings.Contains(string(body), "offset=0") {
		t.Fatalf("douyu request = %+v body=%s", request, body)
	}
}

func TestBilibiliFullFlowAndCookieIsolation(t *testing.T) {
	host := newFakeHost(t)
	b3, b4 := "b3fixture", "b4fixture"
	cookieSecret := strings.Join([]string{"SESSDATA", "fixture-cookie"}, "=")
	host.secrets = map[string]string{"cookie": cookieSecret}
	host.route("GET", "api.bilibili.com/x/frontend/finger/spi", jsonResponse(
		`{"data":{"b_3":"`+b3+`","b_4":"`+b4+`"}}`,
	))
	host.route("GET", "api.bilibili.com/x/web-interface/popular", jsonResponse(`{
		"code":0,
		"data":{"list":[{"bvid":"BV1pop","title":"热门视频","pic":"//i0.hdslb.com/a.jpg","desc":"热门简介","duration":123,"tname":"知识","owner":{"name":"UP甲"}}]}
	}`))
	host.route("GET", "api.bilibili.com/x/web-interface/search/type", jsonResponse(`{
		"code":0,
		"data":{"numResults":10,"numPages":3,"result":[
			{"bvid":"BV1search","title":"<em class=\"keyword\">搜索</em>视频","pic":"//i0.hdslb.com/s.jpg","duration":"01:02","author":"UP乙","description":"搜索简介","typename":"科技"}
		]}
	}`))
	host.route("GET", "api.bilibili.com/x/web-interface/view", jsonResponse(`{
		"code":0,
		"data":{"bvid":"BV1search","title":"详情标题","pic":"https://i0.hdslb.com/v.jpg","desc":"详情简介","tname":"科技","owner":{"name":"UP乙"},
			"pages":[{"cid":2001,"page":1,"part":"第一P","duration":60},{"cid":2002,"page":2,"part":"第二P","duration":60}]}
	}`))
	host.route("GET", "api.bilibili.com/x/player/playurl", jsonResponse(`{
		"code":0,"data":{"durl":[{"url":"https://cdn.example.com/bili.m3u8?token=abc"}]}
	}`))

	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "bili", "fantairuan-bili", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "bili"}},
	})
	if err != nil || len(home.Sections) != 1 || len(home.Sections[0].MediaItems) != 1 {
		t.Fatalf("bili home = %+v err=%v", home, err)
	}
	if item := home.Sections[0].MediaItems[0]; item.ExternalID != "fantairuan-bili:BV1pop" ||
		item.Title != "热门视频" || item.CoverURL != "https://i0.hdslb.com/a.jpg" {
		t.Fatalf("bili home item = %+v", item)
	}

	search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "bili"},
			Input:   spider.SearchInput{Keyword: "搜索"},
		},
	})
	if err != nil || len(search.Items) != 1 {
		t.Fatalf("bili search = %+v err=%v", search, err)
	}
	if item := search.Items[0]; item.ExternalID != "fantairuan-bili:BV1search" ||
		item.Title != "搜索视频" || item.Subtitle != "UP主 · UP乙" ||
		len(item.Genres) != 1 || item.Genres[0] != "科技" ||
		search.Total == nil || *search.Total != 10 || !search.HasMore || search.NextCursor != "2" {
		t.Fatalf("bili search item = %+v page=%+v", item, search)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "bili"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-bili:BV1search"},
		},
	})
	if err != nil || detail.Media.Title != "详情标题" || len(detail.EpisodeGroups) != 1 ||
		len(detail.EpisodeGroups[0].Episodes) != 2 {
		t.Fatalf("bili detail = %+v err=%v", detail, err)
	}
	firstEpisode := detail.EpisodeGroups[0].Episodes[0]
	if firstEpisode.ExternalID != "fantairuan-bili:BV1search:2001" ||
		firstEpisode.Resource.Kind != "spider_play_id" ||
		firstEpisode.Resource.ExternalID != firstEpisode.ExternalID {
		t.Fatalf("bili first episode = %+v", firstEpisode)
	}

	group, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "bili"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        "fantairuan-bili:BV1search",
				EpisodeGroupExternalID: "pages",
			},
		},
	})
	if err != nil || len(group.Episodes) != 2 {
		t.Fatalf("bili play sources = %+v err=%v", group, err)
	}
	if _, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "bili"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        "fantairuan-bili:BV1search",
				EpisodeGroupExternalID: "missing",
			},
		},
	}); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("bili missing group error = %v", err)
	}

	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "bili"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				ID:         firstEpisode.Resource.ID,
				Kind:       firstEpisode.Resource.Kind,
				ExternalID: firstEpisode.Resource.ExternalID,
			}},
		},
	})
	if err != nil {
		t.Fatalf("bili resolve err=%v", err)
	}
	candidates := resolved.Candidates
	if len(candidates) != 1 || candidates[0].URL != "https://cdn.example.com/bili.m3u8?token=abc" ||
		candidates[0].Protocol != "hls" || candidates[0].Container != "m3u8" {
		t.Fatalf("bili candidates = %+v", candidates)
	}
	if strings.Contains(candidates[0].Headers["Cookie"], "SESSDATA") ||
		candidates[0].Headers["Cookie"] != "" || candidates[0].Headers["Referer"] != "https://www.bilibili.com/" {
		t.Fatalf("bili candidate headers leaked cookie: %+v", candidates[0].Headers)
	}

	spiRequests, biliAPIRequests := 0, 0
	for _, request := range host.requests {
		switch {
		case strings.Contains(request.URL, "/x/frontend/finger/spi"):
			spiRequests++
		case strings.Contains(request.URL, "api.bilibili.com/x/"):
			biliAPIRequests++
			cookie := request.Headers["Cookie"]
			if !strings.HasPrefix(cookie, cookieSecret) {
				t.Fatalf("bili API request cookie missing configured secret, url=%s", request.URL)
			}
			if !strings.Contains(cookie, b3) || !strings.Contains(cookie, b4) {
				t.Fatalf("bili API request cookie missing buvid: parts=%d len=%d hasB3=%v hasB4=%v b3len=%d b4len=%d",
					strings.Count(cookie, ";")+1, len(cookie), strings.Contains(cookie, b3), strings.Contains(cookie, b4), len(b3), len(b4))
			}
		}
	}
	if spiRequests != 1 || biliAPIRequests == 0 {
		t.Fatalf("bili requests spi=%d api=%d", spiRequests, biliAPIRequests)
	}
}

func TestBilibiliRiskControlAndAuthErrors(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "api.bilibili.com/x/web-interface/search/type",
		statusResponse(412, "blocked"),
		statusResponse(412, "blocked"),
		statusResponse(412, "blocked"),
	)
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	plugin.biliBuvid3, plugin.biliBuvid4 = "cached3", "cached4"
	configureSource(t, ctx, plugin, "bili", "fantairuan-bili", nil)

	_, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "bili"},
			Input:   spider.SearchInput{Keyword: "风控"},
		},
	})
	if codeOf(err) != "CAPTCHA_REQUIRED" {
		t.Fatalf("bili 412 error = %v", err)
	}
	if len(host.requests) != 3 {
		t.Fatalf("bili 412 retries = %d, want 3", len(host.requests))
	}

	authHost := newFakeHost(t)
	authHost.route("GET", "api.bilibili.com/x/web-interface/search/type",
		jsonResponse(`{"code":-101,"message":"账号未登录"}`),
	)
	authCtx := spider.WithCapabilities(context.Background(), authHost)
	authPlugin := newTestPlugin()
	authPlugin.biliBuvid3, authPlugin.biliBuvid4 = "cached3", "cached4"
	configureSource(t, authCtx, authPlugin, "bili", "fantairuan-bili", nil)
	_, err = authPlugin.Search(authCtx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "bili"},
			Input:   spider.SearchInput{Keyword: "登录"},
		},
	})
	if codeOf(err) != "AUTHENTICATION_REQUIRED" {
		t.Fatalf("bili -101 error = %v", err)
	}
}

func TestJpanSearchAndNetdiskDetail(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "so.252035.xyz/api/search", jsonResponse(`{
		"code":0,
		"data":{"total":2,"merged_by_type":{
			"quark":[{"url":"https://pan.quark.cn/s/jpan1","password":"p1","note":"夸克资源","images":["https://img.example.com/j.jpg"]}],
			"aliyun":[{"url":"https://www.alipan.com/s/jpan2","password":"","note":"阿里资源","images":[]}],
			"unknown":[{"url":"https://example.com/x","note":"忽略"}]
		}}
	}`))
	stubCloudDrive(host)
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "jpan", "fantairuan-jpan", nil)

	result, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "jpan"},
			Input:   spider.SearchInput{Keyword: "电影"},
		},
	})
	if err != nil || len(result.Items) != 2 {
		t.Fatalf("jpan search = %+v err=%v", result, err)
	}
	if result.Items[0].Title != "夸克资源" ||
		!strings.Contains(result.Items[0].Subtitle, "夸克") ||
		result.Items[0].CoverURL != "https://img.example.com/j.jpg" ||
		result.Items[1].Title != "阿里资源" ||
		!strings.HasPrefix(result.Items[0].ExternalID, "fantairuan-jpan:") {
		t.Fatalf("jpan items = %+v", result.Items)
	}
	if result.HasMore || result.Total == nil || *result.Total != 2 {
		t.Fatalf("jpan pagination = %+v", result)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "jpan"},
			Input:   spider.MediaGetDetailInput{ExternalID: result.Items[0].ExternalID},
		},
	})
	if err != nil || len(detail.EpisodeGroups) != 1 {
		t.Fatalf("jpan detail = %+v err=%v", detail, err)
	}
	group := detail.EpisodeGroups[0]
	if group.Name != "夸克" || len(group.Episodes) != 2 ||
		group.Episodes[0].Name != "ep1" || group.Episodes[1].Name != "ep2" {
		t.Fatalf("jpan detail group = %+v", group)
	}
	registerInput := map[string]any{}
	for _, call := range host.cloudCalls {
		if call.Operation == "register_share" {
			registerInput = call.Input
		}
	}
	if registerInput["share_url"] != "https://pan.quark.cn/s/jpan1" || registerInput["password"] != "p1" {
		t.Fatalf("jpan register input = %+v", registerInput)
	}
}

func TestZpanSearchAndDetailUseJpanBackend(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "so.252035.xyz/api/search", jsonResponse(`{
		"code":0,
		"data":{"total":1,"merged_by_type":{
			"quark":[{"url":"https://pan.quark.cn/s/zpan1","password":"zp","note":"盘搜夸克资源","images":["https://img.example.com/z.jpg"]}]
		}}
	}`))
	stubCloudDrive(host)
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "zpan", "fantairuan-zpan", nil)

	definition, ok := sourceDefinitionByID("fantairuan-zpan")
	if !ok || definition.Kind != sourceKindJpan ||
		len(definition.Capabilities) != 2 || !definition.hasCapability("search") || !definition.hasCapability("detail") {
		t.Fatalf("zpan definition = %+v ok=%v", definition, ok)
	}
	result, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "zpan"},
			Input:   spider.SearchInput{Keyword: "电影"},
		},
	})
	if err != nil || len(result.Items) != 1 {
		t.Fatalf("zpan search = %+v err=%v", result, err)
	}
	item := result.Items[0]
	if !strings.HasPrefix(item.ExternalID, "fantairuan-zpan:") || item.Title != "盘搜夸克资源" ||
		!strings.Contains(item.Subtitle, "夸克") || item.CoverURL != "https://img.example.com/z.jpg" ||
		result.HasMore || result.Total == nil || *result.Total != 1 {
		t.Fatalf("zpan item = %+v page=%+v", item, result)
	}
	requestURL, err := url.Parse(host.requests[0].URL)
	if err != nil || requestURL.Query().Get("kw") != "电影" || requestURL.Query().Get("page") != "1" {
		t.Fatalf("zpan request URL = %s", host.requests[0].URL)
	}
	if host.requests[0].Headers["Referer"] != jpanBaseURL+"/" {
		t.Fatalf("zpan request Referer = %q", host.requests[0].Headers["Referer"])
	}
	// 上游按 Accept-Encoding 返回 gzip 时不会自动解压，插件必须显式拿明文。
	if host.requests[0].Headers["Accept-Encoding"] != "identity" {
		t.Fatalf("zpan request Accept-Encoding = %q", host.requests[0].Headers["Accept-Encoding"])
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "zpan"},
			Input:   spider.MediaGetDetailInput{ExternalID: item.ExternalID},
		},
	})
	if err != nil || len(detail.EpisodeGroups) != 1 || detail.EpisodeGroups[0].Name != "夸克" ||
		len(detail.EpisodeGroups[0].Episodes) != 2 {
		t.Fatalf("zpan detail = %+v err=%v", detail, err)
	}
	var registerInput map[string]any
	for _, call := range host.cloudCalls {
		if call.Operation == "register_share" {
			registerInput = call.Input
		}
	}
	if registerInput["share_url"] != "https://pan.quark.cn/s/zpan1" || registerInput["password"] != "zp" {
		t.Fatalf("zpan register input = %+v", registerInput)
	}
}

func TestJpanSearchRetriesEmptyUpstream(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "so.252035.xyz/api/search",
		jsonResponse(`{"code":0,"data":{"total":36,"merged_by_type":{"magnet":[{"url":"magnet:?xt=urn:btih:1","note":"磁力"}]}}}`),
		jsonResponse(`{"code":0,"data":{"total":0,"merged_by_type":{}}}`),
		jsonResponse(`{"code":0,"data":{"total":1,"merged_by_type":{
			"quark":[{"url":"https://pan.quark.cn/s/retry1","note":"重试后资源"}]
		}}}`),
	)
	stubCloudDrive(host)
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "zpan", "fantairuan-zpan", nil)

	result, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "zpan"},
			Input:   spider.SearchInput{Keyword: "电影"},
		},
	})
	if err != nil || len(result.Items) != 1 || result.Items[0].Title != "重试后资源" {
		t.Fatalf("zpan retry search = %+v err=%v requests=%d", result, err, len(host.requests))
	}
	if len(host.requests) != 3 {
		t.Fatalf("zpan retry requests = %d", len(host.requests))
	}
}

func TestMelostSearchMergesProvidersAndDedupes(t *testing.T) {
	host := newFakeHost(t)
	host.route("POST", "melost.cn/v1/search/disk",
		jsonResponse(`{"code":200,"msg":"ok","data":{"total":20,"per_size":15,"list":[
			{"disk_id":"q1","disk_name":"盘她夸克资源","disk_pass":"qp","disk_type":"QUARK","link":"https://pan.quark.cn/s/pan1"}
		]}}`),
		jsonResponse(`{"code":200,"msg":"ok","data":{"total":10,"per_size":15,"list":[
			{"disk_id":"b2","disk_name":"盘她百度资源","disk_pass":"bp","disk_type":"BDY","link":"https://pan.baidu.com/s/pan2?pwd=bp"},
			{"disk_id":"q1dup","disk_name":"重复夸克","disk_type":"QUARK","link":"https://pan.quark.cn/s/pan1"}
		]}}`),
	)
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "ypanso", "fantairuan-ypanso", nil)

	result, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "ypanso"},
			Input:   spider.SearchInput{Keyword: "电影"},
		},
	})
	if err != nil || len(result.Items) != 2 {
		t.Fatalf("melost search = %+v err=%v", result, err)
	}
	if result.Items[0].Title != "盘她夸克资源" || result.Items[1].Title != "盘她百度资源" ||
		result.Total == nil || *result.Total != 30 || !result.HasMore || result.NextCursor != "2" {
		t.Fatalf("melost items=%+v page=%+v", result.Items, result)
	}
	if len(host.requests) != 2 {
		t.Fatalf("melost requests = %d, want 2", len(host.requests))
	}
	payloads := make([]string, 0, 2)
	for _, request := range host.requests {
		decoded, err := base64.StdEncoding.DecodeString(request.BodyBase64)
		if err != nil {
			t.Fatalf("decode melost body: %v", err)
		}
		payloads = append(payloads, string(decoded))
	}
	if !strings.Contains(payloads[0], `"type":"QUARK"`) || !strings.Contains(payloads[1], `"type":"BDY"`) ||
		!strings.Contains(payloads[0], `"q":"电影"`) {
		t.Fatalf("melost payloads = %v", payloads)
	}
}

func TestBpansoSearchUsesMelostBackend(t *testing.T) {
	host := newFakeHost(t)
	host.route("POST", "melost.cn/v1/search/disk",
		jsonResponse(`{"code":200,"msg":"ok","data":{"total":16,"per_size":15,"list":[
			{"disk_id":"q1","disk_name":"盘他夸克资源","disk_pass":"qp","disk_type":"QUARK","link":"https://pan.quark.cn/s/bp1"}
		]}}`),
		jsonResponse(`{"code":200,"msg":"ok","data":{"total":3,"per_size":15,"list":[
			{"disk_id":"b2","disk_name":"盘他百度资源","disk_pass":"bp","disk_type":"BDY","link":"https://pan.baidu.com/s/bp2?pwd=bp"}
		]}}`),
	)
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "bpanso", "fantairuan-bpanso", nil)

	result, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "bpanso"},
			Input:   spider.SearchInput{Keyword: "电影"},
		},
	})
	if err != nil || len(result.Items) != 2 ||
		!strings.HasPrefix(result.Items[0].ExternalID, "fantairuan-bpanso:") ||
		!strings.HasPrefix(result.Items[1].ExternalID, "fantairuan-bpanso:") ||
		result.Items[0].Title != "盘他夸克资源" || result.Items[1].Title != "盘他百度资源" ||
		result.Total == nil || *result.Total != 19 || !result.HasMore || result.NextCursor != "2" {
		t.Fatalf("bpanso search = %+v err=%v", result, err)
	}
	if len(host.requests) != 2 {
		t.Fatalf("bpanso requests = %d, want 2", len(host.requests))
	}
	for index, contentType := range []string{`"type":"QUARK"`, `"type":"BDY"`} {
		decoded, err := base64.StdEncoding.DecodeString(host.requests[index].BodyBase64)
		if err != nil {
			t.Fatalf("decode bpanso body: %v", err)
		}
		if !strings.Contains(string(decoded), contentType) || !strings.Contains(string(decoded), `"q":"电影"`) {
			t.Fatalf("bpanso request %d body = %s", index, decoded)
		}
	}
}

func TestNetdiskAuthFailureFallsBackToPlaceholderGroup(t *testing.T) {
	host := newFakeHost(t)
	host.cloudFn = func(spider.CapabilityRequest) (map[string]any, error) {
		return nil, &spider.BusinessError{DomainCode: "AUTHENTICATION_REQUIRED", Message: "请先登录网盘"}
	}
	definition, _ := sourceDefinitionByID("fantairuan-jpan")
	items := netdiskItems(definition, []netdiskGroup{{
		Title: "夸克资源",
		Link: netdiskLink{
			Provider: "quark",
			URL:      "https://pan.quark.cn/s/needs-auth",
		},
	}})
	if len(items) != 1 {
		t.Fatalf("netdisk fixture items = %+v", items)
	}
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "jpan", "fantairuan-jpan", nil)

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "jpan"},
			Input:   spider.MediaGetDetailInput{ExternalID: items[0].ExternalID},
		},
	})
	if err != nil {
		t.Fatalf("netdisk detail should degrade, got err=%v", err)
	}
	if detail.EpisodeGroups == nil || len(detail.EpisodeGroups) != 1 {
		t.Fatalf("netdisk placeholder groups = %+v", detail.EpisodeGroups)
	}
	placeholder := detail.EpisodeGroups[0]
	if !placeholder.Lazy || placeholder.Name != "夸克 · 暂不可用" ||
		placeholder.Episodes == nil || len(placeholder.Episodes) != 0 ||
		!strings.Contains(placeholder.ExternalID, ":auth") {
		t.Fatalf("netdisk placeholder group = %+v", placeholder)
	}
	if len(host.cloudCalls) < 2 ||
		host.cloudCalls[0].Capability != "cloud_drive.accounts.list" ||
		host.cloudCalls[1].Operation != "register_share" {
		t.Fatalf("netdisk cloud calls = %+v", host.cloudCalls)
	}
}

func TestNetdiskGoneFailuresUseGonePlaceholderGroup(t *testing.T) {
	for _, code := range []string{"SHARE_UNAVAILABLE", "PERMISSION_DENIED"} {
		t.Run(code, func(t *testing.T) {
			host := newFakeHost(t)
			host.cloudFn = func(request spider.CapabilityRequest) (map[string]any, error) {
				if request.Capability == "cloud_drive.share.read" && request.Operation == "register_share" {
					return nil, &spider.BusinessError{DomainCode: code, Message: "分享不可用"}
				}
				return nil, &spider.BusinessError{DomainCode: "AUTHENTICATION_REQUIRED", Message: "请先登录网盘"}
			}
			definition, _ := sourceDefinitionByID("fantairuan-jpan")
			items := netdiskItems(definition, []netdiskGroup{{
				Title: "夸克资源",
				Link: netdiskLink{
					Provider: "quark",
					URL:      "https://pan.quark.cn/s/unavailable",
				},
			}})
			if len(items) != 1 {
				t.Fatalf("netdisk fixture items = %+v", items)
			}
			ctx := spider.WithCapabilities(context.Background(), host)
			plugin := newTestPlugin()
			configureSource(t, ctx, plugin, "jpan", "fantairuan-jpan", nil)

			detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
				Params: spider.Params[spider.MediaGetDetailInput]{
					Context: spider.RequestContext{SourceID: "jpan"},
					Input:   spider.MediaGetDetailInput{ExternalID: items[0].ExternalID},
				},
			})
			if err != nil {
				t.Fatalf("netdisk detail should degrade, got err=%v", err)
			}
			if len(detail.EpisodeGroups) != 1 ||
				!strings.HasSuffix(detail.EpisodeGroups[0].ExternalID, ":gone") {
				t.Fatalf("netdisk placeholder group = %+v", detail.EpisodeGroups)
			}
		})
	}
}

func TestEmptySearchResultsUseNonNilSlices(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "api.bilibili.com/x/web-interface/search/type", jsonResponse(`{"code":0,"data":{"numResults":0,"numPages":0,"result":[]}}`))
	host.route("POST", "melost.cn/v1/search/disk", jsonResponse(`{"code":200,"data":{"total":0,"per_size":15,"list":[]}}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	plugin.biliBuvid3, plugin.biliBuvid4 = "cached3", "cached4"
	configureSource(t, ctx, plugin, "bili", "fantairuan-bili", nil)
	configureSource(t, ctx, plugin, "melost", "fantairuan-ypanso", nil)

	for _, sourceID := range []string{"bili", "melost"} {
		result, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
			Params: spider.Params[spider.SearchInput]{
				Context: spider.RequestContext{SourceID: sourceID},
				Input:   spider.SearchInput{Keyword: "空结果"},
			},
		})
		if err != nil {
			t.Fatalf("%s empty search err=%v", sourceID, err)
		}
		if result.Items == nil || len(result.Items) != 0 {
			t.Fatalf("%s empty items = %#v", sourceID, result.Items)
		}
	}
}
