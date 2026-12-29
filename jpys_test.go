package main

import (
	"context"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func TestJpysSign(t *testing.T) {
	const text = "key=demo&t=123"
	if got := jpysSign(text); got != "2f3cc70f086b43ca056b5d5d3251c56e2a227949" {
		t.Fatalf("jpysSign = %s", got)
	}
}

func TestJpysDefinitionIsAvailable(t *testing.T) {
	definition, ok := sourceDefinitionByID("fantairuan-wencai")
	if !ok || definition.Kind != sourceKindJpys {
		t.Fatalf("wencai definition = %+v ok=%v", definition, ok)
	}
	if len(definition.Capabilities) != len(fullCapabilities) || len(definition.Categories) != 4 {
		t.Fatalf("wencai capabilities/categories = %+v", definition)
	}
	if definition.BaseURL != "https://www.ghw9zwp5.com/" {
		t.Fatalf("wencai base url = %q", definition.BaseURL)
	}
}

func TestJpysHomeAndCatalog(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "ghw9zwp5.com/api/mw-movie/anonymous/home/hotSearch", jsonResponse(`{
		"code":200,
		"msg":"操作成功",
		"data":[
			{"vodId":148825,"vodName":"新聊斋","vodPic":"https://img.example.com/a.jpg","vodRemarks":"(19/40)","vodVersion":"高清","vodClass":"剧情,爱情","typeId1":2},
			{"vodId":148825,"vodName":"重复","vodPic":"https://img.example.com/a.jpg"},
			{"vodId":0,"vodName":"忽略"}
		]
	}`))
	host.route("GET", "ghw9zwp5.com/api/mw-movie/anonymous/video/list", jsonResponse(`{
		"code":200,
		"msg":"操作成功",
		"data":{
			"list":[
				{"vodId":148882,"vodName":"沙丘3","vodPic":"https://img.example.com/b.jpg","vodRemarks":"枪版","vodClass":"剧情,动作,科幻","typeId1":1}
			],
			"totalCount":10000,
			"pageNum":1,
			"pageSize":48,
			"totalPage":209
		}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "wencai", "fantairuan-wencai", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "wencai"}},
	})
	if err != nil || len(home.Sections) != 2 {
		t.Fatalf("jpys home = %+v err=%v", home, err)
	}
	if home.Sections[0].ID != "fantairuan-wencai-hot" || len(home.Sections[0].MediaItems) != 1 {
		t.Fatalf("jpys home media section = %+v", home.Sections[0])
	}
	item := home.Sections[0].MediaItems[0]
	if item.ExternalID != "fantairuan-wencai:148825" || item.Title != "新聊斋" ||
		item.Kind != spider.MediaKindSeries || item.CoverURL != "https://img.example.com/a.jpg" ||
		!strings.Contains(item.Subtitle, "高清") ||
		len(item.Genres) != 2 || home.Sections[1].Type != spider.HomeSectionTypeCategoryEntry ||
		len(home.Sections[1].Categories) != 4 {
		t.Fatalf("jpys home item/section = %+v / %+v", item, home.Sections[1])
	}
	homeRequest := host.requests[0]
	if homeRequest.Headers["deviceid"] == "" || homeRequest.Headers["T"] == "" ||
		homeRequest.Headers["sign"] != jpysSign(jpysHomeSign+homeRequest.Headers["T"]) {
		t.Fatalf("jpys home headers = %+v", homeRequest.Headers)
	}

	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "wencai"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-wencai:1",
				PageRequest:        spider.PageRequest{Cursor: "1"},
			},
		},
	})
	if err != nil || len(catalog.Items) != 1 || catalog.Total == nil || *catalog.Total != 10000 ||
		!catalog.HasMore || catalog.NextCursor != "2" {
		t.Fatalf("jpys catalog = %+v err=%v", catalog, err)
	}
	if catalog.Items[0].ExternalID != "fantairuan-wencai:148882" ||
		catalog.Items[0].Kind != spider.MediaKindMovie {
		t.Fatalf("jpys catalog item = %+v", catalog.Items[0])
	}
	listRequest := host.requests[1]
	if !strings.Contains(listRequest.URL, "type1=1") ||
		!strings.Contains(listRequest.URL, "pageNum=1") ||
		listRequest.Headers["sign"] != jpysSign("area=&pageNum=1&type1=1&year="+jpysKeyParam+listRequest.Headers["T"]) {
		t.Fatalf("jpys list request = %+v", listRequest)
	}

	if _, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "wencai"},
			Input:   spider.CatalogGetContentInput{CategoryExternalID: "fantairuan-wencai:9"},
		},
	}); codeOf(err) != "INVALID_ARGUMENT" {
		t.Fatalf("jpys invalid category error = %v", err)
	}
}

func TestJpysSearchAndDetail(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "ghw9zwp5.com/api/mw-movie/anonymous/video/searchByWord", jsonResponse(`{
		"code":200,
		"data":{"result":{"list":[
			{"vodId":148882,"vodName":"沙丘3","vodPic":"https://img.example.com/b.jpg","vodRemarks":"枪版","vodClass":"剧情,动作","typeId1":1},
			{"vodId":148882,"vodName":"重复"}
		]}}
	}`))
	host.route("GET", "ghw9zwp5.com/api/mw-movie/anonymous/video/detail", jsonResponse(`{
		"code":200,
		"data":{
			"vodId":148882,"vodName":"沙丘3","vodPic":"https://img.example.com/b.jpg",
			"vodArea":"美国","vodYear":"2026","vodClass":"剧情,动作,科幻","typeId1":1,
			"vodActor":"提莫西·查拉梅,赞达亚","vodDirector":"丹尼斯·维伦纽瓦",
			"vodContent":"保罗掌控帝国。",
			"episodeList":[
				{"nid":1339485,"name":"枪版","sort":1},
				{"nid":"1339485","name":"重复"},
				{"nid":"","name":"忽略"}
			]
		}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "wencai", "fantairuan-wencai", nil)

	search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "wencai"},
			Input:   spider.SearchInput{Keyword: "爱情"},
		},
	})
	if err != nil || len(search.Items) != 1 || search.HasMore || search.Total == nil || *search.Total != 1 {
		t.Fatalf("jpys search = %+v err=%v", search, err)
	}
	if search.Items[0].Title != "沙丘3" || search.Items[0].Kind != spider.MediaKindMovie {
		t.Fatalf("jpys search item = %+v", search.Items[0])
	}
	searchRequest := host.requests[0]
	if !strings.Contains(searchRequest.URL, "keyword=%E7%88%B1%E6%83%85") ||
		searchRequest.Headers["sign"] != jpysSign("keyword=爱情&pageNum=1&pageSize=8"+jpysKeyParam+searchRequest.Headers["T"]) {
		t.Fatalf("jpys search request = %+v", searchRequest)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "wencai"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-wencai:148882"},
		},
	})
	if err != nil || detail.Media.Title != "沙丘3" || detail.Media.Year == nil || *detail.Media.Year != 2026 ||
		len(detail.Media.Area) != 1 || detail.Media.Area[0] != "美国" ||
		detail.Description != "保罗掌控帝国。" || len(detail.Credits) != 3 ||
		len(detail.EpisodeGroups) != 1 || len(detail.EpisodeGroups[0].Episodes) != 1 {
		t.Fatalf("jpys detail = %+v err=%v", detail, err)
	}
	episode := detail.EpisodeGroups[0].Episodes[0]
	if episode.Name != "枪版" || episode.ExternalID != "fantairuan-wencai:148882:1339485" ||
		episode.Resource.Kind != "spider_play_id" {
		t.Fatalf("jpys episode = %+v", episode)
	}
}

func TestJpysPlaySourcesAndResolve(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "ghw9zwp5.com/api/mw-movie/anonymous/video/detail", jsonResponse(`{
		"code":200,
		"data":{
			"vodId":148882,"vodName":"沙丘3","vodClass":"剧情","typeId1":1,
			"episodeList":[{"nid":1339485,"name":"枪版"}]
		}
	}`))
	host.route("GET", "ghw9zwp5.com/api/mw-movie/anonymous/v2/video/episode/url", jsonResponse(`{
		"code":200,
		"data":{"list":[
			{"url":"https://cdn.example.com/a/index.m3u8?auth_key=1","resolution":"1080","resolutionName":"蓝光"},
			{"url":"https://cdn.example.com/a/index.mp4","resolution":"720","resolutionName":"高清"},
			{"url":"https://cdn.example.com/a/play","resolution":"480","resolutionName":"忽略"},
			{"url":"https://cdn.example.com/a/index.mp4","resolution":"720","resolutionName":"重复"}
		]}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "wencai", "fantairuan-wencai", nil)

	group, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "wencai"},
			Input:   spider.PlaybackGetSourcesInput{MediaExternalID: "fantairuan-wencai:148882"},
		},
	})
	if err != nil || group.Name != "默认线路" || len(group.Episodes) != 1 ||
		group.Episodes[0].Name != "枪版" {
		t.Fatalf("jpys play sources = %+v err=%v", group, err)
	}

	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "wencai"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				ID:         "jpys-fantairuan-wencai-148882-1339485",
				Kind:       "spider_play_id",
				ExternalID: "fantairuan-wencai:148882:1339485",
			}},
		},
	})
	if err != nil {
		t.Fatalf("jpys resolve err = %v", err)
	}
	if len(resolved.Candidates) != 2 {
		t.Fatalf("jpys candidates = %+v", resolved.Candidates)
	}
	first := resolved.Candidates[0]
	if first.Protocol != "hls" || first.Delivery != "direct" || first.Container != "m3u8" ||
		first.MIMEType != "application/vnd.apple.mpegurl" ||
		first.Headers["Origin"] != "https://www.ghw9zwp5.com" ||
		first.Headers["Referer"] != "https://www.ghw9zwp5.com" ||
		first.Headers["User-Agent"] != jpysUserAgent {
		t.Fatalf("jpys first candidate = %+v", first)
	}
	playRequest := host.requests[1]
	if !strings.Contains(playRequest.URL, "clientType=3") ||
		!strings.Contains(playRequest.URL, "id=148882") ||
		!strings.Contains(playRequest.URL, "nid=1339485") ||
		playRequest.Headers["sign"] != jpysSign("clientType=3&id=148882&nid=1339485"+jpysKeyParam+playRequest.Headers["T"]) {
		t.Fatalf("jpys play request = %+v", playRequest)
	}
}

func TestJpysErrors(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "ghw9zwp5.com/api/mw-movie/anonymous/home/hotSearch", jsonResponse(`{
		"code":122001,"msg":"应用签名失败"
	}`))
	host.route("GET", "ghw9zwp5.com/api/mw-movie/anonymous/video/detail", jsonResponse(`{
		"code":200,"data":{"vodId":1,"vodName":"无剧集","episodeList":[]}
	}`))
	host.route("GET", "ghw9zwp5.com/api/mw-movie/anonymous/v2/video/episode/url", jsonResponse(`{
		"code":200,"data":{"list":[{"url":"https://cdn.example.com/a/play"}]}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "wencai", "fantairuan-wencai", nil)

	if _, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "wencai"}},
	}); codeOf(err) != "PROVIDER_UNAVAILABLE" {
		t.Fatalf("jpys signature error = %v", err)
	}
	if _, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "wencai"},
			Input:   spider.PlaybackGetSourcesInput{MediaExternalID: "fantairuan-wencai:1"},
		},
	}); codeOf(err) != "FILE_NOT_PLAYABLE" {
		t.Fatalf("jpys empty episodes error = %v", err)
	}
	if _, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "wencai"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				Kind: "spider_play_id", ExternalID: "fantairuan-wencai:1:2",
			}},
		},
	}); codeOf(err) != "FILE_NOT_PLAYABLE" {
		t.Fatalf("jpys unplayable url error = %v", err)
	}
}
