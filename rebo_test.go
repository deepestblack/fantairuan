package main

import (
	"context"
	"encoding/base64"
	"net/url"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func TestReboDefinitionAndSign(t *testing.T) {
	definition, ok := sourceDefinitionByID("fantairuan-rebo")
	if !ok || definition.Kind != sourceKindRebo {
		t.Fatalf("rebo definition = %+v", definition)
	}
	timestamp := "1798001433"
	if got := reboSign(timestamp); got != "ad5ea5020ad97ce15813c656f09854d6" {
		t.Fatalf("rebo sign = %s", got)
	}
}

func TestReboHomeCatalogSearchDetailResolve(t *testing.T) {
	plugin := newTestPlugin()
	host := newFakeHost(t)
	video := `{"vod_id":101,"vod_name":"示例剧","vod_pic":"https://img.example.com/101.jpg","vod_remarks":"全8集","type_id":10}`
	homeBody := `{"code":1,"msg":"","data":{"type_vod":[` +
		`{"type_id":-1,"type_name":"广告","vod":[{"vod_id":999,"vod_name":"广告","vod_pic":""}]},` +
		`{"type_id":0,"type_name":"精彩好剧","vod":[` + video + `]}]}}`
	listBody := `{"code":1,"msg":"","data":{"list":[` + video + `]}}`
	detailBody := `{"code":1,"msg":"","data":{"vod_id":101,"vod_name":"示例剧","vod_pic":"https://img.example.com/101.jpg","vod_class":"剧情,悬疑","vod_area":"内地","vod_year":"2026","vod_actor":"甲,乙","vod_director":"丙","vod_content":"<p>简介</p>","type_id":10,` +
		`"vod_play_list":[` +
		`{"sid":17002,"title":"加密线路","urls":[{"name":"1","url":"NBY-XMYAESabc"}]},` +
		`{"sid":17006,"title":"线路一","urls":[{"name":"1","url":"https://v.example.com/ep1.m3u8"},{"name":"2","url":"https://v.example.com/ep2.m3u8"}]}]}}`
	host.route("POST", "/v3/type/tj_vod", jsonResponse(homeBody))
	host.route("POST", "/v3/home/type_search", jsonResponse(listBody))
	host.route("POST", "/v3/home/search", jsonResponse(listBody))
	host.route("POST", "/v3/home/vod_details", jsonResponse(detailBody))
	ctx := spider.WithCapabilities(context.Background(), host)
	configureSource(t, ctx, plugin, "rebo", "fantairuan-rebo", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "rebo"}},
	})
	if err != nil || len(home.Sections) != 1 || len(home.Sections[0].MediaItems) != 1 || home.Sections[0].MediaItems[0].Title != "示例剧" {
		t.Fatalf("rebo home = %+v err=%v", home, err)
	}
	bodyBytes, _ := base64.StdEncoding.DecodeString(host.requests[0].BodyBase64)
	form, _ := url.ParseQuery(string(bodyBytes))
	if form.Get("timestamp") == "" || form.Get("sign") != reboSign(form.Get("timestamp")) {
		t.Fatalf("rebo sign form = %s", string(bodyBytes))
	}
	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "rebo"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-rebo:1",
				PageRequest:        spider.PageRequest{Cursor: "1"},
			},
		},
	})
	if err != nil || len(catalog.Items) != 1 || catalog.Items[0].ExternalID != "fantairuan-rebo:101" {
		t.Fatalf("rebo catalog = %+v err=%v", catalog, err)
	}
	search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "rebo"},
			Input:   spider.SearchInput{Keyword: "示例剧"},
		},
	})
	if err != nil || len(search.Items) != 1 {
		t.Fatalf("rebo search = %+v err=%v", search, err)
	}
	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "rebo"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-rebo:101"},
		},
	})
	if err != nil || detail.Media.Title != "示例剧" || len(detail.Credits) != 3 || len(detail.EpisodeGroups) != 1 || len(detail.EpisodeGroups[0].Episodes) != 2 {
		t.Fatalf("rebo detail = %+v err=%v", detail, err)
	}
	if detail.Media.Year == nil || *detail.Media.Year != 2026 || len(detail.Media.Genres) != 2 || detail.Media.Area == nil {
		t.Fatalf("rebo detail metadata = %+v", detail.Media)
	}
	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "rebo"},
			Input:   spider.PlaybackResolveInput{ResourceRef: detail.EpisodeGroups[0].Episodes[0].Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 || resolved.Candidates[0].URL != "https://v.example.com/ep1.m3u8" {
		t.Fatalf("rebo resolve = %+v err=%v", resolved, err)
	}
}
