package main

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

func withTestGuaziKeys(t *testing.T) (*rsa.PrivateKey, string, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	oldPublic, oldPrivate := guaziPublicKeyDER, guaziPrivateKeyDER
	guaziPublicKeyDER = base64.StdEncoding.EncodeToString(publicDER)
	guaziPrivateKeyDER = base64.StdEncoding.EncodeToString(privateDER)
	t.Cleanup(func() {
		guaziPublicKeyDER, guaziPrivateKeyDER = oldPublic, oldPrivate
	})
	return key, "test-aes-key-123", "test-iv-12345678"
}

func TestGuaziCryptoRoundTrip(t *testing.T) {
	key, aesKey, aesIV := withTestGuaziKeys(t)
	parsedPublic, err := guaziRSAPublicKey()
	if err != nil {
		t.Fatalf("parse public key: %v", err)
	}
	parsedPrivate, err := guaziRSAPrivateKey()
	if err != nil {
		t.Fatalf("parse private key: %v", err)
	}
	plainRSA := []byte(`{"key":"k","iv":"v"}`)
	encryptedRSA, err := guaziRSAEncrypt(parsedPublic, plainRSA)
	if err != nil {
		t.Fatalf("rsa encrypt: %v", err)
	}
	cipherRSA, err := base64.StdEncoding.DecodeString(encryptedRSA)
	if err != nil {
		t.Fatalf("decode rsa cipher: %v", err)
	}
	decryptedRSA, err := guaziRSADecrypt(parsedPrivate, cipherRSA)
	if err != nil || string(decryptedRSA) != string(plainRSA) {
		t.Fatalf("rsa roundtrip = %q err=%v", decryptedRSA, err)
	}
	if _, err := guaziRSAEncrypt(&key.PublicKey, []byte("sanity")); err != nil {
		t.Fatalf("rsa encrypt sanity: %v", err)
	}

	for _, plain := range [][]byte{nil, []byte("a"), []byte("0123456789abcdef"), []byte(strings.Repeat("x", 33))} {
		cipherBytes, err := guaziAESEncryptWith(plain, aesKey, aesIV)
		if err != nil {
			t.Fatalf("aes encrypt %q: %v", plain, err)
		}
		if len(cipherBytes)%16 != 0 {
			t.Fatalf("cipher length = %d", len(cipherBytes))
		}
		decrypted, err := guaziAESDecryptWith(cipherBytes, aesKey, aesIV)
		if err != nil || string(decrypted) != string(plain) {
			t.Fatalf("aes roundtrip = %q err=%v, want %q", decrypted, err, plain)
		}
	}
	if _, err := guaziAESEncryptWith([]byte("x"), "short", aesIV); err == nil {
		t.Fatal("expected error for short aes key")
	}
	if _, err := guaziAESDecryptWith([]byte("short"), aesKey, aesIV); err == nil {
		t.Fatal("expected error for invalid ciphertext length")
	}
	invalidPadded := make([]byte, 16)
	invalidPadded[15] = 17
	if _, err := guaziPKCS7Unpad(invalidPadded); err == nil {
		t.Fatal("expected error for invalid padding")
	}
	mixedPadded := []byte{1, 2, 2, 2}
	if _, err := guaziPKCS7Unpad(mixedPadded); err == nil {
		t.Fatal("expected error for inconsistent padding")
	}
}

func TestGuaziSignatureAndDeviceID(t *testing.T) {
	const (
		tokenID    = "token-id"
		token      = "token"
		requestKey = "request-key"
		keys       = "keys"
		timestamp  = int64(1700000000)
	)
	raw := fmt.Sprintf(
		"token_id=%s,token=%s,phone_type=2,request_key=%s,app_id=1,time=%d,keys=%s*%s",
		tokenID, token, requestKey, timestamp, keys, guaziSignatureSalt,
	)
	digest := md5.Sum([]byte(raw))
	want := strings.ToUpper(hex.EncodeToString(digest[:]))
	if got := guaziSignature(tokenID, token, requestKey, keys, timestamp); got != want {
		t.Fatalf("guaziSignature = %q, want %q", got, want)
	}
	pattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	first := guaziUUIDv4()
	second := guaziUUIDv4()
	if !pattern.MatchString(first) || !pattern.MatchString(second) || first == second {
		t.Fatalf("guaziUUIDv4 = %q / %q", first, second)
	}
}

func TestGuaziDecodeResponse(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantCode   string
		wantNoList bool
		wantTitle  string
	}{
		{name: "code omitted", body: `{"data":{"list":[{"vod_name":"省略码"}]}}`, wantTitle: "省略码"},
		{name: "code string", body: `{"code":"200","data":{"list":[{"vod_name":"字符串码"}]}}`, wantTitle: "字符串码"},
		{name: "debug prefix", body: "\ufeffsuccesssuccess{\"code\":200,\"data\":{\"list\":[{\"vod_name\":\"前缀\"}]}}", wantTitle: "前缀"},
		{name: "business error", body: `{"code":500,"msg":"维护中"}`, wantCode: "PROVIDER_UNAVAILABLE"},
		{name: "missing data", body: `{"code":200}`, wantCode: "PARSE_ERROR"},
		{name: "invalid json", body: `not-json`, wantCode: "PARSE_ERROR"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := guaziDecodeResponse([]byte(tc.body))
			if tc.wantCode != "" {
				if codeOf(err) != tc.wantCode {
					t.Fatalf("decode error code = %q (%v), want %q", codeOf(err), err, tc.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if tc.wantTitle != "" {
				list, _ := data["list"].([]any)
				if len(list) != 1 {
					t.Fatalf("list = %#v", data)
				}
				item, _ := list[0].(map[string]any)
				if guaziField(item, "vod_name") != tc.wantTitle {
					t.Fatalf("title = %q, want %q", guaziField(item, "vod_name"), tc.wantTitle)
				}
			}
		})
	}
}

func TestGuaziDecodeEncryptedResponse(t *testing.T) {
	key, aesKey, aesIV := withTestGuaziKeys(t)
	inner := `{"list":[{"vod_name":"加密片"}]}`
	cipherBytes, err := guaziAESEncryptWith([]byte(inner), aesKey, aesIV)
	if err != nil {
		t.Fatalf("encrypt inner: %v", err)
	}
	keyJSON := fmt.Sprintf(`{"key":%q,"iv":%q}`, aesKey, aesIV)
	keysCipher, err := rsa.EncryptPKCS1v15(rand.Reader, &key.PublicKey, []byte(keyJSON))
	if err != nil {
		t.Fatalf("encrypt key payload: %v", err)
	}
	keys := base64.StdEncoding.EncodeToString(keysCipher)
	for _, responseKey := range []string{
		hex.EncodeToString(cipherBytes),
		base64.StdEncoding.EncodeToString(cipherBytes),
	} {
		body := fmt.Sprintf(`{"code":200,"data":{"response_key":%q,"keys":%q}}`, responseKey, keys)
		data, err := guaziDecodeResponse([]byte(body))
		if err != nil {
			t.Fatalf("decode encrypted response: %v", err)
		}
		list, _ := data["list"].([]any)
		if len(list) != 1 {
			t.Fatalf("decrypted list = %#v", data)
		}
		item, _ := list[0].(map[string]any)
		if guaziField(item, "vod_name") != "加密片" {
			t.Fatalf("decrypted title = %q", guaziField(item, "vod_name"))
		}
	}
	badKeys := `{"code":200,"data":{"response_key":"00","keys":"not-base64"}}`
	if _, err := guaziDecodeResponse([]byte(badKeys)); codeOf(err) != "PARSE_ERROR" {
		t.Fatalf("bad keys error = %v", err)
	}
}

func TestGuaziEnsureTokenFallbackAndCache(t *testing.T) {
	oldHosts, oldLoginPaths := guaziHosts, guaziLoginPaths
	guaziHosts = []string{"https://guazi-a.example", "https://guazi-b.example"}
	guaziLoginPaths = []string{"/bad", "/good"}
	t.Cleanup(func() {
		guaziHosts, guaziLoginPaths = oldHosts, oldLoginPaths
	})

	host := newFakeHost(t)
	host.route("POST", "guazi-a.example", statusResponse(502, "bad gateway"))
	host.route("POST", "guazi-b.example/bad", jsonResponse(`{"code":400,"msg":"bad path"}`))
	host.route("POST", "guazi-b.example/good", jsonResponse(`{"code":200,"data":{"token":"tok-b","token_id":"tid-b"}}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	definition, _ := sourceDefinitionByID("fantairuan-guazi")
	state := sourceState{userAgent: guaziUserAgent, timeoutMs: 5000}

	token, tokenID, err := plugin.guaziEnsureToken(ctx, state, definition)
	if err != nil || token != "tok-b" || tokenID != "tid-b" {
		t.Fatalf("ensure token = %q/%q err=%v", token, tokenID, err)
	}
	requestsAfterLogin := len(host.requests)
	token2, tokenID2, err := plugin.guaziEnsureToken(ctx, state, definition)
	if err != nil || token2 != token || tokenID2 != tokenID || len(host.requests) != requestsAfterLogin {
		t.Fatalf("cached token = %q/%q err=%v requests=%d", token2, tokenID2, err, len(host.requests))
	}
	if host.routes[0].calls != 1 || host.routes[1].calls != 1 || host.routes[2].calls != 1 {
		t.Fatalf("login route calls = %d/%d/%d", host.routes[0].calls, host.routes[1].calls, host.routes[2].calls)
	}
}

func TestGuaziEpisodesSelection(t *testing.T) {
	definition, _ := sourceDefinitionByID("fantairuan-guazi")
	data, err := guaziDecodeMap([]byte(`{"list":[
		{"title":"480线路","sort":"3","pay_playable":"true","play":{
			"1080":{"show_type":"2","param":"?vurl_id=1&domain_type=1&resolution=1080&vod_d_id=101"},
			"720":{"show_type":"1","param":""},
			"480":{"show_type":"1","param":"?vurl_id=2&domain_type=1&resolution=480&vod_d_id=101"}
		}},
		{"title":"付费","sort":"1","pay_playable":"0","play":{"1080":{"show_type":"1","param":"?vurl_id=3&domain_type=1&resolution=1080&vod_d_id=101"}}},
		{"title":"缺线路","sort":"2","pay_playable":"1","play":{
			"1080":{"show_type":"1","param":"?vurl_id=4&resolution=1080"}
		}},
		{"title":"默认可播","sort":"2","pay_playable":1,"play":{
			"720":{"show_type":"1","param":"?vurl_id=5&domain_type=2&resolution=720&vod_d_id=101"}
		}}
	]}`))
	if err != nil {
		t.Fatalf("decode episodes: %v", err)
	}
	episodes := guaziEpisodes(definition, "101", data)
	if len(episodes) != 2 {
		t.Fatalf("episodes = %+v", episodes)
	}
	if episodes[0].Name != "默认可播" || episodes[0].Index != 1 ||
		episodes[0].Resource.ExternalID != "fantairuan-guazi:101:5:2:720" {
		t.Fatalf("first episode = %+v", episodes[0])
	}
	if episodes[1].Name != "480线路" || episodes[1].Index != 2 ||
		episodes[1].Resource.ExternalID != "fantairuan-guazi:101:2:1:480" {
		t.Fatalf("second episode = %+v", episodes[1])
	}
}

func TestGuaziFlowHomeCatalogSearchDetailPlayResolve(t *testing.T) {
	oldHosts, oldLoginPaths := guaziHosts, guaziLoginPaths
	guaziHosts = []string{"https://guazi.test"}
	guaziLoginPaths = []string{"/App/User/login"}
	t.Cleanup(func() {
		guaziHosts, guaziLoginPaths = oldHosts, oldLoginPaths
	})

	host := newFakeHost(t)
	host.route("POST", "/App/User/login", jsonResponse(`{"code":200,"data":{"token":"tok","token_id":"tid"}}`))
	host.route("POST", "/App/IndexList/indexList", jsonResponse(`{"code":200,"data":{"total":35,"list":[{"vod_id":"201","c_name":"分类片","vod_pic":"//img.example.com/c.jpg","new_continue":"更新至5集","t_id":"2"}]}}`))
	host.route("POST", "/App/IndexList/index", jsonResponse(`{"code":200,"data":{"list":[{"type":"热播","list":[{"vod_id":"101","c_name":"瓜子电影","c_pic":"https://img.example.com/g.jpg","new_continue":"HD","t_id":"1","year":"2024"},{"vod_id":"102","c_name":"VIP剧","pay_has_paid_episode":"1"},{"vod_id":"101","c_name":"重复"}]}]}}`))
	host.route("POST", "/App/Index/", jsonResponse(`{"code":200,"data":{"total":"2","list":[{"vod_id":"301","vod_name":"搜索片","vod_pic":"https://img.example.com/s.jpg","new_continue":"HD","t_id":"4"}]}}`))
	host.route("POST", "/App/IndexPlay/playInfo", jsonResponse(`{"code":200,"data":{"vodInfo":{"vod_id":"101","vod_name":"瓜子电影","vod_pic":"https://img.example.com/g.jpg","t_id":"1","vod_area":"中国大陆","vod_use_content":"剧情简介","vod_director":"导演","vod_actor":"演员A,演员B"}}}`))
	host.route("POST", "/App/Resource/Vurl/show", jsonResponse(`{"code":200,"data":{"list":[
		{"title":"第2集","sort":"2","pay_playable":"1","play":{
			"1080":{"show_type":"2","param":"?vurl_id=20&domain_type=1&resolution=1080&vod_d_id=101"},
			"720":{"show_type":"1","param":"?vurl_id=21&domain_type=1&resolution=720&vod_d_id=101"},
			"480":{"show_type":"1","param":"?vurl_id=22&domain_type=1&resolution=480&vod_d_id=101"}
		}},
		{"title":"第1集","sort":"1","pay_playable":1,"play":{
			"1080":{"show_type":"1","param":"?vurl_id=10&domain_type=2&resolution=1080&vod_d_id=101"}
		}},
		{"title":"付费","sort":"0","pay_playable":"0","play":{"1080":{"show_type":"1","param":"?vurl_id=30&domain_type=1&resolution=1080&vod_d_id=101"}}},
		{"title":"空线路","sort":"3","pay_playable":"true","play":{"1080":{"show_type":"1","param":""}}}
	]}}`))
	host.route("POST", "/App/Resource/VurlDetail/showOne", jsonResponse(`{"code":200,"data":{"url":"https://cdn.example.com/ep1.m3u8?token=x"}}`))
	ctx := spider.WithCapabilities(context.Background(), host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "guazi", "fantairuan-guazi", nil)

	home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
		Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: "guazi"}},
	})
	if err != nil || len(home.Sections) != 1 || len(home.Sections[0].MediaItems) != 1 {
		t.Fatalf("guazi home = %+v err=%v", home, err)
	}
	item := home.Sections[0].MediaItems[0]
	if item.ExternalID != "fantairuan-guazi:101" || item.Title != "瓜子电影" ||
		item.Subtitle != "HD" || item.Kind != spider.MediaKindMovie ||
		item.Year == nil || *item.Year != 2024 || item.CoverURL != "https://img.example.com/g.jpg" {
		t.Fatalf("guazi home item = %+v", item)
	}

	catalog, err := plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
		Params: spider.Params[spider.CatalogGetContentInput]{
			Context: spider.RequestContext{SourceID: "guazi"},
			Input: spider.CatalogGetContentInput{
				CategoryExternalID: "fantairuan-guazi:2",
				PageRequest:        spider.PageRequest{},
			},
		},
	})
	if err != nil || len(catalog.Items) != 1 || !catalog.HasMore || catalog.NextCursor != "2" ||
		catalog.Total == nil || *catalog.Total != 35 {
		t.Fatalf("guazi catalog = %+v err=%v", catalog, err)
	}
	if catalog.Items[0].ExternalID != "fantairuan-guazi:201" || catalog.Items[0].Kind != spider.MediaKindSeries ||
		catalog.Items[0].CoverURL != "https://img.example.com/c.jpg" {
		t.Fatalf("guazi catalog item = %+v", catalog.Items[0])
	}

	search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
		Params: spider.Params[spider.SearchInput]{
			Context: spider.RequestContext{SourceID: "guazi"},
			Input:   spider.SearchInput{Keyword: "搜索片"},
		},
	})
	if err != nil || len(search.Items) != 1 || search.Items[0].Title != "搜索片" ||
		search.Items[0].Kind != spider.MediaKindAnime {
		t.Fatalf("guazi search = %+v err=%v", search, err)
	}

	detail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
		Params: spider.Params[spider.MediaGetDetailInput]{
			Context: spider.RequestContext{SourceID: "guazi"},
			Input:   spider.MediaGetDetailInput{ExternalID: "fantairuan-guazi:101"},
		},
	})
	if err != nil || detail.Media.Title != "瓜子电影" || len(detail.EpisodeGroups) != 1 {
		t.Fatalf("guazi detail = %+v err=%v", detail, err)
	}
	group := detail.EpisodeGroups[0]
	if group.Name != "专线播放" || len(group.Episodes) != 2 ||
		group.Episodes[0].Name != "第1集" || group.Episodes[1].Name != "第2集" ||
		group.Episodes[0].Resource.ExternalID != "fantairuan-guazi:101:10:2:1080" ||
		group.Episodes[1].Resource.ExternalID != "fantairuan-guazi:101:21:1:720" {
		t.Fatalf("guazi detail group = %+v", group)
	}
	if detail.Description != "剧情简介" || len(detail.Media.Area) != 1 || detail.Media.Area[0] != "中国大陆" {
		t.Fatalf("guazi detail metadata = %+v", detail)
	}

	playSources, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "guazi"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        detail.Media.ExternalID,
				EpisodeGroupExternalID: group.ExternalID,
			},
		},
	})
	if err != nil || len(playSources.Episodes) != 2 || playSources.ExternalID != group.ExternalID {
		t.Fatalf("guazi play sources = %+v err=%v", playSources, err)
	}
	if _, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
		Params: spider.Params[spider.PlaybackGetSourcesInput]{
			Context: spider.RequestContext{SourceID: "guazi"},
			Input: spider.PlaybackGetSourcesInput{
				MediaExternalID:        detail.Media.ExternalID,
				EpisodeGroupExternalID: "fantairuan-guazi:101:missing",
			},
		},
	}); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("guazi wrong group error = %v", err)
	}

	resolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
		Params: spider.Params[spider.PlaybackResolveInput]{
			Context: spider.RequestContext{SourceID: "guazi"},
			Input:   spider.PlaybackResolveInput{ResourceRef: playSources.Episodes[0].Resource},
		},
	})
	if err != nil || len(resolved.Candidates) != 1 {
		t.Fatalf("guazi resolve = %+v err=%v", resolved, err)
	}
	candidate := resolved.Candidates[0]
	if candidate.Protocol != "hls" || candidate.Container != "m3u8" || candidate.Delivery != "direct" ||
		candidate.URL != "https://cdn.example.com/ep1.m3u8?token=x" ||
		candidate.Headers["User-Agent"] != guaziPlayUserAgent {
		t.Fatalf("guazi candidate = %+v", candidate)
	}

	loginCount := 0
	for _, request := range host.requests {
		if strings.Contains(request.URL, "/App/User/login") {
			loginCount++
			if request.Headers["deviceid"] == "" || request.Headers["User-Agent"] != guaziUserAgent {
				t.Fatalf("login headers = %+v", request.Headers)
			}
			payload := decodeRequestPayload(t, request)
			signature, _ := payload["signature"].(string)
			if len(signature) != 32 || signature != strings.ToUpper(signature) {
				t.Fatalf("signature = %q", signature)
			}
		}
	}
	if loginCount != 1 {
		t.Fatalf("login request count = %d, want 1", loginCount)
	}
}
