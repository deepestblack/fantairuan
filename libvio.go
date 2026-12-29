package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	libvioUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/151.0.0.0 Safari/537.36"
	libvioPowMax    = 65536 * 32
)

var (
	libvioPowPattern         = regexp.MustCompile(`var TS = "([^"]+)", SIG = "([^"]+)", DIFF = "([^"]+)"`)
	libvioCardPattern        = regexp.MustCompile(`(?s)<div class="stui-vodlist__box">(.*?)</li>`)
	libvioCardThumbPattern   = regexp.MustCompile(`(?s)<a class="stui-vodlist__thumb[^>]*href="([^"]+)"[^>]*data-original="([^"]+)"[^>]*>(.*?)</a>`)
	libvioCardRemarksPattern = regexp.MustCompile(`(?s)<span class="pic-text[^"]*">(.*?)</span>`)
	libvioCardTitlePattern   = regexp.MustCompile(`(?s)<h4 class="title[^"]*"><a[^>]*title="([^"]*)"`)
	libvioPagePattern        = regexp.MustCompile(`<li class="active num"><a>\d+/(\d+)</a>`)
	libvioMenuPattern        = regexp.MustCompile(`(?s)<ul class="stui-header__menu">(.*?)</ul>`)
	libvioMenuLinkPattern    = regexp.MustCompile(`(?s)<a href="([^"]+)"[^>]*>([^<]+)</a>`)
	libvioEyebrowPattern     = regexp.MustCompile(`(?s)<div class="vod-eyebrow">(.*?)</div>`)
	libvioEyebrowItemPattern = regexp.MustCompile(`(?s)<span class="vod-eyebrow__item">(.*?)</span>`)
	libvioTagPattern         = regexp.MustCompile(`(?s)<span class="vod-tag">(.*?)</span>`)
	libvioSpecPattern        = regexp.MustCompile(`(?s)<div class="vod-spec-row"><dt>([^<]+)</dt><dd>([^<]*)</dd>`)
	libvioDescPattern        = regexp.MustCompile(`(?s)<span class="detail-content"[^>]*>(.*?)</span>`)
	libvioSourceTabPattern   = regexp.MustCompile(`(?s)<button\s+[^>]*class="detail-source-tab"[^>]*\bdata-sid="(\d+)"[^>]*>([^<]*)`)
	libvioSourcePanePattern  = regexp.MustCompile(`(?s)<div\s+[^>]*class="detail-source-pane"[^>]*\bdata-sid="([^"]+)"[^>]*>(.*?)</ul>`)
	libvioEpisodePattern     = regexp.MustCompile(`(?s)<a\s+[^>]*href="([^"]+)"[^>]*\btitle="([^"]*)"[^>]*>`)
	libvioNetdiskPattern     = regexp.MustCompile(`class="[^"]*js-netdisk-link[^"]*"[^>]*\bdata-u="([^"]+)"`)
	libvioPlayerPattern      = regexp.MustCompile(`var player_aaaa=(\{.*?\})</script>`)
)

type libvioState struct {
	mu             sync.RWMutex
	verifiedCookie string
	verifiedAt     time.Time
}

func (p *vodPlugin) libvioCache() *libvioState {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.libvio == nil {
		p.libvio = &libvioState{}
	}
	return p.libvio
}

func libvioHeaders(state sourceState, cookie, site string) map[string]string {
	headers := map[string]string{
		"Accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8",
		"Accept-Language":           "zh-CN,zh;q=0.9,en;q=0.8",
		"Sec-Ch-Ua":                 `"Chromium";v="151", "Not;A=Brand";v="24", "Google Chrome";v="151"`,
		"Sec-Ch-Ua-Mobile":          "?0",
		"Sec-Ch-Ua-Platform":        `"Windows"`,
		"Sec-Fetch-Dest":            "document",
		"Sec-Fetch-Mode":            "navigate",
		"Sec-Fetch-Site":            site,
		"Sec-Fetch-User":            "?1",
		"Upgrade-Insecure-Requests": "1",
		"User-Agent":                firstNonEmpty(state.userAgent, libvioUserAgent),
	}
	if cookie != "" {
		headers["Cookie"] = cookie
	}
	return headers
}

func libvioIsChallenge(response rawHTTPResponse) bool {
	return response.Status == 403 && strings.Contains(string(response.Body), "正在验证您的浏览器")
}

func libvioHeaderValue(response rawHTTPResponse, name string) string {
	for key, value := range response.Headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

func libvioExtractVerifiedCookie(response rawHTTPResponse) string {
	var parts []string
	for key, value := range response.Headers {
		if strings.EqualFold(key, "Set-Cookie") || strings.EqualFold(key, "Set-Cookie2") {
			parts = append(parts, value)
		}
	}
	for _, header := range parts {
		for _, segment := range strings.Split(header, ",") {
			entry := strings.TrimSpace(strings.SplitN(segment, ";", 2)[0])
			if strings.HasPrefix(entry, "__cdn_verified=") && len(entry) > len("__cdn_verified=") {
				return entry
			}
		}
	}
	return ""
}

func libvioSolvePow(body string) (string, error) {
	match := libvioPowPattern.FindStringSubmatch(body)
	if len(match) != 4 {
		return "", business("CAPTCHA_REQUIRED", "立播验证页格式已变化", false, nil)
	}
	ts, sig, diff := match[1], match[2], match[3]
	for nonce := 0; nonce < libvioPowMax; nonce++ {
		sum := sha256.Sum256([]byte(sig + strconv.Itoa(nonce)))
		if strings.HasPrefix(hex.EncodeToString(sum[:]), diff) {
			return "__cdn_pow=" + ts + "_auto_" + strconv.Itoa(nonce) + "_" + sig, nil
		}
	}
	return "", business("CAPTCHA_REQUIRED", "立播工作量证明未能在上限内完成", false, nil)
}

func (p *vodPlugin) libvioGet(ctx context.Context, state sourceState, target string) ([]byte, error) {
	site := "same-origin"
	if parsed, err := url.Parse(target); err == nil && parsed.Host == "www.libvio.io" && parsed.Path == "/" {
		site = "none"
	}
	cache := p.libvioCache()
	cache.mu.RLock()
	cookie := cache.verifiedCookie
	valid := cookie != "" && time.Since(cache.verifiedAt) < 25*time.Minute
	cache.mu.RUnlock()
	if valid {
		response, err := rawHTTPRequest(ctx, "GET", target, libvioHeaders(state, cookie, site), nil, state.timeoutMs)
		if err == nil && !libvioIsChallenge(response) && (response.Status >= 200 && response.Status < 300) {
			return response.Body, nil
		}
	}
	if strings.TrimSpace(state.cookie) != "" {
		response, err := rawHTTPRequest(ctx, "GET", target, libvioHeaders(state, state.cookie, site), nil, state.timeoutMs)
		if err == nil && !libvioIsChallenge(response) && (response.Status >= 200 && response.Status < 300) {
			return response.Body, nil
		}
	}
	challenge, err := rawHTTPRequest(ctx, "GET", target, libvioHeaders(state, "", site), nil, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	if challenge.Status >= 200 && challenge.Status < 300 && !libvioIsChallenge(challenge) {
		return challenge.Body, nil
	}
	if !libvioIsChallenge(challenge) {
		return nil, upstreamStatusError(challenge.Status, challenge.Headers)
	}
	powCookie, err := libvioSolvePow(string(challenge.Body))
	if err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 3; attempt++ {
		verified, err := rawHTTPRequest(ctx, "GET", target, libvioHeaders(state, powCookie, site), nil, state.timeoutMs)
		if err != nil {
			return nil, err
		}
		if !libvioIsChallenge(verified) && verified.Status >= 200 && verified.Status < 300 {
			if verifiedCookie := libvioExtractVerifiedCookie(verified); verifiedCookie != "" {
				cache.mu.Lock()
				cache.verifiedCookie = verifiedCookie
				cache.verifiedAt = time.Now()
				cache.mu.Unlock()
			}
			return verified.Body, nil
		}
		if libvioIsChallenge(verified) {
			powCookie, err = libvioSolvePow(string(verified.Body))
			if err != nil {
				return nil, err
			}
			continue
		}
		break
	}
	if cached := libvioExtractVerifiedCookie(libvioResponseFromCache(cache)); cached != "" {
		response, err := rawHTTPRequest(ctx, "GET", target, libvioHeaders(state, cached, site), nil, state.timeoutMs)
		if err == nil && !libvioIsChallenge(response) && response.Status >= 200 && response.Status < 300 {
			return response.Body, nil
		}
	}
	return nil, challengeRequiredError()
}

func libvioResponseFromCache(cache *libvioState) rawHTTPResponse {
	cache.mu.RLock()
	defer cache.mu.RUnlock()
	return rawHTTPResponse{Headers: map[string]string{"Set-Cookie": cache.verifiedCookie}}
}

func libvioItems(definition sourceDefinition, base string, body []byte) []spider.MediaItem {
	items := make([]spider.MediaItem, 0)
	seen := make(map[string]bool)
	for _, card := range libvioCardPattern.FindAllStringSubmatch(string(body), -1) {
		thumb := libvioCardThumbPattern.FindStringSubmatch(card[1])
		if len(thumb) < 4 {
			continue
		}
		href := strings.TrimSpace(thumb[1])
		if !strings.Contains(href, "/detail/") {
			continue
		}
		idMatch := regexp.MustCompile(`/detail/([^.]+)\.html`).FindStringSubmatch(href)
		if len(idMatch) != 2 {
			continue
		}
		id := idMatch[1]
		externalID := definition.ID + ":" + id
		if seen[externalID] {
			continue
		}
		seen[externalID] = true
		titleMatch := libvioCardTitlePattern.FindStringSubmatch(card[1])
		title := cleanText(thumb[3])
		if len(titleMatch) >= 2 && cleanText(titleMatch[1]) != "" {
			title = cleanText(titleMatch[1])
		}
		if title == "" {
			continue
		}
		remarks := ""
		if match := libvioCardRemarksPattern.FindStringSubmatch(thumb[3]); len(match) >= 2 {
			remarks = cleanText(match[1])
		}
		items = append(items, spider.MediaItem{
			ExternalID: truncate(externalID, 256),
			Title:      truncate(title, 512),
			Subtitle:   truncate(remarks, 256),
			Kind:       spider.MediaKindOther,
			CoverURL:   coverURL(absoluteURL(base, thumb[2])),
		})
	}
	return items
}

func libvioPageResult(definition sourceDefinition, base string, body []byte, page int) spider.PageResult[spider.MediaItem] {
	items := libvioItems(definition, base, body)
	hasMore := len(items) > 0
	if match := libvioPagePattern.FindStringSubmatch(string(body)); len(match) == 2 {
		if total, err := strconv.Atoi(match[1]); err == nil && page >= total {
			hasMore = false
		}
	}
	return finishPage(items, -1, page, hasMore)
}

func libvioHomeSections(definition sourceDefinition, base string, body []byte) []spider.HomeSection {
	sections := make([]spider.HomeSection, 0)
	items := libvioItems(definition, base, body)
	sections = append(sections, spider.NewMediaSection(definition.ID+":home", "首页推荐", spider.HomeSectionTypeMediaList, items))
	matches := libvioMenuPattern.FindStringSubmatch(string(body))
	if len(matches) >= 2 {
		seen := map[string]bool{definition.ID + ":home": true}
		for _, link := range libvioMenuLinkPattern.FindAllStringSubmatch(matches[1], -1) {
			if !strings.Contains(link[1], "/type/") {
				continue
			}
			sectionID := definition.ID + ":" + strings.TrimSpace(link[1])
			if seen[sectionID] {
				continue
			}
			seen[sectionID] = true
			section := spider.NewMediaSection(sectionID, cleanText(link[2]), spider.HomeSectionTypeMediaList, items)
			section.CategoryExternalID = definition.ID + ":" + strings.TrimSpace(strings.TrimPrefix(link[1], "/type/"))
			sections = append(sections, section)
		}
	}
	return sections
}

func (p *vodPlugin) libvioHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	body, err := p.libvioGet(ctx, state, definition.BaseURL)
	if err != nil {
		return spider.HomeResult{}, err
	}
	return spider.HomeResult{Sections: libvioHomeSections(definition, definition.BaseURL, body)}, nil
}

func (p *vodPlugin) libvioCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	target := definition.BaseURL + "type/" + categoryID + "-" + strconv.Itoa(page) + ".html"
	body, err := p.libvioGet(ctx, state, target)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	return libvioPageResult(definition, definition.BaseURL, body, page), nil
}

func (p *vodPlugin) libvioSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	target := definition.BaseURL + "search/-------------.html?wd=" + url.QueryEscape(keyword) + "&page=" + strconv.Itoa(page)
	body, err := p.libvioGet(ctx, state, target)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	return libvioPageResult(definition, definition.BaseURL, body, page), nil
}

func libvioMediaDetail(definition sourceDefinition, body []byte) (spider.MediaDetail, error) {
	page := string(body)
	title := firstHeadingText(body)
	image := ""
	if match := regexp.MustCompile(`(?s)<div class="vod-poster__wrap">.*?data-original="([^"]+)"`).FindStringSubmatch(page); len(match) >= 2 {
		image = match[1]
	}
	detail := spider.MediaDetail{
		Media: spider.MediaItem{
			ExternalID: definition.ID + ":" + libvioMediaID(body),
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
			CoverURL:   coverURL(absoluteURL(definition.BaseURL, image)),
		},
		EpisodeGroups: []spider.EpisodeGroup{},
	}
	if eyebrow := libvioEyebrowPattern.FindStringSubmatch(page); len(eyebrow) >= 2 {
		for _, item := range libvioEyebrowItemPattern.FindAllStringSubmatch(eyebrow[1], -1) {
			text := cleanText(item[1])
			if year, err := strconv.Atoi(text); err == nil && year >= 1900 && year <= 2100 {
				value := year
				detail.Media.Year = &value
				continue
			}
			if strings.Contains(text, "集") {
				detail.Media.Subtitle = truncate(text, 256)
				continue
			}
			if detail.Media.Area == nil {
				detail.Media.Area = []string{truncate(text, 64)}
			}
		}
		for _, genre := range libvioTagPattern.FindAllStringSubmatch(eyebrow[1], -1) {
			if name := cleanText(genre[1]); name != "" {
				detail.Media.Genres = append(detail.Media.Genres, truncate(name, 64))
			}
		}
		detail.Media.Kind = kindFromText(strings.Join(detail.Media.Genres, " "))
	}
	for _, spec := range libvioSpecPattern.FindAllStringSubmatch(page, -1) {
		label, value := cleanText(spec[1]), cleanText(spec[2])
		if value == "" {
			continue
		}
		switch label {
		case "导演":
			detail.Credits = append(detail.Credits, spider.Credit{Name: truncate(value, 128), Role: "导演"})
		case "主演":
			for _, name := range strings.Split(value, ",") {
				if name = cleanText(name); name != "" {
					detail.Credits = append(detail.Credits, spider.Credit{Name: truncate(name, 128), Role: "演员"})
				}
			}
		}
	}
	if match := libvioDescPattern.FindStringSubmatch(page); len(match) >= 2 {
		detail.Description = truncate(cleanText(match[1]), 16384)
		detail.Media.Summary = truncate(detail.Description, 16384)
	}
	labels := make(map[string]string)
	for _, tab := range libvioSourceTabPattern.FindAllStringSubmatch(page, -1) {
		labels[tab[1]] = cleanText(tab[2])
	}
	for _, pane := range libvioSourcePanePattern.FindAllStringSubmatch(page, -1) {
		sid := strings.TrimSpace(pane[1])
		episodes := make([]spider.Episode, 0)
		for _, entry := range libvioEpisodePattern.FindAllStringSubmatch(pane[2], -1) {
			href, name := strings.TrimSpace(entry[1]), cleanText(entry[2])
			if !strings.Contains(href, "/w/") || name == "" {
				continue
			}
			index := len(episodes) + 1
			externalID := fmt.Sprintf("%s:%s:%s:%d", definition.ID, libvioMediaID(body), sid, index)
			episodes = append(episodes, spider.Episode{
				ExternalID: truncate(externalID, 256),
				Index:      index,
				Name:       truncate(name, 512),
				Resource: spider.ResourceRef{
					ID:         truncate(fmt.Sprintf("libvio-%s-%s-%d", sid, libvioMediaID(body), index), 256),
					Kind:       "spider_play_id",
					ExternalID: truncate(externalID, 256),
				},
			})
		}
		if len(episodes) == 0 {
			continue
		}
		groupName := labels[sid]
		if groupName == "" {
			groupName = "线路" + sid
		}
		detail.EpisodeGroups = append(detail.EpisodeGroups, spider.EpisodeGroup{
			ExternalID: truncate(definition.ID+":"+libvioMediaID(body)+":"+sid, 256),
			Name:       truncate(groupName, 128),
			Episodes:   episodes,
		})
	}
	return detail, nil
}

func libvioMediaID(body []byte) string {
	match := regexp.MustCompile(`data-vod-id="([^"]+)"`).FindStringSubmatch(string(body))
	if len(match) == 2 {
		return strings.TrimSpace(match[1])
	}
	match = regexp.MustCompile(`/detail/([^.]+)\.html`).FindStringSubmatch(string(body))
	if len(match) == 2 {
		return strings.TrimSpace(match[1])
	}
	return ""
}

func (p *vodPlugin) libvioDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	id, err := libvioStripID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	body, err := p.libvioGet(ctx, state, definition.BaseURL+"detail/"+id+".html")
	if err != nil {
		return spider.MediaDetail{}, err
	}
	detail, err := libvioMediaDetail(definition, body)
	if err != nil || len(detail.EpisodeGroups) > 0 {
		return detail, err
	}
	searchBody, searchErr := p.libvioGet(ctx, state, definition.BaseURL+"search/-------------.html?wd="+url.QueryEscape(detail.Media.Title))
	if searchErr != nil {
		return detail, nil
	}
	for _, item := range libvioItems(definition, definition.BaseURL, searchBody) {
		if item.ExternalID == externalID {
			resolvedBody, err := p.libvioGet(ctx, state, definition.BaseURL+"detail/"+id+".html")
			if err == nil {
				if refreshed, err := libvioMediaDetail(definition, resolvedBody); err == nil && len(refreshed.EpisodeGroups) > 0 {
					return refreshed, nil
				}
			}
		}
	}
	return detail, nil
}

func libvioStripID(definition sourceDefinition, externalID string) (string, error) {
	prefix := definition.ID + ":"
	if !strings.HasPrefix(externalID, prefix) {
		return "", business("INVALID_ARGUMENT", "资源不属于当前源", false, nil)
	}
	id := strings.TrimPrefix(externalID, prefix)
	if id == "" || strings.ContainsAny(id, "/:?&#") {
		return "", business("INVALID_ARGUMENT", "无效的资源标识", false, nil)
	}
	return id, nil
}

func (p *vodPlugin) libvioPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	detail, err := p.libvioDetail(ctx, state, definition, mediaExternalID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	if len(detail.EpisodeGroups) == 0 {
		return spider.EpisodeGroup{}, business("FILE_NOT_PLAYABLE", "该媒体没有可播放的剧集", false, nil)
	}
	if groupExternalID == "" {
		return detail.EpisodeGroups[0], nil
	}
	for _, group := range detail.EpisodeGroups {
		if group.ExternalID == groupExternalID {
			return group, nil
		}
	}
	return spider.EpisodeGroup{}, business("NOT_FOUND", "线路不存在", false, nil)
}

func (p *vodPlugin) libvioResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
	if ref.Kind != "spider_play_id" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "不支持的资源类型", false, nil)
	}
	rawID := firstNonEmpty(ref.ExternalID, ref.ID)
	prefix := definition.ID + ":"
	if !strings.HasPrefix(rawID, prefix) {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "资源不属于当前源", false, nil)
	}
	parts := strings.Split(strings.TrimPrefix(rawID, prefix), ":")
	if len(parts) != 3 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	mediaID, sid, indexText := parts[0], parts[1], parts[2]
	index, err := strconv.Atoi(indexText)
	if err != nil || index < 1 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的剧集序号", false, nil)
	}
	target := fmt.Sprintf("%sw/%s-%s-%d.html", definition.BaseURL, mediaID, sid, index)
	body, err := p.libvioGet(ctx, state, target)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	match := libvioPlayerPattern.FindStringSubmatch(string(body))
	if len(match) != 2 {
		if strings.Contains(string(body), `data-lv-gate-code="NEED_LOGIN"`) {
			return spider.ResolveResult{}, business("AUTHENTICATION_REQUIRED", "该线路需登录后观看，请切换其他线路或配置 Cookie", false, nil)
		}
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该播放页没有返回视频地址", false, nil)
	}
	var payload struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(match[1]), &payload); err != nil {
		return spider.ResolveResult{}, business("PARSE_ERROR", "立播播放数据无法解析", false, err)
	}
	protocolName, container, mimeType, ok := directMediaType(payload.URL)
	if !ok {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "不支持的视频格式", false, nil)
	}
	return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
		ID:        truncate(firstNonEmpty(ref.ID, "libvio-candidate"), 256),
		Protocol:  protocolName,
		Delivery:  "direct",
		URL:       payload.URL,
		Headers:   map[string]string{"User-Agent": firstNonEmpty(state.userAgent, libvioUserAgent), "Referer": definition.BaseURL},
		MIMEType:  mimeType,
		Container: container,
	}}), nil
}
