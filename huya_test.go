package main

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func huyaTestStreamURL() string {
	payload := base64.StdEncoding.EncodeToString([]byte("secret_123"))
	return "https://stream.example.com/live/123.flv?fm=" + url.QueryEscape(payload) +
		"&wsTime=1704067200&txSecret=abc&txTime=xyz"
}

func TestHuyaRealURLDeterministic(t *testing.T) {
	got, err := huyaRealURL(huyaTestStreamURL(), time.Unix(1704067200, 0))
	sum := md5.Sum([]byte("secret_0_123_17040672000000000_1704067200"))
	parsed, parseErr := url.Parse(got)
	if err != nil || parseErr != nil || parsed.Scheme != "https" || parsed.Host != "stream.example.com" ||
		parsed.Path != "/live/123.flv" {
		t.Fatalf("huyaRealURL = %q, %v; parse error=%v", got, err, parseErr)
	}
	query := parsed.Query()
	if query.Get("wsSecret") != hex.EncodeToString(sum[:]) || query.Get("wsTime") != "1704067200" ||
		query.Get("u") != "0" || query.Get("seqid") != "17040672000000000" || query.Get("txTime") != "xyz" {
		t.Fatalf("huyaRealURL query = %v", query)
	}
	if _, err := huyaRealURL("https://stream.example.com/live/123.flv", time.Now()); err == nil {
		t.Fatal("stream URL without query must fail")
	}
}

func TestHuyaHomeUsesProfileRoom(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "www.huya.com/cache.php", jsonResponse(`{
		"data":{
			"datas":[{"profileRoom":"123","roomName":"虎牙首页","nick":"主播甲","gameFullName":"英雄联盟","screenshot":"https://img.example.com/live.jpg"}],
			"totalCount":"1","pageSize":"20","totalPage":"1"
		}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "huya", "fantairuan-huya", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "huya"}},
	})
	if err != nil || len(home.Sections) != 1 || len(home.Sections[0].MediaItems) != 1 {
		t.Fatalf("huya home = %+v err=%v", home, err)
	}
	item := home.Sections[0].MediaItems[0]
	if item.ExternalID != "fantairuan-huya:live:123" || item.Title != "虎牙首页" ||
		item.Subtitle != "英雄联盟" || item.CoverURL != "https://img.example.com/live.jpg" {
		t.Fatalf("huya home item = %+v", item)
	}
	request := host.requests[0]
	if !strings.Contains(request.URL, "m=LiveList") || !strings.Contains(request.URL, "gameId=8") ||
		!strings.Contains(request.URL, "page=1") || request.Headers["Referer"] != "https://www.huya.com/" {
		t.Fatalf("huya home request = %+v", request)
	}
}

func TestHuyaSearchIgnoresNonRoomGroups(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "search.cdn.huya.com", jsonResponse(`{
		"response":{
			"1":{"docs":[{"room_id":123,"nick":"主播甲","game_nick":"英雄联盟","game_roomName":"房间甲"}],"numFound":1},
			"3":{"docs":[{"room_id":456,"game_nick":"主播乙","game_roomName":"房间乙"}],"numFound":1},
			"1026":[{"unexpected":"array group"}],
			"1024":{"docs":[{"game_id":1,"game_name":"英雄联盟"}],"numFound":1}
		}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "huya", "fantairuan-huya", nil)

	result, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "huya"},
			Input:   spider.SearchInput{Keyword: "英雄联盟"},
		},
	})
	if err != nil || len(result.Items) != 2 {
		t.Fatalf("huya search = %+v err=%v", result, err)
	}
	if result.Items[0].ExternalID != "fantairuan-huya:live:123" ||
		result.Items[1].ExternalID != "fantairuan-huya:live:456" {
		t.Fatalf("huya search items = %+v", result.Items)
	}
}

func TestHuyaDetailPlayResolve(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "mp.huya.com/cache.php", jsonResponse(`{
		"data":{
			"liveStatus":"ON",
			"liveData":{
				"profileRoom":123,"roomName":"虎牙直播间","nick":"主播甲","gameFullName":"英雄联盟",
				"introduction":"直播简介","screenshot":"https://img.example.com/live.jpg"
			},
			"stream":{"flv":{"multiLine":[{"url":"`+huyaTestStreamURL()+`"}]}}
		}
	}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "huya", "fantairuan-huya", nil)

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "huya"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-huya:live:123"},
		},
	})
	if err != nil || detail.Media.Title != "虎牙直播间" || len(detail.EpisodeGroups) != 1 {
		t.Fatalf("huya detail = %+v err=%v", detail, err)
	}
	group, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "huya"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        detail.Media.ExternalID,
				EpisodeGroupExternalID: detail.EpisodeGroups[0].ExternalID,
			},
		},
	})
	if err != nil || len(group.Episodes) != 1 ||
		group.Episodes[0].Resource.Kind != "spider_play_id" ||
		group.Episodes[0].Resource.ExternalID != "fantairuan-huya:live:123" {
		t.Fatalf("huya play sources = %+v err=%v", group, err)
	}

	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "huya"},
			Input:   spider.PlaybackResolveInput{ResourceRef: group.Episodes[0].Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 {
		t.Fatalf("huya resolve = %+v err=%v", resolved, err)
	}
	candidate := resolved.Candidates[0]
	parsed, err := url.Parse(candidate.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "stream.example.com" ||
		parsed.Path != "/live/123.flv" {
		t.Fatalf("huya candidate url = %q err=%v", candidate.URL, err)
	}
	query := parsed.Query()
	if query.Get("wsTime") != "1704067200" || query.Get("u") != "0" ||
		query.Get("txTime") != "xyz" || len(query.Get("wsSecret")) != 32 {
		t.Fatalf("huya candidate query = %v", query)
	}
	if candidate.Protocol != "progressive" || candidate.MIMEType != "video/x-flv" ||
		candidate.Container != "flv" || candidate.Headers["Referer"] != "https://www.huya.com/" {
		t.Fatalf("huya candidate = %+v", candidate)
	}
	if len(host.requests) != 2 || !strings.Contains(host.requests[0].URL, "roomid=123") ||
		!strings.Contains(host.requests[0].URL, "m=Live") ||
		host.requests[0].Headers["Referer"] != "https://www.huya.com/" {
		t.Fatalf("huya profile requests = %+v", host.requests)
	}

	offlineHost := newFakeHost(t)
	offlineHost.route("GET", "mp.huya.com/cache.php", jsonResponse(`{
		"data":{"liveStatus":"OFF","liveData":{"profileRoom":123,"roomName":"离线直播间"}}
	}`))
	offlineCtx := spider.WithCapabilities(context.Background(), offlineHost)
	offlinePlugin := newTestPlugin()
	configureSource(t, offlineCtx, offlinePlugin, "huya", "fantairuan-huya", nil)
	_, err = offlinePlugin.PlaybackResolve(offlineCtx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "huya"},
			Input: spider.PlaybackResolveInput{ResourceRef: spider.ResourceRef{
				Kind: "spider_play_id", ExternalID: "fantairuan-huya:live:123",
			}},
		},
	})
	if codeOf(err) != "FILE_NOT_PLAYABLE" {
		t.Fatalf("huya offline resolve error = %v", err)
	}
}
