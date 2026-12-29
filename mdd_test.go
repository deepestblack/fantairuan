package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func decodeRequestPayload(t *testing.T, request spider.HTTPRequest) map[string]any {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(request.BodyBase64)
	if err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode request JSON: %v", err)
	}
	return payload
}

func TestMddFormDataSerialization(t *testing.T) {
	data := map[string]any{
		"isVip":     -1,
		"orderType": -1,
		"rows":      18,
		"startRow":  0,
		"uuidList":  []any{},
		"vodType":   1,
	}
	if got, want := mddFormData(data), "isVip=-1&orderType=-1&rows=18&startRow=0&uuidList=[]&vodType=1&"; got != want {
		t.Fatalf("mddFormData = %q, want %q", got, want)
	}
	if got, want := mddFormData(map[string]any{"keyWord": "庆余年"}), "keyWord=庆余年&"; got != want {
		t.Fatalf("mddFormData keyword = %q, want %q", got, want)
	}
	nested := map[string]any{
		"z": "last",
		"a": []any{map[string]any{"b": true, "a": nil}},
	}
	if got, want := mddFormData(nested), `a=[{"a":null,"b":true}]&z=last&`; got != want {
		t.Fatalf("mddFormData nested = %q, want %q", got, want)
	}
}

func TestMddSignatures(t *testing.T) {
	oldApp, oldWeb := mddAppPrivateKey, mddWebPrivateKey
	mddAppPrivateKey, mddWebPrivateKey = "app-test-key", "web-test-key"
	t.Cleanup(func() {
		mddAppPrivateKey, mddWebPrivateKey = oldApp, oldWeb
	})

	data := map[string]any{"vodUuid": "abc", "num": 1}
	wantYq := mddMD5("os:Android|version:5.6.01|action:/api/vod/getVodInfo.action/|time:1700000000000|appToken:|privateKey:app-test-key|data:num=1&vodUuid=abc&")
	if got := mddSignYq("/api/vod/getVodInfo.action/", data, 1700000000000); got != wantYq {
		t.Fatalf("mddSignYq = %q, want %q", got, wantYq)
	}
	wantGd := mddMD5("time:1700000000000|privateKey:web-test-key|data:num=1&vodUuid=abc&")
	if got := mddSignGd(data, 1700000000000); got != wantGd {
		t.Fatalf("mddSignGd = %q, want %q", got, wantGd)
	}
}

func TestMddDefinitionIsAvailable(t *testing.T) {
	definition, ok := sourceDefinitionByID("fantairuan-yuemi")
	if !ok || definition.Kind != sourceKindMdd {
		t.Fatalf("yuemi definition = %+v ok=%v", definition, ok)
	}
	if len(definition.Categories) != 3 || definition.Categories[0].ID != "0" {
		t.Fatalf("yuemi categories = %+v", definition.Categories)
	}
	for _, capability := range []string{"home", "catalog", "detail", "play_sources", "resolve_play"} {
		if !definition.hasCapability(capability) {
			t.Fatalf("yuemi missing capability %s", capability)
		}
	}
	if definition.hasCapability("search") {
		t.Fatal("yuemi must not declare search: upstream returns empty data for every keyword")
	}
}

func TestMddDetailNumericEpochAndCategoryFallback(t *testing.T) {
	host := newFakeHost(t)
	host.route("POST", "activity.mddcloud.com.cn/api/vod/getVodInfo.action/", jsonResponse(`{
		"status":true,"msgType":0,"msg":"ok","data":{
			"uuid":"uid-ms","name":"星空下的仁医(粤)","vodType":0,"updateNum":25,
			"releaseTime":1634563800000,"firstSowingTime":1634563800000,
			"introduction":"医院故事","vodSactionList":[{"uuid":"ep1","vodUuid":"uid-ms","name":"第01集","num":1}]
		}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "yuemi", "fantairuan-yuemi", nil)

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "yuemi"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-yuemi:uid-ms"},
		},
	})
	if err != nil {
		t.Fatalf("mdd detail = %+v err=%v", detail, err)
	}
	if detail.Media.Subtitle != "2021-10-18" || detail.Media.Year == nil || *detail.Media.Year != 2021 {
		t.Fatalf("mdd detail release = %q year=%v", detail.Media.Subtitle, detail.Media.Year)
	}
	if detail.Media.Kind != spider.MediaKindSeries || len(detail.Genres) != 1 || detail.Genres[0] != "剧集" {
		t.Fatalf("mdd detail classification kind=%v genres=%v", detail.Media.Kind, detail.Genres)
	}
	if len(detail.EpisodeGroups) != 1 || len(detail.EpisodeGroups[0].Episodes) != 1 {
		t.Fatalf("mdd detail episodes = %+v", detail.EpisodeGroups)
	}

	definition, ok := sourceDefinitionByID("fantairuan-yuemi")
	if !ok {
		t.Fatal("yuemi definition missing")
	}
	item, ok := mddMediaItem(definition, mddVod{UUID: "uid-other", Name: "星空下的仁医(粤)", MaterialName: "职业", VodType: 0})
	if !ok || item.Kind != spider.MediaKindSeries || len(item.Genres) != 1 || item.Genres[0] != "职业" {
		t.Fatalf("mdd list classification item=%+v ok=%v", item, ok)
	}
}

func TestMddHomeCatalogDetailPlayResolve(t *testing.T) {
	host := newFakeHost(t)
	catalogPage1 := `{"status":true,"msgType":0,"msg":"ok","data":[
		{"uuid":"uid1","name":"庆余年 第二季","coverImage":"https://img.example.com/1.jpg","updateNum":"30","yearName":"2024年","materialName":"国产剧","starring":"张若昀,李沁","director":"孙皓","introduction":"<p>范闲归来</p>"},
		{"uuid":"uid1","name":"重复项"},
		{"uuid":"uid2","name":"另一部","coverImage":"//img.example.com/2.jpg","updateNum":"12","releaseTime":"2023-01-02"}
	]}`
	var page2 strings.Builder
	page2.WriteString(`{"status":true,"msgType":0,"msg":"ok","data":[`)
	for i := 0; i < mddRows; i++ {
		if i > 0 {
			page2.WriteByte(',')
		}
		fmt.Fprintf(&page2, `{"uuid":"page2-%d","name":"第二页%d","updateNum":"1"}`, i, i)
	}
	page2.WriteString(`]}`)
	host.route("POST", "mob.mddcloud.com.cn/api/vod/classify/word/search.action",
		jsonResponse(catalogPage1), jsonResponse(page2.String()))
	detailBody := `{
		"status":true,"msgType":0,"msg":"ok","data":{
			"uuid":"uid1","name":"庆余年 第二季","coverImage":"https://img.example.com/1.jpg",
			"materialName":"国产剧","releaseTime":"2024-05-16","director":"孙皓",
			"starring":"张若昀, 李沁,张若昀","introduction":"<p>范闲<strong>归来</strong></p>",
			"vodSactionList":[
				{"uuid":"ep2","vodUuid":"uid1","name":"第02集","num":2},
				{"uuid":"ep1","vodUuid":"uid1","name":"第01集","num":1},
				{"uuid":"epdup","vodUuid":"uid1","name":"重复第1集","num":1},
				{"uuid":"ep0","vodUuid":"uid1","name":"零","num":0},
				{"uuid":"epneg","vodUuid":"uid1","name":"负数","num":-1},
				{"uuid":"ep3","vodUuid":"uid1","name":"","num":3}
			]
		}
	}`
	host.route("POST", "activity.mddcloud.com.cn/api/vod/getVodInfo.action/", jsonResponse(detailBody))
	host.route("POST", "activity.mddcloud.com.cn/api/vod/getTrySaction.action/", jsonResponse(`{
		"status":true,"msgType":0,"msg":"ok","data":{
			"tryM3u8Url":"",
			"tryUrl":"https://cdn.example.com/ep1.m3u8",
			"tryMp4Url":"https://cdn.example.com/ep1.mp4"
		}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "yuemi", "fantairuan-yuemi", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "yuemi"}},
	})
	if err != nil || len(home.Sections) != 2 {
		t.Fatalf("mdd home = %+v err=%v", home, err)
	}
	mediaSection := home.Sections[0]
	if mediaSection.ID != "fantairuan-yuemi-home" || mediaSection.Title != "🦊粤迷┃港剧 · 剧集" ||
		mediaSection.CategoryExternalID != "fantairuan-yuemi:0" || len(mediaSection.MediaItems) != 2 {
		t.Fatalf("mdd home media section = %+v", mediaSection)
	}
	firstItem := mediaSection.MediaItems[0]
	if firstItem.ExternalID != "fantairuan-yuemi:uid1" || firstItem.Title != "庆余年 第二季" ||
		firstItem.Subtitle != "更新至30集" || firstItem.CoverURL != "https://img.example.com/1.jpg" ||
		firstItem.Summary != "范闲归来" || firstItem.Year == nil || *firstItem.Year != 2024 ||
		len(firstItem.Genres) != 1 || firstItem.Genres[0] != "国产剧" ||
		firstItem.Kind != spider.MediaKindSeries {
		t.Fatalf("mdd home item = %+v", firstItem)
	}
	if secondItem := mediaSection.MediaItems[1]; secondItem.ExternalID != "fantairuan-yuemi:uid2" ||
		secondItem.CoverURL != "https://img.example.com/2.jpg" || secondItem.Subtitle != "更新至12集" ||
		secondItem.Year == nil || *secondItem.Year != 2023 {
		t.Fatalf("mdd home second item = %+v", secondItem)
	}
	if len(home.Sections[1].Categories) != 3 || home.Sections[1].Categories[2].ExternalID != "fantairuan-yuemi:2" {
		t.Fatalf("mdd home categories = %+v", home.Sections[1])
	}
	appPayload := decodeRequestPayload(t, host.requests[0])
	if host.requests[0].Headers["User-Agent"] != mddAppUserAgent ||
		host.requests[0].Headers["Referer"] != "mdd" || host.requests[0].Headers["version"] != mddVersion ||
		appPayload["terminalType"] != "APP" || appPayload["os"] != "Android" {
		t.Fatalf("mdd app request = %+v payload=%+v", host.requests[0], appPayload)
	}

	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "yuemi"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-yuemi:1",
				PageRequest:        spider.PageRequest{Cursor: "2"},
			},
		},
	})
	if err != nil || len(catalog.Items) != mddRows || !catalog.HasMore || catalog.NextCursor != "3" || catalog.Total != nil {
		t.Fatalf("mdd catalog = %+v err=%v", catalog, err)
	}
	catalogPayload := decodeRequestPayload(t, host.requests[1])
	catalogData, ok := catalogPayload["data"].(map[string]any)
	if !ok {
		t.Fatalf("mdd catalog payload = %+v", catalogPayload)
	}
	if catalogData["rows"] != float64(mddRows) || catalogData["startRow"] != float64(mddRows) ||
		catalogData["vodType"] != float64(1) || catalogData["isVip"] != float64(-1) ||
		catalogData["orderType"] != float64(-1) {
		t.Fatalf("mdd catalog data = %+v", catalogData)
	}
	if uuidList, ok := catalogData["uuidList"].([]any); !ok || len(uuidList) != 0 {
		t.Fatalf("mdd catalog uuidList = %+v", catalogData["uuidList"])
	}
	timestamp := int64(catalogPayload["time"].(float64))
	if want := mddSignYq("/api/vod/classify/word/search.action", catalogData, timestamp); catalogPayload["sign"] != want {
		t.Fatalf("mdd catalog sign = %v, want %s", catalogPayload["sign"], want)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "yuemi"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-yuemi:uid1"},
		},
	})
	if err != nil || detail.Media.Title != "庆余年 第二季" || detail.Media.Subtitle != "2024-05-16" ||
		detail.Media.Year == nil || *detail.Media.Year != 2024 || detail.Description != "范闲归来" ||
		detail.Media.CoverURL != "https://img.example.com/1.jpg" ||
		len(detail.Credits) != 3 || len(detail.EpisodeGroups) != 1 {
		t.Fatalf("mdd detail = %+v err=%v", detail, err)
	}
	if detail.Credits[0].Name != "孙皓" || detail.Credits[0].Role != "导演" ||
		detail.Credits[1].Name != "张若昀" || detail.Credits[2].Name != "李沁" {
		t.Fatalf("mdd credits = %+v", detail.Credits)
	}
	group := detail.EpisodeGroups[0]
	if group.ExternalID != "fantairuan-yuemi:uid1:default" || group.Name != "默认线路" ||
		len(group.Episodes) != 3 {
		t.Fatalf("mdd detail group = %+v", group)
	}
	episodes := group.Episodes
	if episodes[0].ExternalID != "fantairuan-yuemi:uid1:1" || episodes[0].Index != 1 ||
		episodes[0].Name != "第01集" || episodes[0].Resource.Kind != "spider_play_id" ||
		episodes[0].Resource.ExternalID != episodes[0].ExternalID || episodes[0].Resource.ID != "mdd-uid1-1" ||
		episodes[1].Name != "第02集" || episodes[2].Name != "第3集" ||
		episodes[2].ExternalID != "fantairuan-yuemi:uid1:3" || episodes[2].Index != 3 {
		t.Fatalf("mdd episodes = %+v", episodes)
	}
	detailRequest := host.requests[len(host.requests)-1]
	if !strings.Contains(detailRequest.URL, "activity.mddcloud.com.cn/api/vod/getVodInfo.action/") ||
		detailRequest.Headers["User-Agent"] != mddWebUserAgent ||
		detailRequest.Headers["Referer"] != "https://m.mddcloud.com.cn/" ||
		detailRequest.Headers["Origin"] != "https://m.mddcloud.com.cn" ||
		detailRequest.Headers["X-Requested-With"] != "XMLHttpRequest" {
		t.Fatalf("mdd detail request = %+v", detailRequest)
	}
	detailPayload := decodeRequestPayload(t, detailRequest)
	detailData, _ := detailPayload["data"].(map[string]any)
	if detailData["vodUuid"] != "uid1" || detailData["num"] != float64(1) {
		t.Fatalf("mdd detail payload = %+v", detailPayload)
	}
	detailTimestamp := int64(detailPayload["time"].(float64))
	if want := mddSignGd(detailData, detailTimestamp); detailPayload["sign"] != want {
		t.Fatalf("mdd detail sign = %v, want %s", detailPayload["sign"], want)
	}

	playSources, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "yuemi"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        "fantairuan-yuemi:uid1",
				EpisodeGroupExternalID: "fantairuan-yuemi:uid1:default",
			},
		},
	})
	if err != nil || playSources.ExternalID != group.ExternalID || len(playSources.Episodes) != 3 {
		t.Fatalf("mdd play sources = %+v err=%v", playSources, err)
	}
	defaultGroup, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "yuemi"},
			Input:   spider.PlaybackGetSourcesInput{MediaExternalID: "fantairuan-yuemi:uid1"},
		},
	})
	if err != nil || defaultGroup.ExternalID != group.ExternalID {
		t.Fatalf("mdd default group = %+v err=%v", defaultGroup, err)
	}
	if _, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "yuemi"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        "fantairuan-yuemi:uid1",
				EpisodeGroupExternalID: "fantairuan-yuemi:uid1:missing",
			},
		},
	}); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("mdd missing group error = %v", err)
	}

	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "yuemi"},
			Input:   spider.PlaybackResolveInput{ResourceRef: episodes[0].Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 {
		t.Fatalf("mdd resolve = %+v err=%v", resolved, err)
	}
	candidate := resolved.Candidates[0]
	if candidate.ID != episodes[0].Resource.ID || candidate.URL != "https://cdn.example.com/ep1.m3u8" ||
		candidate.Protocol != "hls" || candidate.Container != "m3u8" ||
		candidate.MIMEType != "application/vnd.apple.mpegurl" ||
		candidate.Headers["User-Agent"] != mddWebUserAgent ||
		candidate.Headers["Referer"] != "https://m.mddcloud.com.cn/" ||
		candidate.Headers["Origin"] != "https://m.mddcloud.com.cn" {
		t.Fatalf("mdd candidate = %+v", candidate)
	}
	resolveRequest := host.requests[len(host.requests)-1]
	resolvePayload := decodeRequestPayload(t, resolveRequest)
	resolveData, _ := resolvePayload["data"].(map[string]any)
	if resolveData["vodUuid"] != "uid1" || resolveData["num"] != float64(1) {
		t.Fatalf("mdd resolve payload = %+v", resolvePayload)
	}
	resolveTimestamp := int64(resolvePayload["time"].(float64))
	if want := mddSignGd(resolveData, resolveTimestamp); resolvePayload["sign"] != want {
		t.Fatalf("mdd resolve sign = %v, want %s", resolvePayload["sign"], want)
	}
}

func TestMddDetailLimitsEpisodesTo300(t *testing.T) {
	episodes := make([]map[string]any, 0, mddMaxEpisodes+5)
	for i := 1; i <= mddMaxEpisodes+5; i++ {
		episodes = append(episodes, map[string]any{
			"uuid": fmt.Sprintf("ep-%d", i), "vodUuid": "long", "name": fmt.Sprintf("第%03d集", i), "num": i,
		})
	}
	body, err := json.Marshal(map[string]any{
		"status": true, "msgType": 0, "msg": "ok",
		"data": map[string]any{"uuid": "long", "name": "长剧", "vodSactionList": episodes},
	})
	if err != nil {
		t.Fatalf("marshal detail fixture: %v", err)
	}
	host := newFakeHost(t).route("POST", "getVodInfo.action/", jsonResponse(string(body)))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "yuemi", "fantairuan-yuemi", nil)
	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "yuemi"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-yuemi:long"},
		},
	})
	if err != nil || len(detail.EpisodeGroups) != 1 || len(detail.EpisodeGroups[0].Episodes) != mddMaxEpisodes {
		t.Fatalf("mdd episode limit groups=%d err=%v", len(detail.EpisodeGroups), err)
	}
	last := detail.EpisodeGroups[0].Episodes[mddMaxEpisodes-1]
	if last.ExternalID != "fantairuan-yuemi:long:300" || last.Index != mddMaxEpisodes {
		t.Fatalf("mdd last episode = %+v", last)
	}
}

func TestMddResolveURLFallbacksAndErrors(t *testing.T) {
	ref := spider.ResourceRef{ID: "mdd-uid-1", Kind: "spider_play_id", ExternalID: "fantairuan-yuemi:uid:1"}
	cases := []struct {
		name     string
		data     string
		wantURL  string
		wantCode string
	}{
		{"m3u8 preferred", `{"tryM3u8Url":"https://cdn.example.com/a.m3u8","tryUrl":"https://cdn.example.com/b.m3u8","tryMp4Url":"https://cdn.example.com/c.mp4"}`, "https://cdn.example.com/a.m3u8", ""},
		{"url fallback", `{"tryM3u8Url":"","tryUrl":"https://cdn.example.com/b.mp4","tryMp4Url":"https://cdn.example.com/c.mp4"}`, "https://cdn.example.com/b.mp4", ""},
		{"mp4 fallback", `{"tryM3u8Url":"","tryUrl":"","tryMp4Url":"https://cdn.example.com/c.mp4"}`, "https://cdn.example.com/c.mp4", ""},
		{"empty urls", `{"tryM3u8Url":"","tryUrl":"","tryMp4Url":""}`, "", "FILE_NOT_PLAYABLE"},
		{"unsupported format", `{"tryUrl":"https://cdn.example.com/video.txt"}`, "", "FILE_NOT_PLAYABLE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := newFakeHost(t).route("POST", "getTrySaction.action/", jsonResponse(`{"status":true,"msgType":0,"data":`+tc.data+`}`))
			ctx := spider.WithCapabilities(context.Background(), host)
			plugin := newTestPlugin()
			configureSource(t, ctx, plugin, "yuemi", "fantairuan-yuemi", nil)
			resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
				Params: spider.Params[spider.PlaybackResolveInput]{
					Context: spider.RequestContext{SourceID: "yuemi"},
					Input:   spider.PlaybackResolveInput{ResourceRef: ref},
				},
			})
			if tc.wantCode != "" {
				if codeOf(err) != tc.wantCode {
					t.Fatalf("resolve error = %v, want %s", err, tc.wantCode)
				}
				return
			}
			if err != nil || len(resolved.Candidates) != 1 || resolved.Candidates[0].URL != tc.wantURL {
				t.Fatalf("resolve = %+v err=%v", resolved, err)
			}
		})
	}
}

func TestMddErrors(t *testing.T) {
	configured := func(t *testing.T, host *fakeHost) (context.Context, *vodPlugin) {
		t.Helper()
		ctx := spider.WithCapabilities(context.Background(), host)
		plugin := newTestPlugin()
		configureSource(t, ctx, plugin, "yuemi", "fantairuan-yuemi", nil)
		return ctx, plugin
	}
	t.Run("search refused without capability", func(t *testing.T) {
		host := newFakeHost(t)
		ctx, plugin := configured(t, host)
		if _, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
			Params: spider.Params[spider.SearchInput]{
				Context: spider.RequestContext{SourceID: "yuemi"},
				Input:   spider.SearchInput{Keyword: "测试"},
			},
		}); codeOf(err) != "UNSUPPORTED_CAPABILITY" {
			t.Fatalf("search capability error = %v", err)
		}
		if len(host.requests) != 0 {
			t.Fatalf("search issued requests: %d", len(host.requests))
		}
	})
	t.Run("business status false", func(t *testing.T) {
		host := newFakeHost(t).route("POST", "getVodInfo.action/", jsonResponse(`{"status":false,"msgType":0,"msg":"请求被拒绝","data":null}`))
		ctx, plugin := configured(t, host)
		if _, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
			Params: spider.Params[spider.MediaGetDetailInput]{
				Context: spider.RequestContext{SourceID: "yuemi"},
				Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-yuemi:uid"},
			},
		}); codeOf(err) != "PROVIDER_UNAVAILABLE" {
			t.Fatalf("status false error = %v", err)
		}
	})
	t.Run("invalid category", func(t *testing.T) {
		host := newFakeHost(t)
		ctx, plugin := configured(t, host)
		if _, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
			Params: spider.Params[spider.CatalogGetContentInput]{
				Context: spider.RequestContext{SourceID: "yuemi"},
				Input:   spider.CatalogGetContentInput{CategoryExternalID: "fantairuan-yuemi:499"},
			},
		}); codeOf(err) != "INVALID_ARGUMENT" {
			t.Fatalf("invalid category error = %v", err)
		}
		if _, err := plugin.mddCatalog(ctx, sourceState{}, func() sourceDefinition {
			definition, _ := sourceDefinitionByID("fantairuan-yuemi")
			return definition
		}(), "not-a-number", 1); codeOf(err) != "INVALID_ARGUMENT" {
			t.Fatalf("invalid numeric category error = %v", err)
		}
	})
	t.Run("invalid resolve refs", func(t *testing.T) {
		host := newFakeHost(t)
		ctx, plugin := configured(t, host)
		refs := []spider.ResourceRef{
			{Kind: "sniff_page", ExternalID: "fantairuan-yuemi:uid:1"},
			{Kind: "spider_play_id", ExternalID: "fantairuan-other:uid:1"},
			{Kind: "spider_play_id", ExternalID: "fantairuan-yuemi:uid"},
			{Kind: "spider_play_id", ExternalID: "fantairuan-yuemi:uid:0"},
			{Kind: "spider_play_id", ExternalID: "fantairuan-yuemi::1"},
		}
		for _, ref := range refs {
			if _, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
				Params: spider.Params[spider.PlaybackResolveInput]{
					Context: spider.RequestContext{SourceID: "yuemi"},
					Input:   spider.PlaybackResolveInput{ResourceRef: ref},
				},
			}); codeOf(err) != "INVALID_ARGUMENT" {
				t.Fatalf("resolve ref %+v error = %v", ref, err)
			}
		}
		if len(host.requests) != 0 {
			t.Fatalf("invalid refs issued requests: %d", len(host.requests))
		}
	})
	t.Run("detail missing", func(t *testing.T) {
		host := newFakeHost(t).route("POST", "getVodInfo.action/", jsonResponse(`{"status":true,"msgType":0,"data":null}`))
		ctx, plugin := configured(t, host)
		if _, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
			Params: spider.Params[spider.MediaGetDetailInput]{
				Context: spider.RequestContext{SourceID: "yuemi"},
				Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-yuemi:missing"},
			},
		}); codeOf(err) != "NOT_FOUND" {
			t.Fatalf("missing detail error = %v", err)
		}
	})
	t.Run("play sources without episodes", func(t *testing.T) {
		host := newFakeHost(t).route("POST", "getVodInfo.action/", jsonResponse(`{
			"status":true,"msgType":0,"data":{"uuid":"empty","name":"无剧集","vodSactionList":[]}
		}`))
		ctx, plugin := configured(t, host)
		if _, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
			Params: spider.Params[spider.PlaybackGetSourcesInput]{
				Context: spider.RequestContext{SourceID: "yuemi"},
				Input:   spider.PlaybackGetSourcesInput{MediaExternalID: "fantairuan-yuemi:empty"},
			},
		}); codeOf(err) != "FILE_NOT_PLAYABLE" {
			t.Fatalf("no episodes error = %v", err)
		}
	})
}
