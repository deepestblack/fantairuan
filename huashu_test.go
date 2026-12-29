package main

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

const huashuTestScript = `src="/1.2.13.2/assets/js/index-In2I8aFu.js"`
const huashuTestJS = `const a="x",b="dGVzdC1rZXktMTIz",c="y";`

func TestHuashuSignAndDefinition(t *testing.T) {
	if got := huashuSign([]byte("test-key-123"), "{}"); got != "QZYOsOxuRaaMzLAE0mRLiDOcRappgvlNj69ZlQMvSHo=" {
		t.Fatalf("huashuSign = %s", got)
	}
	definition, ok := sourceDefinitionByID("fantairuan-huasheng")
	if !ok || definition.Kind != sourceKindHuashu {
		t.Fatalf("huasheng definition = %+v ok=%v", definition, ok)
	}
	if len(definition.Capabilities) != len(fullCapabilities) || len(definition.Categories) != 5 {
		t.Fatalf("huasheng capabilities/categories = %+v", definition)
	}
}

func TestHuashuHomeCatalogSearchDetailPlay(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "assets/js/index-", htmlResponse(huashuTestJS))
	host.route("GET", "www.wasu.cn", htmlResponse(huashuTestScript))
	host.route("GET", "pageSize=12", jsonResponse(`{
		"code":200,"message":"success","data":[
			{"nodeId":"961","newsId":169558,"title":"爱情不NG","hPic":"https://img.example.com/a.jpg","episodeDesc":"87分钟","pubTime":"2026-06-10"},
			{"nodeId":"961","newsId":169558,"title":"重复"},
			{"nodeId":"","newsId":1,"title":"忽略"}
		]
	}`))
	host.route("GET", "pageSize=40", jsonResponse(`{
		"code":200,"message":"success","data":[
			{"nodeId":"962","newsId":170001,"title":"新聊斋","hPic":"https://img.example.com/b.jpg","episodeDesc":"更新至19集","pubTime":"2026-06-11"}
		]
	}`))
	host.route("GET", "functionName=getNewsSearched&", jsonResponse(`{
		"code":200,"message":"success","data":[
			{"nodeId":"961","newsId":169558,"title":"爱情不NG","hPic":"https://img.example.com/a.jpg","episodeDesc":"87分钟"}
		]
	}`))
	host.route("GET", "functionName=getCurrentNews", jsonResponse(`{
		"code":200,"message":"success","data":{
			"title":"爱情不NG","hPic":"https://img.example.com/a.jpg",
			"director":"朱时茂","actor":"信,钟欣潼","episodeDesc":"87分钟",
			"pubTime":"2026-06-10","countryTag":"内地","newsAbstract":"讲述爱情故事。",
			"vodList":[
				{"title":"爱情不NG","episode":"1","fileList":[
					{"playUrl":"https://video.5g.wasu.tv/path/main.mp4"},
					{"playUrl":"https://video.5g.wasu.tv/path/backup.mp4"}
				]}
			]
		}
	}`))
	host.route("POST", "thirdApiFile/file/getPlayUrl", jsonResponse(`{
		"code":200,"message":"成功","data":{"playUrl":"https://pcvideo.5g.wasu.tv/path/playlist.m3u8?auth_key=1"}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "huasheng", "fantairuan-huasheng", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "huasheng"}},
	})
	if err != nil || len(home.Sections) != 2 {
		t.Fatalf("huashu home = %+v err=%v", home, err)
	}
	if home.Sections[0].ID != "fantairuan-huasheng-hot" || len(home.Sections[0].MediaItems) != 1 ||
		home.Sections[1].Type != spider.HomeSectionTypeCategoryEntry || len(home.Sections[1].Categories) != 5 {
		t.Fatalf("huashu home sections = %+v", home.Sections)
	}
	item := home.Sections[0].MediaItems[0]
	if item.ExternalID != "fantairuan-huasheng:961@169558" || item.Title != "爱情不NG" ||
		item.Kind != spider.MediaKindMovie || item.CoverURL != "https://img.example.com/a.jpg" ||
		item.Subtitle != "87分钟" {
		t.Fatalf("huashu home item = %+v", item)
	}
	homeRequest := host.requests[2]
	if homeRequest.Headers["x-sign"] != huashuSign([]byte("test-key-123"), "{}") ||
		homeRequest.Headers["siteid"] != "1000101" || homeRequest.Headers["Origin"] != huashuOrigin ||
		homeRequest.Headers["User-Agent"] != huashuUAEdge {
		t.Fatalf("huashu home headers = %+v", homeRequest.Headers)
	}

	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "huasheng"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-huasheng:962",
				PageRequest:        spider.PageRequest{Cursor: "1"},
			},
		},
	})
	if err != nil || len(catalog.Items) != 1 || catalog.Items[0].Kind != spider.MediaKindSeries {
		t.Fatalf("huashu catalog = %+v err=%v", catalog, err)
	}
	if _, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "huasheng"},
			Input:   spider.CatalogGetContentInput{CategoryExternalID: "fantairuan-huasheng:999"},
		},
	}); codeOf(err) != "INVALID_ARGUMENT" {
		t.Fatalf("huashu invalid category error = %v", err)
	}

	search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "huasheng"},
			Input:   spider.SearchInput{Keyword: "爱情"},
		},
	})
	if err != nil || len(search.Items) != 1 || search.Items[0].Title != "爱情不NG" {
		t.Fatalf("huashu search = %+v err=%v", search, err)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "huasheng"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-huasheng:961@169558"},
		},
	})
	if err != nil || detail.Media.Title != "爱情不NG" || detail.Media.Year == nil || *detail.Media.Year != 2026 ||
		len(detail.Media.Area) != 1 || detail.Media.Area[0] != "内地" ||
		detail.Description != "讲述爱情故事。" || len(detail.Credits) != 3 ||
		len(detail.EpisodeGroups) != 1 || detail.EpisodeGroups[0].Name != "专线" ||
		len(detail.EpisodeGroups[0].Episodes) != 1 || detail.EpisodeGroups[0].Episodes[0].Name != "爱情不NG" {
		t.Fatalf("huashu detail = %+v err=%v", detail, err)
	}

	group, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "huasheng"},
			Input:   spider.PlaybackGetSourcesInput{MediaExternalID: "fantairuan-huasheng:961@169558"},
		},
	})
	if err != nil || len(group.Episodes) != 1 {
		t.Fatalf("huashu play sources = %+v err=%v", group, err)
	}

	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "huasheng"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				ID:         group.Episodes[0].Resource.ID,
				Kind:       "spider_play_id",
				ExternalID: group.Episodes[0].ExternalID,
			}},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 {
		t.Fatalf("huashu resolve = %+v err=%v", resolved, err)
	}
	candidate := resolved.Candidates[0]
	if candidate.Protocol != "hls" || candidate.URL != "https://pcvideo.5g.wasu.tv/path/playlist.m3u8?auth_key=1" ||
		candidate.Headers["Origin"] != huashuOrigin || candidate.Headers["User-Agent"] != huashuUAEdge {
		t.Fatalf("huashu candidate = %+v", candidate)
	}
	var playRequest *spider.HTTPRequest
	for index := range host.requests {
		if strings.Contains(host.requests[index].URL, "thirdApiFile/file/getPlayUrl") {
			playRequest = &host.requests[index]
			break
		}
	}
	if playRequest == nil {
		t.Fatal("huashu play request missing")
	}
	bodyBytes, _ := base64.StdEncoding.DecodeString(playRequest.BodyBase64)
	expectedBody := `{"playUrl":"https://video.5g.wasu.tv/path/backup/playlist.m3u8","platform":"web"}`
	if string(bodyBytes) != expectedBody ||
		playRequest.Headers["x-sign"] != huashuSign([]byte("test-key-123"), expectedBody) ||
		playRequest.Headers["Content-Type"] != "application/json" {
		t.Fatalf("huashu play request = %+v body=%s", playRequest, bodyBytes)
	}
}

func TestHuashuErrors(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "assets/js/index-", htmlResponse(`const a="x",b="not-base64",c="y";`))
	host.route("GET", "www.wasu.cn", htmlResponse(huashuTestScript))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "huasheng", "fantairuan-huasheng", nil)

	if _, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "huasheng"}},
	}); codeOf(err) != "PROVIDER_UNAVAILABLE" {
		t.Fatalf("huashu bad key error = %v", err)
	}

	host2 := newFakeHost(t)
	host2.route("GET", "assets/js/index-", htmlResponse(huashuTestJS))
	host2.route("GET", "www.wasu.cn", htmlResponse(huashuTestScript))
	host2.route("GET", "searchServlet", jsonResponse(`{"code":500,"message":"维护中"}`))
	host2.route("GET", "functionName=getCurrentNews", jsonResponse(`{"code":200,"data":{}}`))
	ctx2 := spider.WithCapabilities(context.Background(), host2)
	plugin2 := newTestPlugin()
	configureSource(t, ctx2, plugin2, "huasheng", "fantairuan-huasheng", nil)
	if _, err := plugin2.Search(ctx2, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "huasheng"},
			Input:   spider.SearchInput{Keyword: "x"},
		},
	}); codeOf(err) != "PROVIDER_UNAVAILABLE" {
		t.Fatalf("huashu search error = %v", err)
	}
	if _, err := plugin2.MediaGetDetail(ctx2, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "huasheng"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-huasheng:961@1"},
		},
	}); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("huashu empty detail error = %v", err)
	}
	if _, err := plugin2.MediaGetDetail(ctx2, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "huasheng"},
			Input:   spider.MediaGetDetailInput{ExternalID: "other:1@2"},
		},
	}); codeOf(err) != "INVALID_ARGUMENT" {
		t.Fatalf("huashu foreign id error = %v", err)
	}
}
