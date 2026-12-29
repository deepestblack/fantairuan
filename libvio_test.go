package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func libvioChallengeResponse(ts, sig string) spider.HTTPResponse {
	body := `<title>正在验证您的浏览器</title><script>var TS = "` + ts + `", SIG = "` + sig + `", DIFF = "0";</script>`
	return spider.HTTPResponse{Status: 403, BodyBase64: base64.StdEncoding.EncodeToString([]byte(body))}
}

func libvioVerifiedResponse(body string) spider.HTTPResponse {
	return spider.HTTPResponse{
		Status:     200,
		Headers:    map[string]string{"Set-Cookie": "__cdn_verified=abc; Path=/; Max-Age=1800"},
		BodyBase64: base64.StdEncoding.EncodeToString([]byte(body)),
	}
}

func TestLibvioPowAndCookieChain(t *testing.T) {
	sig := "abcdef1234567890"
	nonce, err := libvioSolvePow(`var TS = "1798001433", SIG = "` + sig + `", DIFF = "0"`)
	if err != nil {
		t.Fatalf("libvioSolvePow: %v", err)
	}
	expectedIndex := 0
	for i := 0; i < 10000; i++ {
		if strings.HasPrefix(libvioPowHash(sig, i), "0") {
			expectedIndex = i
			break
		}
	}
	if nonce != fmt.Sprintf("__cdn_pow=1798001433_auto_%d_%s", expectedIndex, sig) {
		t.Fatalf("pow cookie = %s", nonce)
	}
	verified := libvioExtractVerifiedCookie(rawHTTPResponse{
		Headers: map[string]string{"set-cookie": "__cdn_verified=abc; Path=/, __cdn_pow=; Max-Age=0"},
	})
	if verified != "__cdn_verified=abc" {
		t.Fatalf("verified cookie = %q", verified)
	}
}

func libvioPowHash(sig string, nonce int) string {
	sum := sha256.Sum256([]byte(sig + fmt.Sprint(nonce)))
	return hex.EncodeToString(sum[:])
}

func TestLibvioHomeCatalogSearchDetailResolve(t *testing.T) {
	plugin := newTestPlugin()
	host := newFakeHost(t)
	detailBody := `<div class="vod-poster__wrap"><img data-original="https://img.example.com/a.png"/></div>` +
		`<h1 class="title">第二个信号</h1>` +
		`<div class="vod-eyebrow"><span class="vod-eyebrow__item">2026</span><span class="vod-eyebrow__item">韩国</span><span class="vod-eyebrow__item">共 8 集</span><span class="vod-tag">剧情</span><span class="vod-tag">悬疑</span></div>` +
		`<div class="vod-spec-row"><dt>导演</dt><dd>安泰镇</dd></div><div class="vod-spec-row"><dt>主演</dt><dd>李帝勋,金惠秀</dd></div>` +
		`<span class="detail-content">跨时空破案</span>` +
		`<button type="button" class="detail-source-tab" data-sid="3">BD5播放 </button>` +
		`<div class="detail-source-pane" data-sid="3"><ul class="stui-content__playlist"><li><a href="/w/714893881-3-1.html" title="第01集">第01集</a></li><li><a href="/w/714893881-3-2.html" title="第02集">第02集</a></li></ul></div>` +
		`<div id="stui-play-meta" data-vod-id="714893881"></div>`
	playBody := `var player_aaaa={"url":"https://v.example.com/video.mp4","from":"vr2"}</script>`
	const ts, sig = "1798001433", "abcdef1234567890"
	challenge := libvioChallengeResponse(ts, sig)
	homeBody := `<ul class="stui-header__menu"><li><a href="/">首页</a></li><li><a href="/type/1.html">电影</a></li><li><a href="/type/2.html">剧集</a></li></ul>` +
		`<div class="stui-vodlist__box"><a class="stui-vodlist__thumb" href="/detail/714893881.html" data-original="https://img.example.com/a.png"><span class="pic-text text-right">第07集</span></a><div class="stui-vodlist__detail"><h4 class="title"><a href="/detail/714893881.html" title="第二个信号">第二个信号</a></h4></div></div></li>`
	host.route("GET", "type/1-1.html", libvioVerifiedResponse(homeBody))
	host.route("GET", "search/-------------.html", libvioVerifiedResponse(homeBody))
	host.route("GET", "detail/714893881.html", libvioVerifiedResponse(detailBody), libvioVerifiedResponse(detailBody))
	host.route("GET", "w/714893881-3-1.html", libvioVerifiedResponse(playBody), libvioVerifiedResponse(playBody))
	host.route("GET", "https://www.libvio.io/", challenge, libvioVerifiedResponse(homeBody))
	ctx := spider.WithCapabilities(context.Background(), host)
	configureSource(t, ctx, plugin, "libo", "fantairuan-libo", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "libo"}},
	})
	if err != nil || len(home.Sections) != 3 || len(home.Sections[0].MediaItems) != 1 || home.Sections[0].MediaItems[0].Title != "第二个信号" {
		t.Fatalf("libvio home = %+v err=%v", home, err)
	}
	if host.requests[0].Headers["Cookie"] != "" || host.requests[1].Headers["Cookie"] == "" {
		t.Fatalf("pow request chain = %+v", host.requests[:2])
	}
	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "libo"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-libo:1",
				PageRequest:        spider.PageRequest{Cursor: "1"},
			},
		},
	})
	if err != nil || len(catalog.Items) != 1 || catalog.Items[0].ExternalID != "fantairuan-libo:714893881" {
		t.Fatalf("libvio catalog = %+v err=%v", catalog, err)
	}
	search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "libo"},
			Input:   spider.SearchInput{Keyword: "第二个信号"},
		},
	})
	if err != nil || len(search.Items) != 1 || !strings.Contains(host.requests[len(host.requests)-1].URL, "wd=") {
		t.Fatalf("libvio search = %+v err=%v", search, err)
	}
	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "libo"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-libo:714893881"},
		},
	})
	if err != nil || detail.Media.Title != "第二个信号" || len(detail.Credits) != 3 || len(detail.EpisodeGroups) != 1 || len(detail.EpisodeGroups[0].Episodes) != 2 {
		t.Fatalf("libvio detail = %+v err=%v", detail, err)
	}
	if detail.Media.Year == nil || *detail.Media.Year != 2026 || len(detail.Media.Genres) != 2 {
		t.Fatalf("libvio detail metadata = %+v", detail.Media)
	}
	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "libo"},
			Input:   spider.PlaybackResolveInput{ResourceRef: detail.EpisodeGroups[0].Episodes[0].Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 || resolved.Candidates[0].URL != "https://v.example.com/video.mp4" {
		t.Fatalf("libvio resolve = %+v err=%v", resolved, err)
	}
}

func TestLibvioResolveReportsLoginGate(t *testing.T) {
	plugin := newTestPlugin()
	host := newFakeHost(t)
	host.route("GET", "w/714893923-4-1.html", libvioVerifiedResponse(
		`<div class="stui-player__video" data-lv-gate-code="NEED_LOGIN">当前线路需登录后观看</div>`))
	ctx := spider.WithCapabilities(context.Background(), host)
	configureSource(t, ctx, plugin, "libo", "fantairuan-libo", nil)

	_, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "libo"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				Kind:       "spider_play_id",
				ExternalID: "fantairuan-libo:714893923:4:1",
			}},
		},
	})
	if codeOf(err) != "AUTHENTICATION_REQUIRED" {
		t.Fatalf("login gate error = %v", err)
	}
}

func TestLibvioDetailParsesMultilineAttributes(t *testing.T) {
	body := `<button type="button" class="detail-source-tab" data-sid="3"
		title="再次点击切换倒序/正序">BD5播放</button>
		<div class="detail-source-pane" data-sid="3">
			<ul class="stui-content__playlist"><li>
				<a href="/w/714893881-3-1.html"
					title="第01集">第01集</a>
			</li></ul>
		</div>
		<div id="stui-play-meta" data-vod-id="714893881"></div>`
	detail, err := libvioMediaDetail(sourceDefinition{ID: "fantairuan-libo", BaseURL: "https://www.libvio.io/"}, []byte(body))
	if err != nil || len(detail.EpisodeGroups) != 1 || detail.EpisodeGroups[0].Name != "BD5播放" || len(detail.EpisodeGroups[0].Episodes) != 1 {
		t.Fatalf("libvio multiline detail = %+v err=%v", detail, err)
	}
	if detail.EpisodeGroups[0].Episodes[0].Name != "第01集" {
		t.Fatalf("libvio multiline episode = %+v", detail.EpisodeGroups[0].Episodes[0])
	}
}

func TestLibvioGetRetriesChallengeAndCachesCookie(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "detail/1.html",
		libvioChallengeResponse("1798001433", "sig-one"),
		libvioChallengeResponse("1798001434", "sig-two"),
		libvioVerifiedResponse(`<h1>ok</h1>`),
	)
	host.route("GET", "detail/2.html", libvioVerifiedResponse(`<h1>cached</h1>`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "libo", "fantairuan-libo", nil)
	state, definition, err := plugin.lookup("libo")
	if err != nil {
		t.Fatalf("lookup libo: %v", err)
	}

	body, err := plugin.libvioGet(ctx, state, definition.BaseURL+"detail/1.html")
	if err != nil || string(body) != `<h1>ok</h1>` {
		t.Fatalf("libvioGet retry body=%q err=%v", body, err)
	}
	if got := plugin.libvioCache().verifiedCookie; got != "__cdn_verified=abc" {
		t.Fatalf("libvio cached cookie = %q", got)
	}

	body, err = plugin.libvioGet(ctx, state, definition.BaseURL+"detail/2.html")
	if err != nil || string(body) != `<h1>cached</h1>` {
		t.Fatalf("libvioGet cached body=%q err=%v", body, err)
	}
	last := host.requests[len(host.requests)-1]
	if last.Headers["Cookie"] != "__cdn_verified=abc" {
		t.Fatalf("libvio cached request cookie = %q", last.Headers["Cookie"])
	}
}

func TestLibvioDetailFallsBackToSearch(t *testing.T) {
	host := newFakeHost(t)
	host.secrets = map[string]string{"cookie": "__cdn_verified=abc"}
	emptyDetail := `<div class="vod-poster__wrap"><img data-original="https://img.example.com/a.png"/></div>` +
		`<h1 class="title">第二个信号</h1>` +
		`<div id="stui-play-meta" data-vod-id="714893881"></div>`
	fullDetail := emptyDetail +
		`<button type="button" class="detail-source-tab" data-sid="3">BD5播放</button>` +
		`<div class="detail-source-pane" data-sid="3"><ul class="stui-content__playlist"><li><a href="/w/714893881-3-1.html" title="第01集">第01集</a></li></ul></div>`
	searchBody := `<div class="stui-vodlist__box"><a class="stui-vodlist__thumb" href="/detail/714893881.html" data-original="https://img.example.com/a.png"></a><div class="stui-vodlist__detail"><h4 class="title"><a href="/detail/714893881.html" title="第二个信号">第二个信号</a></h4></div></div></li>`
	host.route("GET", "detail/714893881.html", libvioVerifiedResponse(emptyDetail), libvioVerifiedResponse(fullDetail))
	host.route("GET", "search/-------------.html", libvioVerifiedResponse(searchBody))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "libo", "fantairuan-libo", nil)

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "libo"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-libo:714893881"},
		},
	})
	if err != nil || len(detail.EpisodeGroups) != 1 || len(detail.EpisodeGroups[0].Episodes) != 1 {
		t.Fatalf("libvio search fallback detail = %+v err=%v", detail, err)
	}
}
