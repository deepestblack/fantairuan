package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	fengyunBaseURL   = "https://maihaolian.com/"
	fengyunUserAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 16_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/16.0 Mobile/15E148 Safari/604.1"
)

var (
	fengyunTokenPattern      = regexp.MustCompile(`var\s+t\s*=\s*"([a-fA-F0-9]{64})";\s*document\.cookie\s*=\s*"pddf_t="`)
	fengyunCardPattern       = regexp.MustCompile(`(?s)<a[^>]*class="public-list-exp"[^>]*>.*?</a>`)
	fengyunHrefPattern       = regexp.MustCompile(`href="([^"]+)"`)
	fengyunTitlePattern      = regexp.MustCompile(`title="([^"]*)"`)
	fengyunAltPattern        = regexp.MustCompile(`alt="([^"]*)"`)
	fengyunImgPattern        = regexp.MustCompile(`(?s)<img\b[^>]*>`)
	fengyunDataSrc           = regexp.MustCompile(`data-src="([^"]*)"`)
	fengyunSrcAttr           = regexp.MustCompile(`\ssrc="([^"]*)"`)
	fengyunRemarks           = regexp.MustCompile(`(?s)<span class="public-list-prb[^"]*"[^>]*>(.*?)</span>`)
	fengyunPagePattern       = regexp.MustCompile(`当前(\d+)/(\d+)页`)
	fengyunPageLinkPattern   = regexp.MustCompile(`/page/(\d+)\.html`)
	fengyunSearchPagePattern = regexp.MustCompile(`----------(\d+)---\.html`)
	fengyunBoxPattern        = regexp.MustCompile(`(?s)<div\s+class="anthology-list-box[^"]*"[^>]*>(.*?)</ul>`)
	fengyunTabPattern        = regexp.MustCompile(`(?s)<a class="swiper-slide"[^>]*aria-label="(\d+)\s*/\s*\d+"[^>]*>(.*?)</a>`)
	fengyunEpPattern         = regexp.MustCompile(`(?s)<a[^>]*href="([^"]*?/play/(\d+)-(\d+)-(\d+)\.html)"[^>]*>(.*?)</a>`)
	fengyunInfoPattern       = regexp.MustCompile(`(?s)<div class="slide-info hide">(.*?)</div>`)
	fengyunStrong            = regexp.MustCompile(`(?s)<strong[^>]*>(.*?)</strong>(.*)`)
	fengyunDescPattern       = regexp.MustCompile(`(?s)<div id="height_limit"[^>]*>(.*?)</div>`)
	fengyunPlayer            = regexp.MustCompile(`var player_aaaa=\{`)
	fengyunDemoPaths         = []string{"/api/vod/demo/playlist.m3u8", "yun.jiexicn.top", "console.lookbook.top"}
)

type fengyunState struct {
	mu    sync.RWMutex
	token string
}

func (p *vodPlugin) fengyunCache() *fengyunState {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fengyun == nil {
		p.fengyun = &fengyunState{}
	}
	return p.fengyun
}

func fengyunHeaders(state sourceState, token string) map[string]string {
	headers := map[string]string{
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "zh-CN,zh;q=0.9",
		"User-Agent":      firstNonEmpty(state.userAgent, fengyunUserAgent),
	}
	cookies := make([]string, 0, 2)
	if token != "" {
		cookies = append(cookies, "pddf_t="+token)
	}
	if trimmed := strings.TrimSpace(state.cookie); trimmed != "" {
		if strings.Contains(strings.ToLower(trimmed), "pddf_t=") {
			token = ""
		}
		cookies = append(cookies, trimmed)
	}
	if len(cookies) > 0 {
		headers["Cookie"] = strings.Join(cookies, "; ")
	}
	return headers
}

func fengyunNeedsCaptcha(body []byte) bool {
	text := string(body)
	return strings.Contains(text, "系统安全验证") || strings.Contains(text, "captcha.php?type=verify")
}

func fengyunChallengeToken(body []byte) string {
	match := fengyunTokenPattern.FindSubmatch(body)
	if len(match) != 2 {
		return ""
	}
	return string(match[1])
}

func (p *vodPlugin) fengyunGet(ctx context.Context, state sourceState, target string) ([]byte, error) {
	cache := p.fengyunCache()
	cache.mu.RLock()
	token := cache.token
	cache.mu.RUnlock()

	response, err := rawHTTPRequest(ctx, "GET", target, fengyunHeaders(state, token), nil, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	if challengeToken := fengyunChallengeToken(response.Body); challengeToken != "" {
		cache.mu.Lock()
		cache.token = challengeToken
		cache.mu.Unlock()
		response, err = rawHTTPRequest(ctx, "GET", target, fengyunHeaders(state, challengeToken), nil, state.timeoutMs)
		if err != nil {
			return nil, err
		}
	}
	if fengyunNeedsCaptcha(response.Body) {
		return nil, business("CAPTCHA_REQUIRED", "风云触发了图片验证码，请在数据源 Cookie 中填入浏览器 Cookie（包含 pddf_t 与 mac_verify）后重试", false, nil)
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, upstreamStatusError(response.Status, response.Headers)
	}
	return response.Body, nil
}

func fengyunImage(raw string) string {
	raw = strings.ReplaceAll(strings.TrimSpace(raw), "&amp;", "&")
	return coverURL(raw)
}

func fengyunItems(definition sourceDefinition, base string, body []byte) []spider.MediaItem {
	items := make([]spider.MediaItem, 0)
	seen := make(map[string]bool)
	for _, card := range fengyunCardPattern.FindAll(body, -1) {
		href := fengyunHrefPattern.FindSubmatch(card)
		idMatch := regexp.MustCompile(`/detail/(\d+)\.html`).FindSubmatch(href[0])
		if len(idMatch) != 2 {
			continue
		}
		id := string(idMatch[1])
		externalID := definition.ID + ":" + id
		if seen[externalID] {
			continue
		}
		seen[externalID] = true
		title := ""
		if match := fengyunTitlePattern.FindSubmatch(card); len(match) == 2 {
			title = cleanText(string(match[1]))
		}
		image := ""
		if img := fengyunImgPattern.Find(card); len(img) > 0 {
			if match := fengyunDataSrc.FindSubmatch(img); len(match) == 2 {
				image = string(match[1])
			} else if match := fengyunSrcAttr.FindSubmatch(img); len(match) == 2 {
				image = string(match[1])
			}
		}
		if title == "" {
			if match := fengyunAltPattern.FindSubmatch(card); len(match) == 2 {
				title = cleanText(string(match[1]))
			}
		}
		if title == "" {
			continue
		}
		remarks := ""
		if match := fengyunRemarks.FindSubmatch(card); len(match) == 2 {
			remarks = cleanText(string(match[1]))
		}
		items = append(items, spider.MediaItem{
			ExternalID: truncate(externalID, 256),
			Title:      truncate(title, 512),
			Subtitle:   truncate(remarks, 256),
			Kind:       spider.MediaKindOther,
			CoverURL:   fengyunImage(absoluteURL(base, image)),
		})
	}
	return items
}

func fengyunPageResult(definition sourceDefinition, base string, body []byte, page int, defaultHasMore bool) spider.PageResult[spider.MediaItem] {
	items := fengyunItems(definition, base, body)
	hasMore := defaultHasMore && len(items) > 0
	if match := fengyunPagePattern.FindSubmatch(body); len(match) == 3 {
		if total, err := strconv.Atoi(string(match[2])); err == nil {
			hasMore = page < total
		}
	}
	if last := fengyunLastPage(body); last > 1 {
		hasMore = hasMore && page < last
	}
	return finishPage(items, -1, page, hasMore)
}

func fengyunLastPage(body []byte) int {
	last := 1
	for _, match := range fengyunPageLinkPattern.FindAllSubmatch(body, -1) {
		if page, err := strconv.Atoi(string(match[1])); err == nil && page > last {
			last = page
		}
	}
	for _, match := range fengyunSearchPagePattern.FindAllSubmatch(body, -1) {
		if page, err := strconv.Atoi(string(match[1])); err == nil && page > last {
			last = page
		}
	}
	return last
}

func (p *vodPlugin) fengyunHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	body, err := p.fengyunGet(ctx, state, definition.BaseURL)
	if err != nil {
		return spider.HomeResult{}, err
	}
	items := fengyunItems(definition, definition.BaseURL, body)
	return spider.HomeResult{
		Sections: []spider.HomeSection{
			spider.NewMediaSection(definition.ID+":home", "首页推荐", spider.HomeSectionTypeMediaList, items),
		},
	}, nil
}

type fengyunAjaxPayload struct {
	Code      flexNumber `json:"code"`
	Page      flexNumber `json:"page"`
	PageCount flexNumber `json:"pagecount"`
	List      []struct {
		VodID      flexNumber `json:"vod_id"`
		VodName    string     `json:"vod_name"`
		VodPic     string     `json:"vod_pic"`
		VodClass   string     `json:"vod_class"`
		VodRemarks string     `json:"vod_remarks"`
		VodYear    flexString `json:"vod_year"`
	} `json:"list"`
}

func (p *vodPlugin) fengyunCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	if strings.HasPrefix(categoryID, "/label/") {
		target := definition.BaseURL + strings.TrimPrefix(categoryID, "/")
		if page > 1 {
			target = definition.BaseURL + strings.TrimPrefix(categoryID, "/") + "/page/" + strconv.Itoa(page) + ".html"
		}
		body, err := p.fengyunGet(ctx, state, target)
		if err != nil {
			return spider.PageResult[spider.MediaItem]{}, err
		}
		if fengyunNeedsCaptcha(body) {
			return spider.PageResult[spider.MediaItem]{}, business("CAPTCHA_REQUIRED", "风云精选分类触发了图片验证码，请在数据源 Cookie 中填入浏览器 Cookie（包含 pddf_t 与 mac_verify）后重试", false, nil)
		}
		return fengyunPageResult(definition, definition.BaseURL, body, page, true), nil
	}
	target := fmt.Sprintf("%sindex.php/ajax/data?mid=1&tid=%s&page=%d&limit=20", definition.BaseURL, url.QueryEscape(categoryID), page)
	body, err := p.fengyunGet(ctx, state, target)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	payload, err := fengyunAjaxData(body)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", "风云分类数据无法解析", false, err)
	}
	items := make([]spider.MediaItem, 0, len(payload.List))
	for _, entry := range payload.List {
		id := int64(entry.VodID)
		title := cleanText(entry.VodName)
		if id <= 0 || title == "" {
			continue
		}
		items = append(items, spider.MediaItem{
			ExternalID: truncate(fmt.Sprintf("%s:%d", definition.ID, id), 256),
			Title:      truncate(title, 512),
			Subtitle:   truncate(cleanText(entry.VodRemarks), 256),
			Kind:       kindFromText(entry.VodClass),
			CoverURL:   fengyunImage(absoluteURL(definition.BaseURL, entry.VodPic)),
			Genres:     cleanGenres(entry.VodClass),
		})
	}
	return finishPage(items, -1, page, int64(payload.Page) < int64(payload.PageCount)), nil
}

func fengyunAjaxData(body []byte) (fengyunAjaxPayload, error) {
	var payload fengyunAjaxPayload
	data := trimJSONPrefix(body)
	if len(data) > 0 && data[0] != '{' {
		if start := bytes.Index(data, []byte(`{"code":1`)); start >= 0 {
			data = data[start:]
		}
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return payload, err
	}
	if payload.Code != 1 {
		return payload, fmt.Errorf("ajax code = %d", payload.Code)
	}
	return payload, nil
}

func (p *vodPlugin) fengyunSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	target := definition.BaseURL + "search/-------------.html?wd=" + url.QueryEscape(keyword)
	if page > 1 {
		target = definition.BaseURL + "search/" + url.QueryEscape(keyword) + "----------" + strconv.Itoa(page) + "---.html"
	}
	body, err := p.fengyunGet(ctx, state, target)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	if fengyunNeedsCaptcha(body) {
		return spider.PageResult[spider.MediaItem]{}, challengeRequiredError()
	}
	return fengyunPageResult(definition, definition.BaseURL, body, page, true), nil
}

func fengyunStripID(definition sourceDefinition, externalID string) (string, error) {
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

func fengyunDetail(definition sourceDefinition, body []byte) (spider.MediaDetail, error) {
	page := string(body)
	mediaID := ""
	if match := regexp.MustCompile(`/play/(\d+)-\d+-\d+\.html`).FindStringSubmatch(page); len(match) == 2 {
		mediaID = match[1]
	}
	if mediaID == "" {
		if match := regexp.MustCompile(`/detail/(\d+)\.html`).FindStringSubmatch(page); len(match) == 2 {
			mediaID = match[1]
		}
	}
	title := ""
	if match := regexp.MustCompile(`(?s)<h3 class="slide-info-title[^"]*">(.*?)</h3>`).FindStringSubmatch(page); len(match) == 2 {
		title = cleanText(match[1])
	}
	if title == "" {
		title = cleanText(firstHeadingText(body))
	}
	cover := ""
	if match := regexp.MustCompile(`(?s)<div class="detail-pic">(.*?)</div>`).FindStringSubmatch(page); len(match) == 2 {
		if img := fengyunImgPattern.FindStringSubmatch(match[1]); len(img) == 1 {
			if src := fengyunDataSrc.FindStringSubmatch(img[0]); len(src) == 2 {
				cover = src[1]
			} else if src := fengyunSrcAttr.FindStringSubmatch(img[0]); len(src) == 2 {
				cover = src[1]
			}
		}
	}
	detail := spider.MediaDetail{
		Media: spider.MediaItem{
			ExternalID: truncate(definition.ID+":"+mediaID, 256),
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
			CoverURL:   fengyunImage(absoluteURL(definition.BaseURL, cover)),
		},
		EpisodeGroups: []spider.EpisodeGroup{},
	}
	for _, info := range fengyunInfoPattern.FindAllStringSubmatch(page, -1) {
		text := cleanText(info[1])
		if text == "" {
			continue
		}
		strong := fengyunStrong.FindStringSubmatch(info[1])
		if len(strong) != 3 {
			if year, err := strconv.Atoi(text); err == nil && year >= 1900 && year <= 2100 {
				detail.Media.Year = &year
			}
			continue
		}
		label, value := cleanText(strong[1]), cleanText(strong[2])
		switch strings.TrimRight(label, ":：") {
		case "类型":
			detail.Media.Genres = cleanGenres(value)
			detail.Media.Kind = kindFromText(value)
		case "演员":
			for _, name := range strings.Split(value, ",") {
				if name = cleanText(name); name != "" {
					detail.Credits = append(detail.Credits, spider.Credit{Name: truncate(name, 128), Role: "演员"})
				}
			}
		case "导演":
			for _, name := range strings.Split(value, ",") {
				if name = cleanText(name); name != "" {
					detail.Credits = append(detail.Credits, spider.Credit{Name: truncate(name, 128), Role: "导演"})
				}
			}
		case "连载":
			detail.Media.Subtitle = truncate(value, 256)
		}
	}
	if match := fengyunDescPattern.FindStringSubmatch(page); len(match) == 2 {
		description := strings.TrimPrefix(cleanText(match[1]), "简介:")
		detail.Description = truncate(description, 16384)
		detail.Media.Summary = truncate(description, 16384)
	}
	labels := make(map[string]string)
	for _, tab := range fengyunTabPattern.FindAllStringSubmatch(page, -1) {
		labels[tab[1]] = truncate(cleanText(regexp.MustCompile(`(?s)<span class="badge".*?</span>`).ReplaceAllString(strings.ReplaceAll(tab[2], "&nbsp;", " "), "")), 128)
	}
	for _, box := range fengyunBoxPattern.FindAllStringSubmatch(page, -1) {
		episodes := make([]spider.Episode, 0)
		sid := ""
		for _, entry := range fengyunEpPattern.FindAllStringSubmatch(box[1], -1) {
			urlID, entrySID, epText := entry[2], entry[3], entry[4]
			if mediaID != "" && urlID != mediaID {
				continue
			}
			ep, err := strconv.Atoi(epText)
			if err != nil || ep < 1 {
				continue
			}
			if sid == "" {
				sid = entrySID
			}
			epName := cleanText(entry[5])
			if _, err := strconv.Atoi(epName); err == nil {
				epName = fmt.Sprintf("第%02d集", ep)
			}
			externalID := fmt.Sprintf("%s:%s:%s:%d", definition.ID, mediaID, entrySID, ep)
			episodes = append(episodes, spider.Episode{
				ExternalID: truncate(externalID, 256),
				Index:      ep,
				Name:       truncate(epName, 512),
				Resource: spider.ResourceRef{
					ID:         truncate(fmt.Sprintf("fengyun-%s-%s-%d", mediaID, entrySID, ep), 256),
					Kind:       "spider_play_id",
					ExternalID: truncate(externalID, 256),
				},
			})
		}
		if len(episodes) == 0 || sid == "" {
			continue
		}
		groupName := labels[sid]
		if groupName == "" {
			groupName = "线路" + sid
		}
		sort.Slice(episodes, func(left, right int) bool {
			return episodes[left].Index < episodes[right].Index
		})
		detail.EpisodeGroups = append(detail.EpisodeGroups, spider.EpisodeGroup{
			ExternalID: truncate(definition.ID+":"+mediaID+":"+sid, 256),
			Name:       truncate(groupName, 128),
			Episodes:   episodes,
		})
	}
	return detail, nil
}

func (p *vodPlugin) fengyunDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	id, err := fengyunStripID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	body, err := p.fengyunGet(ctx, state, definition.BaseURL+"detail/"+id+".html")
	if err != nil {
		return spider.MediaDetail{}, err
	}
	return fengyunDetail(definition, body)
}

func (p *vodPlugin) fengyunPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	detail, err := p.fengyunDetail(ctx, state, definition, mediaExternalID)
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

func fengyunPlayerJSON(body []byte) (json.RawMessage, error) {
	locations := fengyunPlayer.FindIndex(body)
	if len(locations) == 0 {
		return nil, business("FILE_NOT_PLAYABLE", "该播放页没有返回视频地址", false, nil)
	}
	index := locations[0]
	start := index + len("var player_aaaa=")
	depth, inString, quote, escaped := 0, false, byte(0), false
	for pos := start; pos < len(body); pos++ {
		char := body[pos]
		if inString {
			if escaped {
				escaped = false
			} else if char == '\\' {
				escaped = true
			} else if char == quote {
				inString = false
			}
			continue
		}
		switch char {
		case '"', '\'':
			inString, quote = true, char
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return json.RawMessage(body[start : pos+1]), nil
			}
		}
	}
	return nil, business("PARSE_ERROR", "风云播放数据无法解析", false, nil)
}

func fengyunPlayableURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" || strings.HasPrefix(lower, "nby-") {
		return false
	}
	for _, demo := range fengyunDemoPaths {
		if strings.Contains(lower, demo) {
			return false
		}
	}
	_, _, _, ok := directMediaType(raw)
	return ok
}

func (p *vodPlugin) fengyunResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
	if ref.Kind != "spider_play_id" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "不支持的资源类型", false, nil)
	}
	rawID := firstNonEmpty(ref.ExternalID, ref.ID)
	prefix := definition.ID + ":"
	if !strings.HasPrefix(rawID, prefix) {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "资源不属于当前源", false, nil)
	}
	parts := strings.Split(strings.TrimPrefix(rawID, prefix), ":")
	if len(parts) != 3 && len(parts) != 4 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	mediaID, sid := parts[0], parts[1]
	epText := parts[len(parts)-1]
	ep, err := strconv.Atoi(epText)
	if err != nil || ep < 1 || strings.ContainsAny(mediaID+sid, "/:?&#") {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	target := fmt.Sprintf("%splay/%s-%s-%d.html", definition.BaseURL, mediaID, sid, ep)
	body, err := p.fengyunGet(ctx, state, target)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	raw, err := fengyunPlayerJSON(body)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	var payload struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return spider.ResolveResult{}, business("PARSE_ERROR", "风云播放数据无法解析", false, err)
	}
	if !fengyunPlayableURL(payload.URL) {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该线路为加密流，暂不支持播放", false, nil)
	}
	protocolName, container, mimeType, _ := directMediaType(payload.URL)
	return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
		ID:        truncate(firstNonEmpty(ref.ID, "fengyun-candidate"), 256),
		Protocol:  protocolName,
		Delivery:  "direct",
		URL:       payload.URL,
		Headers:   map[string]string{"User-Agent": firstNonEmpty(state.userAgent, fengyunUserAgent), "Referer": definition.BaseURL},
		MIMEType:  mimeType,
		Container: container,
	}}), nil
}
