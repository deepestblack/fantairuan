package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

type liveHTTPHost struct {
	client *http.Client
	jar    http.CookieJar
	once   sync.Once
}

type liveExplicitCookieJar struct {
	jar  http.CookieJar
	used bool
}

func (j *liveExplicitCookieJar) Cookies(u *url.URL) []*http.Cookie {
	if !j.used {
		j.used = true
		return nil
	}
	return j.jar.Cookies(u)
}

func (j *liveExplicitCookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	j.jar.SetCookies(u, cookies)
}

func (h *liveHTTPHost) HTTP(ctx context.Context, request spider.HTTPRequest) (spider.HTTPResponse, error) {
	h.once.Do(func() {
		if h.jar == nil {
			h.jar, _ = cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
		}
	})
	var body io.Reader
	if request.BodyBase64 != "" {
		decoded, err := base64.StdEncoding.DecodeString(request.BodyBase64)
		if err != nil {
			return spider.HTTPResponse{}, err
		}
		body = strings.NewReader(string(decoded))
	}
	req, err := http.NewRequestWithContext(ctx, request.Method, request.URL, body)
	if err != nil {
		return spider.HTTPResponse{}, err
	}
	for key, value := range request.Headers {
		req.Header.Set(key, value)
	}
	if req.Header.Get("Accept-Encoding") == "" && req.Header.Get("Range") == "" {
		req.Header.Set("Accept-Encoding", "gzip")
	}
	client := h.client
	if client == nil {
		client = &http.Client{Timeout: 70 * time.Second, Jar: h.jar}
	}
	if client.Jar != nil && request.Headers["Cookie"] != "" {
		client = &http.Client{Timeout: client.Timeout, Jar: &liveExplicitCookieJar{jar: client.Jar}}
	}
	if request.FollowRedirects != nil && !*request.FollowRedirects {
		copied := *client
		copied.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
		client = &copied
	}
	response, err := client.Do(req)
	if err != nil {
		return spider.HTTPResponse{}, err
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return spider.HTTPResponse{}, err
	}
	if strings.EqualFold(response.Header.Get("Content-Encoding"), "gzip") {
		reader, err := gzip.NewReader(bytes.NewReader(responseBody))
		if err != nil {
			return spider.HTTPResponse{}, err
		}
		responseBody, err = io.ReadAll(reader)
		if err != nil {
			return spider.HTTPResponse{}, err
		}
	}
	headers := make(map[string]string, len(response.Header))
	for key, values := range response.Header {
		if strings.EqualFold(key, "Set-Cookie") {
			continue
		}
		headers[key] = strings.Join(values, ", ")
	}
	return spider.HTTPResponse{
		Status:     response.StatusCode,
		Headers:    headers,
		BodyBase64: base64.StdEncoding.EncodeToString(responseBody),
		FinalURL:   response.Request.URL.String(),
	}, nil
}

func (h *liveHTTPHost) Secret(context.Context, string) (string, error) {
	return "", nil
}

func TestFantairuanLiveChains(t *testing.T) {
	if os.Getenv("TVMAX_LIVE_PLUGIN_TEST") == "" {
		t.Skip("set TVMAX_LIVE_PLUGIN_TEST=1 to run live site tests")
	}
	for _, tc := range vodSourceDefinitions {
		sourceID := strings.TrimPrefix(tc.ID, "fantairuan-")
		t.Run(sourceID, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
			defer cancel()
			host := &liveHTTPHost{}
			ctx = spider.WithCapabilities(ctx, host)
			plugin := newTestPlugin()
			configureSource(t, ctx, plugin, sourceID, tc.ID, nil)
			definition, ok := sourceDefinitionByID(tc.ID)
			if !ok {
				t.Fatalf("missing definition %s", tc.ID)
			}

			homeItems := 0
			if definition.hasCapability("home") {
				home, err := plugin.HomeGet(ctx, spider.Request[spider.HomeGetInput]{
					Params: spider.Params[spider.HomeGetInput]{Context: spider.RequestContext{SourceID: sourceID}},
				})
				if codeOf(err) == "CAPTCHA_REQUIRED" {
					t.Logf("home gated by upstream captcha: %v", err)
					return
				}
				if err != nil || len(home.Sections) == 0 {
					t.Fatalf("home failed: sections=%d err=%v", len(home.Sections), err)
				}
				for _, section := range home.Sections {
					homeItems += len(section.MediaItems)
					assertValidMediaKinds(t, "home "+section.ID, section.MediaItems)
				}
				if homeItems == 0 {
					t.Fatal("home returned no media items")
				}
			}

			var catalog spider.PageResult[spider.MediaItem]
			if definition.hasCapability("catalog") {
				var categoryIDs []string
				if len(definition.Categories) > 0 {
					for _, category := range definition.Categories {
						categoryIDs = append(categoryIDs, category.ID)
					}
				} else {
					categories, err := plugin.CatalogGetCategories(ctx, spider.Request[spider.CatalogGetCategoriesInput]{
						Params: spider.Params[spider.CatalogGetCategoriesInput]{Context: spider.RequestContext{SourceID: sourceID}},
					})
					if err != nil || len(categories) == 0 {
						t.Fatalf("categories failed: count=%d err=%v", len(categories), err)
					}
					for _, category := range categories {
						categoryIDs = append(categoryIDs, strings.TrimPrefix(category.ExternalID, definition.ID+":"))
					}
				}
				// 部分上游存在空分类，逐个尝试直到拿到内容。
				var lastErr error
				for index, categoryID := range categoryIDs {
					if index >= 4 {
						break
					}
					catalog, lastErr = plugin.CatalogGetContent(ctx, spider.Request[spider.CatalogGetContentInput]{
						Params: spider.Params[spider.CatalogGetContentInput]{
							Context: spider.RequestContext{SourceID: sourceID},
							Input: spider.CatalogGetContentInput{
								CategoryExternalID: definition.ID + ":" + categoryID,
								PageRequest:        spider.PageRequest{},
							},
						},
					})
					if lastErr == nil && len(catalog.Items) > 0 {
						break
					}
				}
				if lastErr != nil || len(catalog.Items) == 0 {
					t.Fatalf("catalog failed: items=%d err=%v", len(catalog.Items), lastErr)
				}
				assertValidMediaKinds(t, "catalog", catalog.Items)
			}

			if definition.hasCapability("search") {
				keyword := "电影"
				if len(catalog.Items) > 0 {
					keyword = truncate(catalog.Items[0].Title, 128)
				}
				search, err := plugin.Search(ctx, spider.Request[spider.SearchInput]{
					Params: spider.Params[spider.SearchInput]{
						Context: spider.RequestContext{SourceID: sourceID},
						Input:   spider.SearchInput{Keyword: keyword},
					},
				})
				if codeOf(err) == "CAPTCHA_REQUIRED" {
					t.Logf("search gated by upstream captcha: %v", err)
				} else if err != nil || len(search.Items) == 0 {
					t.Fatalf("search failed: items=%d err=%v", len(search.Items), err)
				} else {
					assertValidMediaKinds(t, "search", search.Items)
					catalog.Items = append(catalog.Items, search.Items...)
				}
			}

			if !definition.hasCapability("detail") {
				t.Logf("live chain ok: home=%d catalog=%d (search-only)", homeItems, len(catalog.Items))
				return
			}

			var detail spider.MediaDetail
			var resolved spider.ResolveResult
			var playErr error
			found := false
			for index, item := range catalog.Items {
				if index >= 8 || found {
					break
				}
				itemDetail, err := plugin.MediaGetDetail(ctx, spider.Request[spider.MediaGetDetailInput]{
					Params: spider.Params[spider.MediaGetDetailInput]{
						Context: spider.RequestContext{SourceID: sourceID},
						Input:   spider.MediaGetDetailInput{ExternalID: item.ExternalID},
					},
				})
				if err != nil {
					playErr = err
					continue
				}
				if len(itemDetail.EpisodeGroups) == 0 {
					playErr = err
					continue
				}
				if !definition.hasCapability("resolve_play") {
					detail, found = itemDetail, true
					break
				}
				for _, group := range itemDetail.EpisodeGroups {
					playSources, err := plugin.PlaybackGetSources(ctx, spider.Request[spider.PlaybackGetSourcesInput]{
						Params: spider.Params[spider.PlaybackGetSourcesInput]{
							Context: spider.RequestContext{SourceID: sourceID},
							Input: spider.PlaybackGetSourcesInput{
								MediaExternalID:        itemDetail.Media.ExternalID,
								EpisodeGroupExternalID: group.ExternalID,
							},
						},
					})
					if err != nil || len(playSources.Episodes) == 0 {
						playErr = err
						continue
					}
					itemResolved, err := plugin.PlaybackResolve(ctx, spider.Request[spider.PlaybackResolveInput]{
						Params: spider.Params[spider.PlaybackResolveInput]{
							Context: spider.RequestContext{SourceID: sourceID},
							Input:   spider.PlaybackResolveInput{ResourceRef: playSources.Episodes[0].Resource},
						},
					})
					if err != nil || len(itemResolved.Candidates) == 0 || !strings.HasPrefix(itemResolved.Candidates[0].URL, "http") {
						playErr = err
						continue
					}
					detail, resolved, found = itemDetail, itemResolved, true
					break
				}
			}
			if !found {
				t.Fatalf("detail/resolve failed: last err=%v", playErr)
			}
			assertValidMediaKinds(t, "detail", []spider.MediaItem{detail.Media})
			protocol := "none"
			if len(resolved.Candidates) > 0 {
				protocol = resolved.Candidates[0].Protocol
			}
			t.Logf("live chain ok: home=%d catalog=%d groups=%d protocol=%s", homeItems, len(catalog.Items), len(detail.EpisodeGroups), protocol)
		})
	}
}

func TestFantairuanZpanLiveSearch(t *testing.T) {
	if os.Getenv("TVMAX_LIVE_PLUGIN_TEST") == "" {
		t.Skip("set TVMAX_LIVE_PLUGIN_TEST=1 to run live site tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	host := &liveHTTPHost{}
	ctx = spider.WithCapabilities(ctx, host)
	plugin := newTestPlugin()
	configureSource(t, ctx, plugin, "zpan", "fantairuan-zpan", nil)

	var result spider.PageResult[spider.MediaItem]
	var err error
	for attempt := 1; attempt <= 4; attempt++ {
		result, err = plugin.Search(ctx, spider.Request[spider.SearchInput]{
			Params: spider.Params[spider.SearchInput]{
				Context: spider.RequestContext{SourceID: "zpan"},
				Input:   spider.SearchInput{Keyword: "电影"},
			},
		})
		if err == nil && len(result.Items) > 0 {
			break
		}
		if attempt < 4 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
	}
	if err != nil || len(result.Items) == 0 {
		t.Fatalf("zpan live search failed: items=%d err=%v", len(result.Items), err)
	}
	for _, item := range result.Items {
		if !strings.HasPrefix(item.ExternalID, "fantairuan-zpan:") || item.Title == "" {
			t.Fatalf("zpan live item = %+v", item)
		}
	}
	assertValidMediaKinds(t, "zpan search", result.Items)
	t.Logf("live zpan search ok: items=%d", len(result.Items))
}

func assertValidMediaKinds(t *testing.T, label string, items []spider.MediaItem) {
	t.Helper()
	for _, item := range items {
		if normalizedMediaKind(item.Kind) != item.Kind {
			t.Fatalf("%s item %s has invalid kind %q", label, item.ExternalID, item.Kind)
		}
	}
}
