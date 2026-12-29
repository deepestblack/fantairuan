package main

import (
	"context"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func challengeResponse(body string) spider.HTTPResponse {
	return spider.HTTPResponse{
		Status:     403,
		Headers:    map[string]string{"Cf-Mitigated": "challenge"},
		BodyBase64: encodeBody(body),
	}
}

func stubCloudDrive(host *fakeHost) {
	host.cloudFn = func(req spider.CapabilityRequest) (map[string]any, error) {
		switch req.Capability {
		case "cloud_drive.accounts.list":
			provider, _ := req.Input["provider"].(string)
			return map[string]any{
				"accounts": []any{map[string]any{
					"account_handle": "acc-" + provider,
					"status":         "authorized",
				}},
			}, nil
		case "cloud_drive.share.read":
			switch req.Operation {
			case "register_share":
				return map[string]any{"cloud_resource_id": "cr-test"}, nil
			case "list_files":
				return map[string]any{
					"items": []any{
						map[string]any{"file_id": "readme", "name": "readme.txt"},
						map[string]any{"file_id": "f2", "name": "ep2.mp4", "mime_type": "video/mp4", "size": float64(2048)},
						map[string]any{"file_id": "f1", "name": "ep1.mkv", "size": float64(1024)},
					},
					"has_more": false,
				}, nil
			}
		}
		return nil, &spider.BusinessError{DomainCode: "UNSUPPORTED_CAPABILITY", Message: "unexpected capability"}
	}
}

func TestWoggFlowAndCloudDriveMapping(t *testing.T) {
	catalogHTML := `<div class="module-item">` +
		`<img data-src="https://img.example.com/a.jpg">` +
		`<a href="/voddetail/101.html" title="玩偶剧A">` +
		`<div class="module-item-text">更新至3集</div>` +
		`<div class="module-item-caption"><span>2024</span><span>中国</span><span>内地</span></div>` +
		`<span class="video-class">剧集</span></div>` +
		`<div class="module-item"><a href="/voddetail/101.html" title="重复项"></a></div>` +
		`<div class="module-item"><a href="/voddetail/102.html" title="玩偶电影B"></a></div>` +
		`<script>$(".mac_total").text('200');</script>`
	searchHTML := `<div class="module-search-item">` +
		`<img data-src="/db.php?url=https://img.example.com/s.jpg">` +
		`<a class="video-serial" href="/voddetail/201.html" title="搜索剧">4K</a>` +
		`<a href="/vodtype/2.html" title="剧集" class="tag-link">` +
		`<div class="video-info-item">搜索简介</div></div>` +
		`<div class="module-search-item"><a class="video-serial" href="/voddetail/201.html" title="重复">重复</a></div>` +
		`<script>$(".mac_total").text('1');</script>`
	detailHTML := `<img data-src="https://img.example.com/d.jpg">` +
		`<h1 class="page-title">玩偶剧A</h1>` +
		`<a href="/vodtype/2.html" title="剧集" class="tag-link">` +
		`<p class="sqjj_a">玩偶剧情简介</p>` +
		`<a data-clipboard-text="https://pan.quark.cn/s/aaa"></a>` +
		`<a data-clipboard-text="https://pan.quark.cn/s/aaa"></a>` +
		`<a data-clipboard-text="https://pan.xunlei.com/s/xxx"></a>` +
		`<a data-clipboard-text="https://pan.baidu.com/s/1bbb?pwd=ab12"></a>`

	host := newFakeHost(t)
	host.route("GET", "vodshow/1--------2---.html", htmlResponse(catalogHTML))
	host.route("GET", "vodshow/1-----------.html", htmlResponse(catalogHTML))
	host.route("GET", "vodsearch/", htmlResponse(searchHTML))
	host.route("GET", "voddetail/101.html", htmlResponse(detailHTML))
	stubCloudDrive(host)
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "wogg", "fantairuan-wogg", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "wogg"}},
	})
	if err != nil || len(home.Sections) != 2 || len(home.Sections[0].MediaItems) != 2 {
		t.Fatalf("wogg home = %+v err=%v", home, err)
	}
	if home.Sections[0].MediaItems[0].ExternalID != "fantairuan-wogg:101" ||
		home.Sections[0].MediaItems[0].Year == nil || *home.Sections[0].MediaItems[0].Year != 2024 {
		t.Fatalf("wogg home item = %+v", home.Sections[0].MediaItems[0])
	}

	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "wogg"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-wogg:1",
				PageRequest:        spider.PageRequest{Cursor: "2"},
			},
		},
	})
	if err != nil || len(catalog.Items) != 2 || !catalog.HasMore || catalog.NextCursor != "3" {
		t.Fatalf("wogg catalog = %+v err=%v", catalog, err)
	}

	search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "wogg"},
			Input:   spider.SearchInput{Keyword: "搜索"},
		},
	})
	if err != nil || len(search.Items) != 1 || search.Items[0].Title != "搜索剧" {
		t.Fatalf("wogg search = %+v err=%v", search, err)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "wogg"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-wogg:101"},
		},
	})
	if err != nil || detail.Media.Title != "玩偶剧A" || detail.EpisodeGroups == nil || len(detail.EpisodeGroups) != 2 {
		t.Fatalf("wogg detail = %+v err=%v", detail, err)
	}
	if detail.EpisodeGroups[0].Name != "夸克" || detail.EpisodeGroups[1].Name != "百度" {
		t.Fatalf("wogg groups = %+v", detail.EpisodeGroups)
	}
	first := detail.EpisodeGroups[0]
	if len(first.Episodes) != 2 || first.Episodes[0].Name != "ep1" || first.Episodes[1].Name != "ep2" {
		t.Fatalf("wogg episodes = %+v", first.Episodes)
	}
	resource := first.Episodes[0].Resource
	if resource.Kind != "cloud_file" || resource.Provider != "quark" ||
		resource.ExternalID != "f1" || resource.AccountHandle != "acc-quark" {
		t.Fatalf("wogg resource = %+v", resource)
	}
	if first.Episodes[0].Size == nil || *first.Episodes[0].Size != 1024 {
		t.Fatalf("wogg episode size = %+v", first.Episodes[0])
	}
}

func TestSeedFlowChallengeCookieAndShareDedupe(t *testing.T) {
	homeHTML := `<div class="cover">` +
		`<a class="image" href="/movies/42/" title="种子电影"><img src="/img/42.jpg"></a>` +
		`<li>2024 / 电影 / 美国</li>` +
		`<li>类型: <a title="科幻" href="/type/1">科幻</a></li>` +
		`<span class="next"><a href="?page=2">下一页</a></span></div>`
	detailHTML := `<meta property="og:image" content="https://img.example.com/seed.jpg">` +
		`<h1>种子电影</h1>` +
		`<p>类型: <a title="科幻">科幻</a></p>` +
		`<a href="/link_start/1" title="线路一"></a>` +
		`<a href="/link_start/1" title="重复"></a>` +
		`<a href="/link_start/2" title="线路二"></a>` +
		`<a href="/link_start/3" title="线路三"></a>`

	host := newFakeHost(t)
	host.secrets = map[string]string{"cookie": "cf_clearance=test-cookie"}
	host.route("GET", "sidhub.cc/movies/42/", challengeResponse("just a moment..."), htmlResponse(detailHTML))
	host.route("GET", "sidhub.cc/link_start/1", htmlResponse(`<script>var panLink = "https://pan.quark.cn/s/seed1";</script>`))
	host.route("GET", "sidhub.cc/link_start/2", htmlResponse(`<script>var panLink = "https://pan.xunlei.com/s/seed-x";</script>`))
	host.route("GET", "sidhub.cc/link_start/3", htmlResponse(`<script>var panLink = "https://pan.quark.cn/s/seed1";</script>`))
	host.route("GET", "sidhub.cc/categories/1/movies/", htmlResponse(homeHTML))
	host.route("GET", "sidhub.cc/", htmlResponse(homeHTML))
	stubCloudDrive(host)
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "seed", "fantairuan-seed", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "seed"}},
	})
	if err != nil || len(home.Sections) != 2 || len(home.Sections[0].MediaItems) != 1 {
		t.Fatalf("seed home = %+v err=%v", home, err)
	}
	item := home.Sections[0].MediaItems[0]
	if item.ExternalID != "fantairuan-seed:42" || item.Title != "种子电影" ||
		item.Year == nil || *item.Year != 2024 || item.CoverURL != "https://sidhub.cc/img/42.jpg" {
		t.Fatalf("seed item = %+v", item)
	}

	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "seed"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-seed:1",
				PageRequest:        spider.PageRequest{Cursor: "2"},
			},
		},
	})
	if err != nil || len(catalog.Items) != 1 || !catalog.HasMore {
		t.Fatalf("seed catalog = %+v err=%v", catalog, err)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "seed"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-seed:42"},
		},
	})
	if err != nil || detail.Media.Title != "种子电影" || detail.EpisodeGroups == nil || len(detail.EpisodeGroups) != 1 {
		t.Fatalf("seed detail = %+v err=%v", detail, err)
	}
	if detail.EpisodeGroups[0].Name != "夸克" || len(detail.EpisodeGroups[0].Episodes) != 2 {
		t.Fatalf("seed groups = %+v", detail.EpisodeGroups)
	}

	challengeRequests := 0
	for _, request := range host.requests {
		if !strings.Contains(request.URL, "sidhub.cc/movies/42/") {
			continue
		}
		challengeRequests++
		if challengeRequests == 1 && request.Headers["Cookie"] != "" {
			t.Fatalf("first challenge request sent cookie: %+v", request.Headers)
		}
		if challengeRequests == 2 && request.Headers["Cookie"] != "cf_clearance=test-cookie" {
			t.Fatalf("retry request cookie = %q", request.Headers["Cookie"])
		}
	}
	if challengeRequests != 2 {
		t.Fatalf("challenge requests = %d, want 2", challengeRequests)
	}
}

func TestHanjuOvhiddenListAndPlayDedupe(t *testing.T) {
	homeHTML := `<div class="module-item ovhidden">` +
		`<a href="/hanxiaoquan/77.html" title="韩剧甲"><img data-src="/img/77.jpg"></a>` +
		`<div class="module-item-caption"><span>2025</span><span>韩国</span><span>韩剧</span></div>` +
		`<div class="module-item-style video-text">剧情介绍</div></div>` +
		`<div class="module-item ovhidden"><a href="/hanxiaoquan/77.html" title="重复"></a></div>`
	detailHTML := `<h1 class="page-title">韩剧甲</h1>` +
		`<a href="/play/77-1-2.html">第2集</a>` +
		`<a href="/play/77-1-2.html">第2集重复</a>` +
		`<a href="/play/77-1-1.html">第1集</a>` +
		`<a href="/play/77-2-1.html">线路二第1集</a>`

	host := newFakeHost(t)
	host.route("GET", "jennyhow.com/hanxiaoquan/77.html", htmlResponse(detailHTML))
	host.route("GET", "jennyhow.com/", htmlResponse(homeHTML))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "hanju", "fantairuan-hanju", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "hanju"}},
	})
	if err != nil || len(home.Sections) != 2 || len(home.Sections[0].MediaItems) != 1 {
		t.Fatalf("hanju home = %+v err=%v", home, err)
	}
	if home.Sections[0].MediaItems[0].Title != "韩剧甲" ||
		home.Sections[0].MediaItems[0].Year == nil || *home.Sections[0].MediaItems[0].Year != 2025 {
		t.Fatalf("hanju item = %+v", home.Sections[0].MediaItems[0])
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "hanju"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-hanju:77"},
		},
	})
	if err != nil || len(detail.EpisodeGroups) != 2 || len(detail.EpisodeGroups[0].Episodes) != 2 {
		t.Fatalf("hanju detail = %+v err=%v", detail, err)
	}
}

func TestBiteListAndEpisodeDedupe(t *testing.T) {
	homeHTML := `<a class="block" href="/play/slug-a" data-title="比特剧A" data-subtitle="更新至2集">` +
		`<img src="/img/a.jpg" alt="备用名"></a>` +
		`<a class="block" href="/play/slug-a" data-title="重复"></a>` +
		`<a class="block" href="/play/slug-b" data-title="比特电影B"></a>`
	detailHTML := `<meta property="og:title" content="比特剧A - 在线播放">` +
		`<script>const config = {lineName: '线路甲'};</script>` +
		`<a href="/play/slug-a-ep1" @click.prevent="go($el.getAttribute('href'))" class="episode-link relative"` +
		` data-line="1" data-episode="1" :class="{ 'active': isActive(1, 1) }">第1集</a>` +
		`<a class="episode-link" data-line="1" data-episode="1" href="/play/slug-a-ep1">第1集重复</a>` +
		`<a class="episode-link" data-line="1" data-episode="2" href="#" dataid="slug-a-ep2">第2集</a>`

	host := newFakeHost(t)
	host.route("GET", "bttwo.life/play/slug-a", htmlResponse(detailHTML))
	host.route("GET", "bttwo.life/", htmlResponse(homeHTML))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "bite", "fantairuan-bite", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "bite"}},
	})
	if err != nil || len(home.Sections) != 2 || len(home.Sections[0].MediaItems) != 2 {
		t.Fatalf("bite home = %+v err=%v", home, err)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "bite"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-bite:slug-a"},
		},
	})
	if err != nil || detail.Media.Title != "比特剧A" || len(detail.EpisodeGroups) != 1 {
		t.Fatalf("bite detail = %+v err=%v", detail, err)
	}
	group := detail.EpisodeGroups[0]
	if group.Name != "线路甲" || len(group.Episodes) != 2 {
		t.Fatalf("bite group = %+v", group)
	}
	if group.Episodes[1].Resource.URI != "https://www.bttwo.life/play/slug-a-ep2" {
		t.Fatalf("bite episode fallback = %+v", group.Episodes[1])
	}
}
