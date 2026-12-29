package main

import (
	"context"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func fengyunCardFixture(id, title, remarks string) string {
	return `<a class="public-list-exp" href="/detail/` + id + `.html" title="` + title + `">` +
		`<img alt="` + title + `" data-src="https://img.example.com/` + id + `.jpg&amp;x=1">` +
		`<span class="public-list-prb hide"><i class="ft2">` + remarks + `</i></span></a>`
}

func TestFengyunDefinitionAndChallenge(t *testing.T) {
	definition, ok := sourceDefinitionByID("fantairuan-fengyun")
	if !ok || definition.Kind != sourceKindFengyun || len(definition.Categories) != 8 {
		t.Fatalf("fengyun definition = %+v", definition)
	}
	token := fengyunChallengeToken([]byte(`var t="` + strings.Repeat("a", 64) + `";document.cookie="pddf_t="+t+";max-age=7200;path=/;samesite=lax"`))
	if token != strings.Repeat("a", 64) {
		t.Fatalf("fengyun token = %q", token)
	}
	if !fengyunNeedsCaptcha([]byte("<title>系统安全验证</title>")) {
		t.Fatal("captcha detection failed")
	}
}

func TestFengyunHomeCatalogSearchDetailResolve(t *testing.T) {
	plugin := newTestPlugin()
	host := newFakeHost(t)
	token := strings.Repeat("a", 64)
	challenge := htmlResponse(`var t="` + token + `";document.cookie="pddf_t="+t+";max-age=7200;path=/;samesite=lax"`)
	card := fengyunCardFixture("76123", "她的盛焰", "更新至30集")
	homeBody := `<h2 class="this-name cor4">电视剧</h2>` + card
	ajaxBody := `{"code":1,"msg":"数据列表","page":1,"pagecount":571,"limit":20,"total":11419,"list":` +
		`[{"vod_id":83336,"vod_name":"隐瞒之事","vod_pic":"https://img.example.com/83336.jpg","vod_class":"剧情,犯罪","vod_remarks":"更新至8集","vod_year":"2026"}]}`
	labelBody := card + `<a class="page-link" href="/label/qq/page/12.html">12</a>`
	searchBody := card + `<a class="page-link" href="/search/%E5%A5%B9----------49---.html">尾页</a>`
	detailBody := `<div class="detail-pic"><img data-src="https://img.example.com/76123.jpg"></div>` +
		`<h3 class="slide-info-title hide">她的盛焰</h3><div class="slide-info hide">2026-12-23</div>` +
		`<div class="slide-info hide"><strong class="r6">类型:</strong>剧情</div>` +
		`<div class="slide-info hide"><strong class="r6">演员:</strong>马思纯,宁理</div>` +
		`<div class="slide-info hide"><strong class="r6">连载:</strong>更新至30集</div>` +
		`<div id="height_limit" class="text cor3">简介:一段剧情</div>` +
		`<div class="anthology-tab"><a class="swiper-slide" aria-label="9 / 2">蓝光2k<span class="badge">(30)</span></a>` +
		`<a class="swiper-slide" aria-label="1 / 2">自营t<span class="badge">(30)</span></a></div>` +
		`<div class="anthology-list-box"><ul><li><a href="/play/76123-9-2.html">2</a></li><li><a href="/play/76123-9-1.html">1</a></li></ul></div>` +
		`<div class="anthology-list-box"><ul><li><a href="/play/76123-1-2.html">第02集</a></li><li><a href="/play/76123-1-1.html">第01集</a></li></ul></div>`
	playBody := `var player_aaaa={"url":"https://v.example.com/ep1.m3u8","sid":1,"nid":1}</script>`
	encryptedBody := `var player_aaaa={"url":"NBY-XMYAESabc","sid":9,"nid":1}</script>`
	host.route("GET", "index.php/ajax/data", jsonResponse(ajaxBody))
	host.route("GET", "label/qq.html", htmlResponse(labelBody))
	host.route("GET", "search/-------------.html", challenge, htmlResponse(searchBody))
	host.route("GET", "detail/76123.html", htmlResponse(detailBody))
	host.route("GET", "play/76123-1-1.html", htmlResponse(playBody))
	host.route("GET", "play/76123-9-1.html", htmlResponse(encryptedBody))
	host.route("GET", "https://maihaolian.com/", challenge, htmlResponse(homeBody))
	ctx := spider.WithCapabilities(context.Background(), host)
	configureSource(t, ctx, plugin, "fengyun", "fantairuan-fengyun", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "fengyun"}},
	})
	if err != nil || len(home.Sections) != 1 || len(home.Sections[0].MediaItems) != 1 || home.Sections[0].MediaItems[0].Title != "她的盛焰" {
		t.Fatalf("fengyun home = %+v err=%v", home, err)
	}
	if host.requests[0].Headers["Cookie"] != "" || host.requests[1].Headers["Cookie"] != "pddf_t="+token {
		t.Fatalf("fengyun challenge chain = %+v", host.requests[:2])
	}
	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "fengyun"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-fengyun:1",
				PageRequest:        spider.PageRequest{Cursor: "1"},
			},
		},
	})
	if err != nil || len(catalog.Items) != 1 || catalog.Items[0].ExternalID != "fantairuan-fengyun:83336" || !catalog.HasMore {
		t.Fatalf("fengyun ajax catalog = %+v err=%v", catalog, err)
	}
	label, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "fengyun"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-fengyun:/label/qq",
				PageRequest:        spider.PageRequest{Cursor: "1"},
			},
		},
	})
	if err != nil || len(label.Items) != 1 || label.Items[0].ExternalID != "fantairuan-fengyun:76123" || !label.HasMore {
		t.Fatalf("fengyun label catalog = %+v err=%v", label, err)
	}
	search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "fengyun"},
			Input:   spider.SearchInput{Keyword: "她的盛焰"},
		},
	})
	if err != nil || len(search.Items) != 1 || !search.HasMore {
		t.Fatalf("fengyun search = %+v err=%v", search, err)
	}
	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "fengyun"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-fengyun:76123"},
		},
	})
	if err != nil || detail.Media.Title != "她的盛焰" || len(detail.Credits) != 2 || len(detail.EpisodeGroups) != 2 {
		t.Fatalf("fengyun detail = %+v err=%v", detail, err)
	}
	if detail.EpisodeGroups[0].Name != "蓝光2k" || len(detail.EpisodeGroups[0].Episodes) != 2 || detail.EpisodeGroups[0].Episodes[0].Index != 1 || detail.EpisodeGroups[0].Episodes[1].Index != 2 {
		t.Fatalf("fengyun episode order = %+v", detail.EpisodeGroups[0])
	}
	if detail.EpisodeGroups[1].Name != "自营t" || detail.Description != "一段剧情" || detail.Media.Genres == nil {
		t.Fatalf("fengyun detail groups = %+v", detail.EpisodeGroups)
	}
	groups, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "fengyun"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        "fantairuan-fengyun:76123",
				EpisodeGroupExternalID: "fantairuan-fengyun:76123:1",
			},
		},
	})
	if err != nil || groups.ExternalID != "fantairuan-fengyun:76123:1" || len(groups.Episodes) != 2 {
		t.Fatalf("fengyun play sources = %+v err=%v", groups, err)
	}
	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "fengyun"},
			Input:   spider.PlaybackResolveInput{ResourceRef: groups.Episodes[0].Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 || resolved.Candidates[0].URL != "https://v.example.com/ep1.m3u8" {
		t.Fatalf("fengyun resolve = %+v err=%v", resolved, err)
	}
}

func TestFengyunCaptchaRequired(t *testing.T) {
	plugin := newTestPlugin()
	host := newFakeHost(t)
	host.route("GET", "search/-------------.html", htmlResponse(`<title>系统安全验证</title><form action="/captcha.php?type=verify"></form>`))
	ctx := spider.WithCapabilities(context.Background(), host)
	configureSource(t, ctx, plugin, "fengyun", "fantairuan-fengyun", nil)
	_, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "fengyun"},
			Input:   spider.SearchInput{Keyword: "她的盛焰"},
		},
	})
	if codeOf(err) != "CAPTCHA_REQUIRED" {
		t.Fatalf("fengyun captcha error = %v", err)
	}
}

func TestFengyunAjaxDataWithHTMLLeadingBytes(t *testing.T) {
	body := []byte("<!doctype html><html><head>" + strings.Repeat(" ", 64) + `{"code":1,"page":1,"pagecount":571,"list":[{"vod_id":83336,"vod_name":"隐瞒之事"}]}`)
	payload, err := fengyunAjaxData(body)
	if err != nil || payload.Code != 1 || len(payload.List) != 1 || int64(payload.List[0].VodID) != 83336 {
		t.Fatalf("fengyun ajax leading bytes = %+v err=%v", payload, err)
	}
}

func TestFengyunDetailParsesBoxWithExtraAttributes(t *testing.T) {
	body := `<h3 class="slide-info-title hide">五零崽崽</h3>` +
		`<div class="anthology-tab"><a class="swiper-slide" role="group" aria-label="1 / 2">自营r<span class="badge">(2)</span></a></div>` +
		`<div class="anthology-list-box none" style=""><div><ul class="anthology-list-play size">` +
		`<li><a class="hide" href="/play/101498-1-2.html" rel="nofollow">第02集</a></li>` +
		`<li><a class="hide" href="/play/101498-1-1.html" rel="nofollow">第01集</a></li></ul></div></div>`
	detail, err := fengyunDetail(sourceDefinition{ID: "fantairuan-fengyun", BaseURL: fengyunBaseURL}, []byte(body))
	if err != nil || len(detail.EpisodeGroups) != 1 || detail.EpisodeGroups[0].Name != "自营r" || len(detail.EpisodeGroups[0].Episodes) != 2 {
		t.Fatalf("fengyun box detail = %+v err=%v", detail, err)
	}
	if detail.EpisodeGroups[0].Episodes[0].Index != 1 || detail.EpisodeGroups[0].Episodes[1].Index != 2 {
		t.Fatalf("fengyun box order = %+v", detail.EpisodeGroups[0].Episodes)
	}
}
