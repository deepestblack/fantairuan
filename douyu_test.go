package main

import (
	"context"
	"encoding/base64"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func TestDouyuAuth(t *testing.T) {
	got := douyuAuth(123, 1700000000, 0, "testrand", "testkey", 2)
	if got != "23f7ecd8de3a39e784c9938a5ccc0ec1" {
		t.Fatalf("douyuAuth = %s", got)
	}
}

func TestDouyuHomeCatalogAndDetailResolve(t *testing.T) {
	host := newFakeHost(t)
	host.route("GET", "m.douyu.com/api/home/mix", jsonResponse(`{
		"code":0,
		"data":[
			{"tabName":"热门","shortName":"热门","list":[
				{"roomId":123,"roomName":"斗鱼直播间","roomSrc":"https://img.example.com/d.jpg","nickname":"主播乙","hn":"1.2万","cateName":"英雄联盟"}
			]},
			{"tabName":"空","shortName":"空","list":[]}
		]
	}`))
	host.route("GET", "m.douyu.com/api/room/list", jsonResponse(`{
		"code":0,
		"data":{"list":[
			{"rid":456,"roomName":"LOL直播间","nickname":"主播丙","cate2Name":"LOL"}
		],"nowPage":1,"pageCount":3}
	}`))
	host.route("GET", "m.douyu.com/api/room/info", jsonResponse(`{
		"code":0,
		"data":{"roomInfo":{
			"rid":123,"roomName":"斗鱼直播间","roomSrc":"https://img.example.com/d.jpg",
			"nickname":"主播乙","hn":"1.2万","cateName":"英雄联盟"
		}}
	}`))
	host.route("GET", "www.douyu.com/wgapi/livenc/liveweb/websec/getEncryption", jsonResponse(`{
		"error":0,
		"data":{"key":"testkey","rand_str":"testrand","enc_time":2,"is_special":0,"enc_data":"encdata"}
	}`))
	host.route("POST", "www.douyu.com/lapi/live/getH5PlayV1/123", jsonResponse(`{
		"error":0,
		"data":{"rtmp_url":"http://cdn.example.com/live","rtmp_live":"123.flv?token=abc"}
	}`))

	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "douyu", "fantairuan-douyu", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "douyu"}},
	})
	if err != nil || len(home.Sections) != 2 || len(home.Sections[0].Categories) != 11 ||
		len(home.Sections[1].MediaItems) != 1 {
		t.Fatalf("douyu home = %+v err=%v", home, err)
	}
	homeItem := home.Sections[1].MediaItems[0]
	if homeItem.ExternalID != "fantairuan-douyu:live:123" || homeItem.Title != "斗鱼直播间" ||
		homeItem.Subtitle != "主播乙 · 英雄联盟" || homeItem.Summary != "热度 1.2万" {
		t.Fatalf("douyu home item = %+v", homeItem)
	}

	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "douyu"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-douyu:LOL",
				PageRequest:        spider.PageRequest{Cursor: "1"},
			},
		},
	})
	if err != nil || len(catalog.Items) != 1 || catalog.Items[0].ExternalID != "fantairuan-douyu:live:456" ||
		!catalog.HasMore || catalog.NextCursor != "2" {
		t.Fatalf("douyu catalog = %+v err=%v", catalog, err)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "douyu"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-douyu:live:123"},
		},
	})
	if err != nil || detail.Media.Title != "斗鱼直播间" || len(detail.EpisodeGroups) != 1 {
		t.Fatalf("douyu detail = %+v err=%v", detail, err)
	}
	group, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "douyu"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        detail.Media.ExternalID,
				EpisodeGroupExternalID: detail.EpisodeGroups[0].ExternalID,
			},
		},
	})
	if err != nil || len(group.Episodes) != 1 ||
		group.Episodes[0].Resource.Kind != "spider_play_id" ||
		group.Episodes[0].Resource.ExternalID != "fantairuan-douyu:live:123" {
		t.Fatalf("douyu play sources = %+v err=%v", group, err)
	}

	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "douyu"},
			Input:   spider.PlaybackResolveInput{ResourceRef: group.Episodes[0].Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 ||
		resolved.Candidates[0].URL != "https://cdn.example.com/live/123.flv?token=abc" {
		t.Fatalf("douyu resolve = %+v err=%v", resolved, err)
	}
	candidate := resolved.Candidates[0]
	if candidate.Protocol != "progressive" || candidate.MIMEType != "video/x-flv" ||
		candidate.Container != "flv" || candidate.Headers["Referer"] != "https://www.douyu.com/" {
		t.Fatalf("douyu candidate = %+v", candidate)
	}

	if len(host.requests) != 5 {
		t.Fatalf("douyu requests = %d", len(host.requests))
	}
	encryptionRequest := host.requests[3]
	if !strings.Contains(encryptionRequest.URL, "/wgapi/livenc/liveweb/websec/getEncryption") ||
		!strings.Contains(encryptionRequest.URL, "did="+douyuDeviceID) ||
		encryptionRequest.Headers["Referer"] != "https://www.douyu.com/" {
		t.Fatalf("douyu encryption request = %+v", encryptionRequest)
	}
	playRequest := host.requests[4]
	body, decodeErr := base64.StdEncoding.DecodeString(playRequest.BodyBase64)
	if playRequest.Method != "POST" || decodeErr != nil ||
		!strings.Contains(playRequest.URL, "/lapi/live/getH5PlayV1/123") ||
		playRequest.Headers["Referer"] != "https://www.douyu.com/123" {
		t.Fatalf("douyu play request = %+v body=%s", playRequest, body)
	}
	form, parseErr := url.ParseQuery(string(body))
	if parseErr != nil || form.Get("enc_data") != "encdata" ||
		form.Get("did") != douyuDeviceID || form.Get("cdn") != "" ||
		form.Get("ver") != "Douyu_new" || form.Get("rate") != "-1" ||
		form.Get("hevc") != "0" || form.Get("fa") != "0" || form.Get("ive") != "0" {
		t.Fatalf("douyu play form = %v err=%v", form, parseErr)
	}
	timestamp, parseErr := strconv.ParseInt(form.Get("tt"), 10, 64)
	if parseErr != nil || form.Get("auth") != douyuAuth(123, timestamp, 0, "testrand", "testkey", 2) {
		t.Fatalf("douyu auth form = %v err=%v", form, parseErr)
	}
}
