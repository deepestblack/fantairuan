package main

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/deepestblack/fantairuan/generated/go/common"
	"github.com/deepestblack/fantairuan/generated/go/livedomain"
	"github.com/deepestblack/fantairuan/generated/go/liveproviderprotocol"
	"github.com/deepestblack/fantairuan/sdk/liveprovider"
	"github.com/deepestblack/fantairuan/sdk/spider"
)

func TestDecodeTVBoxLives(t *testing.T) {
	payload := []byte(`{
		// live config
		"sites": [{"key":"bili","name":"B站"}],
		"lives": [
			{"name":"综合","type":0,"url":"https://list.example/a.m3u","ua":"customUA","timeout":5},
		],
	}`)
	config, err := decodeTVBox(append([]byte("\xef\xbb\xbf"), payload...))
	if err != nil {
		t.Fatalf("decode jsonc: %v", err)
	}
	if len(config.Lives) != 1 || config.Lives[0].Name != "综合" ||
		config.Lives[0].UA != "customUA" || config.Lives[0].Timeout != 5 ||
		config.Lives[0].URL != "https://list.example/a.m3u" {
		t.Fatalf("lives = %+v", config.Lives)
	}

	encoded := base64.StdEncoding.EncodeToString(append([]byte("\xef\xbb\xbf"), payload...))
	jpeg := append([]byte{0xFF, 0xD8, 0x11, 0xFF, 0xD9, '*', '*'}, []byte("\n"+encoded)...)
	decoded, err := decodeTVBox(jpeg)
	if err != nil || len(decoded.Lives) != 1 || decoded.Lives[0].Name != "综合" {
		t.Fatalf("jpeg config = %+v err=%v", decoded, err)
	}

	if _, err := decodeTVBox([]byte("not a tvbox config")); codeOf(err) != "PARSE_ERROR" {
		t.Fatalf("invalid config error = %v", err)
	}
}

func TestParseM3ULiveSource(t *testing.T) {
	body := []byte("\ufeff#EXTM3U\r\n" +
		"#EXTINF:-1 tvg-chno=\"1\" tvg-logo=\"logo.png\" group-title=\"央视\",CCTV-1\r\n" +
		"#EXTVLCOPT:http-user-agent=optUA\r\n" +
		"#EXTVLCOPT:http-referrer=http://ref\r\n" +
		"http://example.com/live.m3u8|User-Agent=pipeUA&Referer=http%3A%2F%2Fpipe\r\n" +
		"#EXTINF:-1,地方台\r\n" +
		"#EXTGRP:地方\r\n" +
		"/relative/live.m3u8\r\n")
	entries := parseM3U(body, "https://example.com/list.m3u", "default")
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	first := entries[0]
	if first.Name != "CCTV-1" || first.Group != "央视" || first.Logo != "logo.png" ||
		first.Number == nil || *first.Number != 1 ||
		first.URL != "http://example.com/live.m3u8" ||
		first.UserAgent != "pipeUA" || first.Referer != "http://pipe" {
		t.Fatalf("first = %+v", first)
	}
	second := entries[1]
	if second.Name != "地方台" || second.Group != "地方" ||
		second.URL != "https://example.com/relative/live.m3u8" ||
		second.UserAgent != "default" || second.Referer != "" {
		t.Fatalf("second = %+v", second)
	}
	if got := absoluteHTTPURL("https://example.com/list.m3u", "logo.png"); got != "https://example.com/logo.png" {
		t.Fatalf("absolute logo = %q", got)
	}

	protocols := map[string]livedomain.LiveStreamProtocol{
		"https://example.com/a.M3U8?token=1": livedomain.LiveStreamProtocolHls,
		"rtmp://example.com/live":            livedomain.LiveStreamProtocolRtmp,
		"rtsp://example.com/live":            livedomain.LiveStreamProtocolRtsp,
		"https://example.com/a.mpd":          livedomain.LiveStreamProtocolDash,
		"https://example.com/a.ts":           livedomain.LiveStreamProtocolMpegts,
		"https://example.com/a":              livedomain.LiveStreamProtocolOther,
	}
	for raw, want := range protocols {
		if got, ok := liveProtocol(raw); !ok || got != want {
			t.Fatalf("liveProtocol(%q) = %q, %v; want %q", raw, got, ok, want)
		}
	}
	if _, ok := liveProtocol("ftp://example.com/a"); ok {
		t.Fatal("ftp should not be playable")
	}
}

func TestLiveSourceConfigureValidationAndRelease(t *testing.T) {
	plugin := &livePlugin{vodPlugin: newVodPlugin()}
	configure := func(sourceID string, config liveproviderprotocol.SourceConfigureInputConfig, definition string) (livedomain.LiveSourceInfo, error) {
		return plugin.SourceConfigure(context.Background(), liveprovider.Request[liveproviderprotocol.SourceConfigureInput]{
			Context: liveprovider.RequestContext{LiveSourceID: sourceID},
			Input: liveproviderprotocol.SourceConfigureInput{
				SourceDefinitionId: definition,
				Config:             config,
			},
		})
	}
	for name, run := range map[string]func() error{
		"wrong definition": func() error {
			_, err := configure("live-1", liveproviderprotocol.SourceConfigureInputConfig{"config_url": "https://config.example/tv"}, "other")
			return err
		},
		"missing scope": func() error {
			_, err := configure("", liveproviderprotocol.SourceConfigureInputConfig{"config_url": "https://config.example/tv"}, liveSourceDefinitionID)
			return err
		},
		"invalid config url": func() error {
			_, err := configure("live-1", liveproviderprotocol.SourceConfigureInputConfig{"config_url": "ftp://config.example/tv"}, liveSourceDefinitionID)
			return err
		},
	} {
		if err := run(); codeOf(err) != "INVALID_ARGUMENT" {
			t.Fatalf("%s error = %v", name, err)
		}
	}

	info, err := configure("live-1", liveproviderprotocol.SourceConfigureInputConfig{"config_url": "https://config.example/tv"}, liveSourceDefinitionID)
	if err != nil {
		t.Fatalf("configure: %v", err)
	}
	if info.Name != "饭太软直播" || len(info.Capabilities) != 2 ||
		info.Capabilities[0] != livedomain.LiveCapabilityIdLiveCatalog ||
		info.Capabilities[1] != livedomain.LiveCapabilityIdLiveResolve ||
		len(info.InputFormats) != 1 || info.InputFormats[0] != "m3u" {
		t.Fatalf("live source info = %+v", info)
	}
	if _, err := configure("live-default", nil, liveSourceDefinitionID); err != nil {
		t.Fatalf("configure default: %v", err)
	}
	if state := plugin.live["live-default"]; state.configURL != defaultLiveConfigURL {
		t.Fatalf("default live config = %+v", state)
	}

	released, err := plugin.SourceRelease(context.Background(), liveprovider.Request[liveproviderprotocol.SourceReleaseInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
	})
	if err != nil || !released.Released {
		t.Fatalf("release = %+v err=%v", released, err)
	}
	if _, ok := plugin.live["live-1"]; ok {
		t.Fatal("release must remove the live source state")
	}
}

func TestLiveSourceCatalogAndResolve(t *testing.T) {
	plugin := &livePlugin{vodPlugin: newVodPlugin()}
	if _, err := plugin.SourceConfigure(context.Background(), liveprovider.Request[liveproviderprotocol.SourceConfigureInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
		Input: liveproviderprotocol.SourceConfigureInput{
			SourceDefinitionId: liveSourceDefinitionID,
			Config:             liveproviderprotocol.SourceConfigureInputConfig{"config_url": "https://config.example/tv"},
		},
	}); err != nil {
		t.Fatalf("configure: %v", err)
	}

	host := newFakeHost(t)
	host.route("GET", "config.example/tv", jsonResponse(`{"lives":[
		{"name":"跳过","type":1,"url":"https://skip.example/x.m3u"},
		{"name":"综合","type":0,"url":"https://list.example/a.m3u"}
	]}`))
	host.route("GET", "list.example/a.m3u", htmlResponse("\ufeff#EXTM3U\n"+
		"#EXTINF:-1 tvg-chno=\"1\" group-title=\"央视\" tvg-logo=\"logo.png\",CCTV-1\n"+
		"https://live.example/cctv1.m3u8\n"+
		"#EXTINF:-1 group-title=\"卫视\",湖南卫视\n"+
		"#EXTVLCOPT:http-referrer=https://ref.example/\n"+
		"https://live.example/hunan.m3u8\n"))
	ctx := spider.WithCapabilities(context.Background(), host)

	groups, err := plugin.CatalogGetGroups(ctx, liveprovider.Request[liveproviderprotocol.GetGroupsInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
	})
	if err != nil || len(groups) != 2 || groups[0].Name != "央视" || groups[1].Name != "卫视" {
		t.Fatalf("groups = %+v err=%v", groups, err)
	}

	limit := 1
	firstPage, err := plugin.CatalogGetChannels(ctx, liveprovider.Request[liveproviderprotocol.GetChannelsInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
		Input: liveproviderprotocol.GetChannelsInput{
			PageRequest: common.PageRequestCursor{Limit: &limit},
		},
	})
	if err != nil || len(firstPage.Items) != 1 || firstPage.Total == nil || *firstPage.Total != 2 ||
		!firstPage.HasMore || firstPage.NextCursor == nil || *firstPage.NextCursor != "1" {
		t.Fatalf("first channel page = %+v err=%v", firstPage, err)
	}
	firstChannel := firstPage.Items[0]
	if firstChannel.Name != "CCTV-1" || firstChannel.Number == nil || *firstChannel.Number != 1 ||
		firstChannel.LogoUrl == nil || string(*firstChannel.LogoUrl) != "https://list.example/logo.png" {
		t.Fatalf("first channel = %+v", firstChannel)
	}

	secondPage, err := plugin.CatalogGetChannels(ctx, liveprovider.Request[liveproviderprotocol.GetChannelsInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
		Input: liveproviderprotocol.GetChannelsInput{
			GroupExternalId: &groups[1].ExternalId,
		},
	})
	if err != nil || len(secondPage.Items) != 1 || secondPage.HasMore || secondPage.NextCursor != nil ||
		secondPage.Items[0].Name != "湖南卫视" {
		t.Fatalf("second channel page = %+v err=%v", secondPage, err)
	}

	firstResolved, err := plugin.ResolveChannel(ctx, liveprovider.Request[liveproviderprotocol.ResolveChannelInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
		Input:   liveproviderprotocol.ResolveChannelInput{ChannelExternalId: firstChannel.ExternalId},
	})
	if err != nil || len(firstResolved.Streams) != 1 {
		t.Fatalf("first resolve = %+v err=%v", firstResolved, err)
	}
	firstStream := firstResolved.Streams[0]
	if firstStream.Protocol != livedomain.LiveStreamProtocolHls || firstStream.Url == nil ||
		string(*firstStream.Url) != "https://live.example/cctv1.m3u8" ||
		firstStream.UserAgent == nil || *firstStream.UserAgent != tvboxUserAgent {
		t.Fatalf("first stream = %+v", firstStream)
	}

	secondResolved, err := plugin.ResolveChannel(ctx, liveprovider.Request[liveproviderprotocol.ResolveChannelInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
		Input:   liveproviderprotocol.ResolveChannelInput{ChannelExternalId: secondPage.Items[0].ExternalId},
	})
	if err != nil || len(secondResolved.Streams) != 1 ||
		secondResolved.Streams[0].Headers["Referer"] != "https://ref.example/" {
		t.Fatalf("second resolve = %+v err=%v", secondResolved, err)
	}

	if _, err := plugin.SourceRelease(ctx, liveprovider.Request[liveproviderprotocol.SourceReleaseInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
	}); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := plugin.CatalogGetGroups(ctx, liveprovider.Request[liveproviderprotocol.GetGroupsInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
	}); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("released catalog error = %v", err)
	}
}

func TestLiveCatalogCacheAndFallback(t *testing.T) {
	plugin := &livePlugin{vodPlugin: newVodPlugin()}
	catalog := &liveCatalog{Channels: []liveChannel{{ExternalID: "c1"}}}
	plugin.catalogs["src"] = liveCatalogCache{catalog: catalog, expiresAt: time.Now().Add(time.Minute)}
	got, err, ok := plugin.cachedLiveCatalog("src")
	if !ok || err != nil || got != catalog {
		t.Fatalf("fresh cache = %+v, %v, %v", got, err, ok)
	}
	plugin.catalogs["src"] = liveCatalogCache{catalog: catalog, expiresAt: time.Now().Add(-time.Second)}
	if _, _, ok := plugin.cachedLiveCatalog("src"); ok {
		t.Fatal("expired catalog was returned")
	}

	previous := &liveCatalog{Channels: []liveChannel{{ExternalID: "c2"}}}
	fallback, err := plugin.liveCatalogFailed("fallback", previous, errors.New("boom"))
	if err != nil || fallback != previous {
		t.Fatalf("fallback = %+v, %v", fallback, err)
	}
	cached, cachedErr, ok := plugin.cachedLiveCatalog("fallback")
	if !ok || cached != previous || cachedErr != nil {
		t.Fatalf("cached fallback = %+v, %v, %v", cached, cachedErr, ok)
	}

	boom := errors.New("boom")
	failure, err := plugin.liveCatalogFailed("failure", nil, boom)
	if failure != nil || !errors.Is(err, boom) {
		t.Fatalf("failure = %+v, %v", failure, err)
	}
	if cached, cachedErr, ok := plugin.cachedLiveCatalog("failure"); !ok || cached != nil || !errors.Is(cachedErr, boom) {
		t.Fatalf("cached failure = %+v, %v, %v", cached, cachedErr, ok)
	}

	if _, err := plugin.liveCatalogFailed("canceled", nil, context.Canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled error = %v", err)
	}
	if _, _, ok := plugin.cachedLiveCatalog("canceled"); ok {
		t.Fatal("canceled load was cached")
	}

	plugin.catalogs["live-1"] = liveCatalogCache{catalog: catalog, expiresAt: time.Now().Add(time.Minute)}
	if _, err := plugin.SourceConfigure(context.Background(), liveprovider.Request[liveproviderprotocol.SourceConfigureInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
		Input: liveproviderprotocol.SourceConfigureInput{
			SourceDefinitionId: liveSourceDefinitionID,
			Config:             liveproviderprotocol.SourceConfigureInputConfig{"config_url": "https://config.example/tv"},
		},
	}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if _, _, ok := plugin.cachedLiveCatalog("live-1"); ok {
		t.Fatal("catalog cache survived source reconfigure")
	}
}

func TestFantairuanLiveSourceLiveChain(t *testing.T) {
	if os.Getenv("TVMAX_LIVE_PLUGIN_TEST") == "" {
		t.Skip("set TVMAX_LIVE_PLUGIN_TEST=1 to run live site tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	host := &liveHTTPHost{}
	ctx = spider.WithCapabilities(ctx, host)
	plugin := &livePlugin{vodPlugin: newVodPlugin()}
	if _, err := plugin.SourceConfigure(ctx, liveprovider.Request[liveproviderprotocol.SourceConfigureInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
		Input: liveproviderprotocol.SourceConfigureInput{
			SourceDefinitionId: liveSourceDefinitionID,
			Config:             liveproviderprotocol.SourceConfigureInputConfig{"config_url": defaultLiveConfigURL},
		},
	}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	groups, err := plugin.CatalogGetGroups(ctx, liveprovider.Request[liveproviderprotocol.GetGroupsInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
	})
	if err != nil || len(groups) == 0 {
		t.Fatalf("live groups = %d err=%v", len(groups), err)
	}
	limit := 100
	page, err := plugin.CatalogGetChannels(ctx, liveprovider.Request[liveproviderprotocol.GetChannelsInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
		Input: liveproviderprotocol.GetChannelsInput{
			PageRequest: common.PageRequestCursor{Limit: &limit},
		},
	})
	if err != nil || len(page.Items) == 0 {
		t.Fatalf("live channels = %d err=%v", len(page.Items), err)
	}
	resolved, err := plugin.ResolveChannel(ctx, liveprovider.Request[liveproviderprotocol.ResolveChannelInput]{
		Context: liveprovider.RequestContext{LiveSourceID: "live-1"},
		Input:   liveproviderprotocol.ResolveChannelInput{ChannelExternalId: page.Items[0].ExternalId},
	})
	if err != nil || len(resolved.Streams) == 0 || resolved.Streams[0].Url == nil {
		t.Fatalf("live resolve = %+v err=%v", resolved, err)
	}
	t.Logf("live source chain ok: groups=%d channels=%d first=%s protocol=%s",
		len(groups), len(page.Items), page.Items[0].Name, resolved.Streams[0].Protocol)
}
