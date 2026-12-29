package main

import (
	"context"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func assertPidanSigned(t *testing.T, request spider.HTTPRequest) {
	t.Helper()
	parsed, err := url.Parse(request.URL)
	if err != nil {
		t.Fatalf("pidan request url %q: %v", request.URL, err)
	}
	expected := pidanSignature(request.Method, parsed.RequestURI(), request.Headers["x-ai-movie-timestamp"], request.Headers["x-ai-movie-nonce"])
	if request.Headers["x-ai-movie-signature"] != expected ||
		request.Headers["x-ai-movie-client-name"] != "movie-search-frontend" ||
		request.Headers["x-ai-movie-build-version"] != pidanBuildVersion {
		t.Fatalf("pidan signed headers = %+v", request.Headers)
	}
}

func TestPidanSignatureAndDefinition(t *testing.T) {
	if got := pidanSignature("GET", "/v1/test", "1700000000000", "abc"); got != "b7c1f2b52c194863fb4b728acde8ce067003026449d871a7b7bcba41e5321207" {
		t.Fatalf("pidanSignature = %s", got)
	}
	definition, ok := sourceDefinitionByID("fantairuan-pidan")
	if !ok || definition.Kind != sourceKindPianDi {
		t.Fatalf("pidan definition = %+v ok=%v", definition, ok)
	}
	if len(definition.Capabilities) != len(fullCapabilities) || len(definition.Categories) != 4 {
		t.Fatalf("pidan capabilities/categories = %+v", definition)
	}
}

func TestPidanHomeCatalogSearchDetailResolve(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "v1/feed/home", jsonResponse(`{
		"object":"home.feed","sections":[
			{"id":"other","type":"x","cards":[]},
			{"id":"feed_sec_everyone_watching","type":"trend","cards":[
				{"id":"av_1","title":"新聊斋","content_kind":"series","year":2026,"area":"中国大陆","poster_url":"https://img.example.com/a.jpg","remarks":"更新至19集","genres":["剧情"]},
				{"id":"av_skip","title":"短剧","content_kind":"short_drama"},
				{"id":"av_3","title":"电影","content_kind":"movie","poster_url":"//img.example.com/b.jpg","badge":"HD"}
			]}
		]
	}`))
	host.route("GET", "sort=trending", jsonResponse(`{
		"object":"catalog.browse","cards":[
			{"id":"av_1","title":"新聊斋","content_kind":"series","poster_url":"https://img.example.com/a.jpg"}
		],"pagination":{"has_more":true}
	}`))
	host.route("GET", "q=%E7%88%B1%E6%83%85", jsonResponse(`{
		"object":"catalog.browse","cards":[
			{"id":"av_1","title":"新聊斋","content_kind":"series"},
			{"id":"av_3","title":"电影","content_kind":"movie"}
		],"pagination":{"has_more":false}
	}`))
	host.route("GET", "v1/catalog/av_test", jsonResponse(`{
		"object":"catalog.detail","id":"av_test","title":"新聊斋","content_kind":"series",
		"year":2026,"area":"中国大陆","poster_url":"https://img.example.com/a.jpg","remarks":"更新至19集",
		"genres":["剧情","爱情"],"actors":["常华森","林允"],"directors":["沙维琪"],"description":"简介",
		"episode_count":2,"episodes":[
			{"title":"第1集","number":1,"token":"tok_one"},
			{"display_name":"第2集","number":2,"token":"tok_two"}
		]
	}`))
	host.route("GET", "v1/playback/resolve/", jsonResponse(`{
		"line_options":[
			{"provider_id":"bytevod-lv2","label":"1080P-官方Z","url":"resolve://ticket1"},
			{"provider_id":"official-direct","label":"官方直链","url":"https://cdn.example.com/direct.mp4"},
			{"provider_id":"hhzy","label":"豪华资源","url":"https://other.example.com/x.m3u8"},
			{"provider_id":"bytevod-lv2","label":"重复","url":"resolve://ticket2"}
		]
	}`))
	host.route("POST", "v1/playback/resolve-line", jsonResponse(`{
		"line":{"provider_id":"bytevod-lv2","url":"https://cdn.example.com/media/index.m3u8?token=1"}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "pidan", "fantairuan-pidan", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "pidan"}},
	})
	if err != nil || len(home.Sections) != 2 || len(home.Sections[0].MediaItems) != 2 ||
		home.Sections[1].Type != spider.HomeSectionTypeCategoryEntry || len(home.Sections[1].Categories) != 4 {
		t.Fatalf("pidan home = %+v err=%v", home, err)
	}
	first := home.Sections[0].MediaItems[0]
	second := home.Sections[0].MediaItems[1]
	if first.ExternalID != "fantairuan-pidan:av_1" || first.Title != "新聊斋" || first.Kind != spider.MediaKindSeries ||
		first.Year == nil || *first.Year != 2026 || len(first.Area) != 1 || first.Area[0] != "中国大陆" ||
		second.Title != "电影" || second.Kind != spider.MediaKindMovie || second.CoverURL != "https://img.example.com/b.jpg" {
		t.Fatalf("pidan home items = %+v / %+v", first, second)
	}
	assertPidanSigned(t, host.requests[0])

	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-pidan:series",
				PageRequest:        spider.PageRequest{Cursor: "1"},
			},
		},
	})
	if err != nil || len(catalog.Items) != 1 || !catalog.HasMore || catalog.Total == nil || *catalog.Total != 999999 ||
		catalog.NextCursor != "2" || !strings.Contains(host.requests[1].URL, "kind=series") {
		t.Fatalf("pidan catalog = %+v err=%v", catalog, err)
	}
	assertPidanSigned(t, host.requests[1])
	if _, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input:   spider.CatalogGetContentInput{CategoryExternalID: "fantairuan-pidan:invalid"},
		},
	}); codeOf(err) != "INVALID_ARGUMENT" {
		t.Fatalf("pidan invalid category error = %v", err)
	}

	search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input:   spider.SearchInput{Keyword: "爱情"},
		},
	})
	if err != nil || len(search.Items) != 2 || search.HasMore || search.Total == nil || *search.Total != 2 {
		t.Fatalf("pidan search = %+v err=%v", search, err)
	}
	assertPidanSigned(t, host.requests[2])

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-pidan:av_test"},
		},
	})
	if err != nil || detail.Media.Title != "新聊斋" || detail.Media.Year == nil || *detail.Media.Year != 2026 ||
		len(detail.Media.Genres) != 2 || detail.Description != "简介" || len(detail.Credits) != 3 ||
		len(detail.EpisodeGroups) != 2 ||
		detail.EpisodeGroups[0].Name != "1080P-官方Z" || detail.EpisodeGroups[1].Name != "官方直链" ||
		len(detail.EpisodeGroups[0].Episodes) != 2 || detail.EpisodeGroups[0].Episodes[1].Name != "第2集" {
		t.Fatalf("pidan detail = %+v err=%v", detail, err)
	}
	for _, index := range []int{3, 4} {
		assertPidanSigned(t, host.requests[index])
	}

	group, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID: "fantairuan-pidan:av_test",
			},
		},
	})
	if err != nil || len(group.Episodes) != 2 || group.Episodes[0].ExternalID != "fantairuan-pidan:tok_one|bytevod-lv2" {
		t.Fatalf("pidan play sources = %+v err=%v", group, err)
	}

	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input:   spider.PlaybackResolveInput{ResourceRef: group.Episodes[0].Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 {
		t.Fatalf("pidan resolve = %+v err=%v", resolved, err)
	}
	candidate := resolved.Candidates[0]
	if candidate.Protocol != "hls" || candidate.URL != "https://cdn.example.com/media/index.m3u8?token=1" ||
		candidate.Headers["User-Agent"] != pidanUserAgent {
		t.Fatalf("pidan candidate = %+v", candidate)
	}
	var resolveLine *spider.HTTPRequest
	for index := range host.requests {
		if host.requests[index].Method == "POST" && strings.Contains(host.requests[index].URL, "resolve-line") {
			resolveLine = &host.requests[index]
			break
		}
	}
	if resolveLine == nil {
		t.Fatal("pidan resolve-line request missing")
	}
	bodyBytes, _ := base64.StdEncoding.DecodeString(resolveLine.BodyBase64)
	if string(bodyBytes) != `{"ticket":"ticket1"}` {
		t.Fatalf("pidan resolve-line body = %s", bodyBytes)
	}
	assertPidanSigned(t, *resolveLine)

	direct, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				Kind:       "spider_play_id",
				ExternalID: "fantairuan-pidan:tok_two|official-direct",
			}},
		},
	})
	if err != nil || len(direct.Candidates) != 1 || direct.Candidates[0].Protocol != "progressive" ||
		direct.Candidates[0].Container != "mp4" || direct.Candidates[0].URL != "https://cdn.example.com/direct.mp4" {
		t.Fatalf("pidan direct resolve = %+v err=%v", direct, err)
	}
}

func TestPidanErrors(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "v1/catalog/av_error", jsonResponse(`{"error":{"message":"quota exceeded"}}`))
	host.route("GET", "v1/catalog/av_empty", jsonResponse(`{"id":"av_empty","title":"空","episodes":[]}`))
	host.route("GET", "v1/playback/resolve/", jsonResponse(`{"line_options":[]}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "pidan", "fantairuan-pidan", nil)

	if _, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-pidan:av_error"},
		},
	}); codeOf(err) != "PROVIDER_UNAVAILABLE" {
		t.Fatalf("pidan error object = %v", err)
	}
	if _, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input:   spider.MediaGetDetailInput{ExternalID: "other:av_1"},
		},
	}); codeOf(err) != "INVALID_ARGUMENT" {
		t.Fatalf("pidan foreign id error = %v", err)
	}
	if _, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input:   spider.PlaybackGetSourcesInput{MediaExternalID: "fantairuan-pidan:av_empty"},
		},
	}); codeOf(err) != "FILE_NOT_PLAYABLE" {
		t.Fatalf("pidan empty play sources error = %v", err)
	}
	if _, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				Kind:       "spider_play_id",
				ExternalID: "fantairuan-pidan:tok|bytevod-lv2",
			}},
		},
	}); codeOf(err) != "FILE_NOT_PLAYABLE" {
		t.Fatalf("pidan missing line error = %v", err)
	}
	if _, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				Kind:       "spider_play_id",
				ExternalID: "bad-id",
			}},
		},
	}); codeOf(err) != "INVALID_ARGUMENT" {
		t.Fatalf("pidan invalid ref error = %v", err)
	}
}

func TestPidanResolveUsesURLKindWithoutExtension(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "v1/playback/resolve/tok_kind", jsonResponse(`{"line_options":[{"provider_id":"bytevod-cloudflare","url":"resolve://ticket"}]}`))
	host.route("POST", "v1/playback/resolve-line", jsonResponse(`{"line":{"url":"https://cdn.example.com/doapi/m3u8/opaque-token","url_kind":"m3u8"}}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "pidan", "fantairuan-pidan", nil)
	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				Kind:       "spider_play_id",
				ExternalID: "fantairuan-pidan:tok_kind|bytevod-cloudflare",
			}},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 {
		t.Fatalf("pidan url_kind resolve = %+v err=%v", resolved, err)
	}
	candidate := resolved.Candidates[0]
	if candidate.Protocol != "hls" || candidate.Container != "m3u8" || candidate.URL != "https://cdn.example.com/doapi/m3u8/opaque-token" {
		t.Fatalf("pidan url_kind candidate = %+v", candidate)
	}
}

func TestPidanResolveAcceptsImageLookingVideoURL(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "v1/playback/resolve/tok_image", jsonResponse(`{"line_options":[{"provider_id":"official-v","url":"resolve://ticket"}]}`))
	host.route("POST", "v1/playback/resolve-line", jsonResponse(`{"line":{"url":"https://p3-volc-community-sign.byteimg.com/tos-cn-i-tlddhu82om/abc.jpg~tplv-tlddhu82om-image.image?x-expires=1","url_kind":"mp4"}}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "pidan", "fantairuan-pidan", nil)
	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				Kind:       "spider_play_id",
				ExternalID: "fantairuan-pidan:tok_image|official-v",
			}},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 || resolved.Candidates[0].Protocol != "progressive" ||
		resolved.Candidates[0].Container != "mp4" {
		t.Fatalf("pidan image-looking video url = %+v err=%v", resolved, err)
	}
}

func TestPidanResolveSniffsUnknownURLKind(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "v1/playback/resolve/tok_unknown", jsonResponse(`{"line_options":[{"provider_id":"bytedance","url":"resolve://ticket"}]}`))
	host.route("POST", "v1/playback/resolve-line", jsonResponse(`{"line":{"url":"https://cdn.example.com/video/tos/opaque-token","url_kind":"unknown"}}`))
	host.route("GET", "cdn.example.com/video/tos/opaque-token", spider.HTTPResponse{
		Status:     206,
		BodyBase64: base64.StdEncoding.EncodeToString(append([]byte{0, 0, 0, 0x20}, []byte("ftypisom")...)),
	})
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "pidan", "fantairuan-pidan", nil)
	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				Kind:       "spider_play_id",
				ExternalID: "fantairuan-pidan:tok_unknown|bytedance",
			}},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 || resolved.Candidates[0].Protocol != "progressive" ||
		resolved.Candidates[0].Container != "mp4" {
		t.Fatalf("pidan sniffed resolve = %+v err=%v", resolved, err)
	}
	var sniff *spider.HTTPRequest
	for index := range host.requests {
		if strings.Contains(host.requests[index].URL, "opaque-token") {
			sniff = &host.requests[index]
			break
		}
	}
	if sniff == nil || sniff.Headers["Range"] != "bytes=0-63" {
		t.Fatalf("pidan sniff request = %+v", sniff)
	}
}

func TestPidanResolveRejectsNonVideoUnknownURLKind(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "v1/playback/resolve/tok_poster", jsonResponse(`{"line_options":[{"provider_id":"bytedance","url":"resolve://ticket"}]}`))
	host.route("POST", "v1/playback/resolve-line", jsonResponse(`{"line":{"url":"https://cdn.example.com/opaque-poster","url_kind":"unknown"}}`))
	host.route("GET", "cdn.example.com/opaque-poster", spider.HTTPResponse{
		Status:     206,
		BodyBase64: base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F'}),
	})
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "pidan", "fantairuan-pidan", nil)
	_, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "pidan"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				Kind:       "spider_play_id",
				ExternalID: "fantairuan-pidan:tok_poster|bytedance",
			}},
		},
	})
	if codeOf(err) != "FILE_NOT_PLAYABLE" {
		t.Fatalf("pidan poster sniff error = %v", err)
	}
}

func TestPidanGroupsSortByUpstreamPriority(t *testing.T) {
	definition, _ := sourceDefinitionByID("fantairuan-pidan")
	episodes := []pidanEpisode{{Title: "第1集", Number: 1, Token: "tok"}}
	options := []pidanLineOption{
		{ProviderID: "official-r", Label: "低优先级", URL: "resolve://r", PreferenceWeight: 100},
		{ProviderID: "official-m", Label: "默认", URL: "resolve://m", DefaultPriority: true, PreferenceWeight: 600},
		{ProviderID: "bytevod-lv2", Label: "选中", URL: "resolve://lv2", Selected: true, DefaultPriority: true, PreferenceWeight: 1000},
	}
	groups := pidanGroups(definition, "av_1", episodes, options)
	if len(groups) != 3 || groups[0].Name != "选中" || groups[1].Name != "默认" || groups[2].Name != "低优先级" {
		t.Fatalf("pidan groups order = %+v", groups)
	}
}
