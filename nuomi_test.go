package main

import (
	"context"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func TestNuomiDefinition(t *testing.T) {
	definition, ok := sourceDefinitionByID("fantairuan-nuomi")
	if !ok || definition.Kind != sourceKindNuomi {
		t.Fatalf("nuomi definition = %+v", definition)
	}
	if len(definition.Categories) != 5 || definition.Categories[0].ID != "1" || definition.Categories[4].ID != "26" {
		t.Fatalf("nuomi categories = %+v", definition.Categories)
	}
	if definition.hasCapability("search") {
		t.Fatal("nuomi search should be unsupported: upstream template is missing")
	}
	for _, capability := range []string{"home", "catalog", "detail", "play_sources", "resolve_play"} {
		if !definition.hasCapability(capability) {
			t.Fatalf("nuomi missing capability %s", capability)
		}
	}
}

func TestNuomiHomeCatalogDetailResolve(t *testing.T) {
	plugin := newTestPlugin()
	host := newFakeHost(t)
	homeBody := `<section class="mod"><div class="mod-hd item-link"><div class="item-inner">` +
		`<div class="item-title">今日更新</div></div></div><div class="mod-bd"><div class="globalPicList">` +
		`<ul class="resize_list"><li><a href="/vod-detail-id-112229.html" title="十万狂花入梦来">` +
		`<div class="pic" style="height: 150px;"><img data-src="https://img.example.com/112229.jpg"<img src="https://img.example.com/112229.jpg"style="height:150px;"data-echo="https://img.example.com/112229.jpg">` +
		`<span class="sBottom"><span>30集全<em>10.0</em></span></span></div>` +
		`<span class="sTit">十万狂花入梦来</span></a></li></ul></div></div></section>`
	catalogBody := `<div class="globalPicList"><ul class="resize_list"><li>` +
		`<a href="/vod-detail-id-133320.html" title="人间蒸发2026"><div class="pic">` +
		`<img data-src="https://img.example.com/133320.jpg" src="https://img.example.com/133320.jpg">` +
		`<span class="sBottom"><span>HD中字<em>1.0</em></span></span></div></a></li></ul></div>`
	detailBody := `<section class="page-hd"><a href="/vod-detail-id-112229.html" title="十万狂花入梦来">` +
		`<img src="https://img.example.com/112229.jpg" alt="十万狂花入梦来"></a></section>` +
		`<h1 class="title"><a href="/vod-detail-id-112229.html" title="十万狂花入梦来">十万狂花入梦来</a></h1>` +
		`<div class="desc_item"><span>状态:&nbsp;</span><font size="2" color="red">30集全</font></div>` +
		`<div class="desc_item"><span>主演:&nbsp;</span><a target='_blank' href='<a target='_blank' href='/index.php?m=vod-search-starring-a'>孙珍妮</a>&nbsp;<a target='_blank' href='/index.php?m=vod-search-starring-b'>李宏毅</a>&nbsp;</a>&nbsp;</div>` +
		`<div class="desc_item"><span>导演:&nbsp;</span><a target='_blank' href='<a target='_blank' href='/index.php?m=vod-search-directed-c'>钟青</a>&nbsp;</a>&nbsp;</div>` +
		`<div class="desc_item"><span>更新日期:&nbsp;</span><a target="_blank" href="">2026-12-01 18:41</a></div>` +
		`<div class="desc_item"><span>年代:&nbsp;</span><a target='_blank' href='/index.php?m=vod-search-year-2026'>2026</a></div>` +
		`<article class="detail-con"><span>年代：<em>2026</em></span><p>简&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;介：一段剧情</p></article>` +
		`<div class="numList"><ul>` +
		`<li><a href="/vod-play-id-112229-src-1-num-2.html" target="_self" title="ep2">第02集</a></li>` +
		`<li><a href="/vod-play-id-112229-src-1-num-1.html" target="_self" title="ep1">第01集</a></li>` +
		`<li><a href="/vod-play-id-112229-src-2-num-1.html" target="_self" title="ep1">第01集</a></li>` +
		`</ul></div>`
	playBody := `<script>var mac_url='第01集$https://v.example.com/ep1.m3u8#第02集$https://v.example.com/ep2.m3u8$$$第01集$https://v.example.com/line2-ep1.m3u8#第02集$https://v.example.com/line2-ep2.m3u8';</script>`
	host.route("GET", "m=vod-list-id-1-pg-2-", htmlResponse(catalogBody))
	host.route("GET", "vod-detail-id-112229.html", htmlResponse(detailBody))
	host.route("GET", "vod-play-id-112229-src-2-num-1.html", htmlResponse(playBody))
	host.route("GET", "https://vip.wwgz.cn:5200/", htmlResponse(homeBody))
	ctx := spider.WithCapabilities(context.Background(), host)
	configureSource(t, ctx, plugin, "nuomi", "fantairuan-nuomi", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "nuomi"}},
	})
	if err != nil || len(home.Sections) != 1 || len(home.Sections[0].MediaItems) != 1 {
		t.Fatalf("nuomi home = %+v err=%v", home, err)
	}
	homeItem := home.Sections[0].MediaItems[0]
	if home.Sections[0].Title != "🍓糯米┃秒播 · 今日更新" || homeItem.Title != "十万狂花入梦来" ||
		homeItem.Subtitle != "30集全" || homeItem.CoverURL != "https://img.example.com/112229.jpg" ||
		homeItem.ExternalID != "fantairuan-nuomi:112229" {
		t.Fatalf("nuomi home item = %+v section=%+v", homeItem, home.Sections[0])
	}

	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "nuomi"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-nuomi:1",
				PageRequest:        spider.PageRequest{Cursor: "2"},
			},
		},
	})
	if err != nil || len(catalog.Items) != 1 || catalog.Items[0].ExternalID != "fantairuan-nuomi:133320" ||
		catalog.Items[0].Title != "人间蒸发2026" || catalog.Items[0].Subtitle != "HD中字" || catalog.HasMore {
		t.Fatalf("nuomi catalog = %+v err=%v", catalog, err)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "nuomi"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-nuomi:112229"},
		},
	})
	if err != nil || detail.Media.Title != "十万狂花入梦来" || detail.Media.Subtitle != "30集全" ||
		detail.Media.Year == nil || *detail.Media.Year != 2026 || detail.Description != "一段剧情" ||
		detail.Media.CoverURL != "https://img.example.com/112229.jpg" {
		t.Fatalf("nuomi detail = %+v err=%v", detail, err)
	}
	if len(detail.Credits) != 3 || len(detail.EpisodeGroups) != 2 {
		t.Fatalf("nuomi detail credits/groups = %+v / %+v", detail.Credits, detail.EpisodeGroups)
	}
	first := detail.EpisodeGroups[0]
	if first.ExternalID != "fantairuan-nuomi:112229:1" || first.Name != "线路1" || len(first.Episodes) != 2 ||
		first.Episodes[0].Name != "第01集" || first.Episodes[1].Name != "第02集" ||
		first.Episodes[0].Index != 1 || first.Episodes[1].Index != 2 {
		t.Fatalf("nuomi first group = %+v", first)
	}

	groups, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "nuomi"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        "fantairuan-nuomi:112229",
				EpisodeGroupExternalID: "fantairuan-nuomi:112229:2",
			},
		},
	})
	if err != nil || groups.ExternalID != "fantairuan-nuomi:112229:2" || len(groups.Episodes) != 1 {
		t.Fatalf("nuomi play sources = %+v err=%v", groups, err)
	}
	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "nuomi"},
			Input:   spider.PlaybackResolveInput{ResourceRef: groups.Episodes[0].Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 || resolved.Candidates[0].URL != "https://v.example.com/line2-ep1.m3u8" ||
		resolved.Candidates[0].Protocol != "hls" || resolved.Candidates[0].Headers["Referer"] != "https://vip.wwgz.cn:5200/" {
		t.Fatalf("nuomi resolve = %+v err=%v", resolved, err)
	}

	_, err = plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "nuomi"},
			Input:   spider.SearchInput{Keyword: "十万"},
		},
	})
	if codeOf(err) != "UNSUPPORTED_CAPABILITY" {
		t.Fatalf("nuomi search error = %v", err)
	}
}

func TestNuomiPlayURLParsing(t *testing.T) {
	body := []byte(`<script>var mac_url='第01集$https://v.example.com/a.m3u8?a=1&amp;b=2#第02集$https://v.example.com/b.m3u8$$$第01集$https://v.example.com/c.m3u8';</script>`)
	first, err := nuomiPlayURL(body, 1, 1)
	if err != nil || first != "https://v.example.com/a.m3u8?a=1&b=2" {
		t.Fatalf("nuomi play url first = %q err=%v", first, err)
	}
	second, err := nuomiPlayURL(body, 2, 1)
	if err != nil || second != "https://v.example.com/c.m3u8" {
		t.Fatalf("nuomi play url second = %q err=%v", second, err)
	}
	if _, err := nuomiPlayURL(body, 3, 1); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("nuomi play url missing group error = %v", err)
	}
	if _, err := nuomiPlayURL(body, 1, 3); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("nuomi play url missing episode error = %v", err)
	}
	if _, err := nuomiPlayURL([]byte(`<script>var x=1;</script>`), 1, 1); codeOf(err) != "FILE_NOT_PLAYABLE" {
		t.Fatalf("nuomi play url missing mac_url error = %v", err)
	}
}
