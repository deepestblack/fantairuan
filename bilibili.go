package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

type biliSearchItem struct {
	Bvid        string `json:"bvid"`
	Title       string `json:"title"`
	Pic         string `json:"pic"`
	Duration    string `json:"duration"`
	Author      string `json:"author"`
	Description string `json:"description"`
	Typename    string `json:"typename"`
}

type biliSearchResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		NumResults int64            `json:"numResults"`
		NumPages   int              `json:"numPages"`
		Result     []biliSearchItem `json:"result"`
	} `json:"data"`
}

type biliPopularResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		List []struct {
			Bvid     string `json:"bvid"`
			Title    string `json:"title"`
			Pic      string `json:"pic"`
			Desc     string `json:"desc"`
			Duration int64  `json:"duration"`
			Tname    string `json:"tname"`
			Owner    struct {
				Name string `json:"name"`
			} `json:"owner"`
		} `json:"list"`
	} `json:"data"`
}

type biliPage struct {
	Cid      int64  `json:"cid"`
	Page     int    `json:"page"`
	Part     string `json:"part"`
	Duration int    `json:"duration"`
}

type biliViewResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Bvid  string `json:"bvid"`
		Title string `json:"title"`
		Pic   string `json:"pic"`
		Desc  string `json:"desc"`
		Tname string `json:"tname"`
		Owner struct {
			Name string `json:"name"`
		} `json:"owner"`
		Pages []biliPage `json:"pages"`
	} `json:"data"`
}

type biliPlayURLResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Durl []struct {
			URL string `json:"url"`
		} `json:"durl"`
	} `json:"data"`
}

func biliMediaID(definition sourceDefinition, bvid string) string {
	return definition.ID + ":" + bvid
}

func parseBiliMediaID(definition sourceDefinition, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	prefix := definition.ID + ":"
	if !strings.HasPrefix(raw, prefix) {
		return "", business("INVALID_ARGUMENT", "invalid bilibili media id", false, nil)
	}
	bvid := strings.TrimPrefix(raw, prefix)
	if bvid == "" || len(bvid) > 32 || strings.ContainsAny(bvid, ": \t\r\n") {
		return "", business("INVALID_ARGUMENT", "invalid bilibili media id", false, nil)
	}
	return bvid, nil
}

func biliEpisodeID(definition sourceDefinition, bvid string, cid int64) string {
	return fmt.Sprintf("%s:%s:%d", definition.ID, bvid, cid)
}

func parseBiliEpisodeID(definition sourceDefinition, raw string) (string, int64, error) {
	raw = strings.TrimSpace(raw)
	prefix := definition.ID + ":"
	if !strings.HasPrefix(raw, prefix) {
		return "", 0, business("INVALID_ARGUMENT", "invalid bilibili play id", false, nil)
	}
	parts := strings.Split(strings.TrimPrefix(raw, prefix), ":")
	if len(parts) != 2 || parts[0] == "" {
		return "", 0, business("INVALID_ARGUMENT", "invalid bilibili play id", false, nil)
	}
	cid, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || cid <= 0 {
		return "", 0, business("INVALID_ARGUMENT", "invalid bilibili play id", false, nil)
	}
	return parts[0], cid, nil
}

func biliImage(raw string) string {
	return coverURL(raw)
}

func (p *vodPlugin) biliEnsureBuvid(ctx context.Context, state sourceState) (string, string) {
	p.mu.RLock()
	buvid3, buvid4 := p.biliBuvid3, p.biliBuvid4
	p.mu.RUnlock()
	if buvid3 != "" || buvid4 != "" {
		return buvid3, buvid4
	}
	headers := map[string]string{
		"Accept":     "application/json, text/plain, */*",
		"Referer":    "https://www.bilibili.com/",
		"User-Agent": browserUA(state),
	}
	response, err := rawHTTPRequest(ctx, "GET", bilibiliAPIBase+"/x/frontend/finger/spi", headers, nil, state.timeoutMs)
	if err != nil || response.Status < 200 || response.Status >= 300 {
		return "", ""
	}
	var payload struct {
		Data struct {
			B3 string `json:"b_3"`
			B4 string `json:"b_4"`
		} `json:"data"`
	}
	if json.Unmarshal(trimJSONPrefix(response.Body), &payload) != nil {
		return "", ""
	}
	buvid3 = strings.TrimSpace(payload.Data.B3)
	buvid4 = strings.TrimSpace(payload.Data.B4)
	if buvid3 != "" || buvid4 != "" {
		p.mu.Lock()
		p.biliBuvid3, p.biliBuvid4 = buvid3, buvid4
		p.mu.Unlock()
	}
	return buvid3, buvid4
}

func (p *vodPlugin) biliHeaders(ctx context.Context, state sourceState, referer string) map[string]string {
	headers := map[string]string{
		"Accept":     "application/json, text/plain, */*",
		"Referer":    referer,
		"User-Agent": browserUA(state),
	}
	cookies := make([]string, 0, 2)
	if strings.TrimSpace(state.cookie) != "" {
		cookies = append(cookies, strings.TrimSpace(state.cookie))
	}
	buvid3, buvid4 := p.biliEnsureBuvid(ctx, state)
	if buvid3 != "" && !strings.Contains(state.cookie, "buvid3=") {
		cookies = append(cookies, "buvid3="+buvid3)
	}
	if buvid4 != "" && !strings.Contains(state.cookie, "buvid4=") {
		cookies = append(cookies, "buvid4="+buvid4)
	}
	if len(cookies) > 0 {
		headers["Cookie"] = strings.Join(cookies, "; ")
	}
	return headers
}

func biliAPIError(code int, message string) error {
	if code == 0 {
		return nil
	}
	switch code {
	case -404:
		return business("NOT_FOUND", firstNonEmpty(message, "Bilibili resource not found"), false, nil)
	case -400:
		return business("INVALID_ARGUMENT", firstNonEmpty(message, "Bilibili rejected the request"), false, nil)
	case -101:
		return business("AUTHENTICATION_REQUIRED", firstNonEmpty(message, "Bilibili login is required"), false, nil)
	case -352, -412, -403:
		return business("CAPTCHA_REQUIRED", firstNonEmpty(message, "Bilibili 风控拦截，请在数据源 Cookie 中填入登录 Cookie 后重试"), false, nil)
	case -509:
		return business("RATE_LIMITED", firstNonEmpty(message, "Bilibili rate limited"), true, nil)
	default:
		return business("PROVIDER_UNAVAILABLE", firstNonEmpty(message, fmt.Sprintf("Bilibili API error %d", code)), false, nil)
	}
}

func (p *vodPlugin) biliGetJSON(ctx context.Context, state sourceState, target, referer string, output any) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		headers := p.biliHeaders(ctx, state, referer)
		response, err := rawHTTPRequest(ctx, "GET", target, headers, nil, state.timeoutMs)
		if err != nil {
			return err
		}
		body := strings.ToLower(string(response.Body))
		if response.Status == 412 || response.Status == 429 || strings.Contains(body, "voucher") ||
			strings.Contains(body, "just a moment") || strings.Contains(body, "challenge-platform") {
			if response.Status == 429 {
				lastErr = business("RATE_LIMITED", "Bilibili rate limited", true, nil)
			} else {
				lastErr = business("CAPTCHA_REQUIRED", "Bilibili 风控拦截，请在数据源 Cookie 中填入登录 Cookie 后重试", false, nil)
			}
			continue
		}
		if response.Status < 200 || response.Status >= 300 {
			return upstreamStatusError(response.Status, response.Headers)
		}
		if err := json.Unmarshal(trimJSONPrefix(response.Body), output); err != nil {
			lastErr = business("CAPTCHA_REQUIRED", "Bilibili 返回了非 JSON 响应，可能需要 Cookie 或人机验证", false, err)
			continue
		}
		return nil
	}
	if lastErr == nil {
		lastErr = business("CAPTCHA_REQUIRED", "Bilibili 风控拦截，请在数据源 Cookie 中填入登录 Cookie 后重试", false, nil)
	}
	return lastErr
}

func (p *vodPlugin) biliSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	query := url.Values{
		"search_type": {"video"},
		"keyword":     {keyword},
		"page":        {strconv.Itoa(page)},
		"order":       {"totalrank"},
	}
	var response biliSearchResponse
	if err := p.biliGetJSON(ctx, state, bilibiliAPIBase+"/x/web-interface/search/type?"+query.Encode(), "https://search.bilibili.com/", &response); err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	if err := biliAPIError(response.Code, response.Message); err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items := make([]spider.MediaItem, 0, len(response.Data.Result))
	seen := make(map[string]bool)
	for _, result := range response.Data.Result {
		bvid := strings.TrimSpace(result.Bvid)
		title := cleanText(result.Title)
		if bvid == "" || title == "" || seen[bvid] {
			continue
		}
		seen[bvid] = true
		subtitle := ""
		if author := cleanText(result.Author); author != "" {
			subtitle = "UP主 · " + author
		}
		items = append(items, spider.MediaItem{
			ExternalID: biliMediaID(definition, bvid),
			Title:      truncate(title, 512),
			Subtitle:   truncate(subtitle, 256),
			Kind:       spider.MediaKindOther,
			CoverURL:   biliImage(result.Pic),
			Summary:    truncate(cleanText(result.Description), 16384),
			Genres:     cleanGenres(result.Typename),
		})
	}
	total := response.Data.NumResults
	hasMore := page < response.Data.NumPages
	return spider.PageResult[spider.MediaItem]{
		Items:      nonNilItems(items),
		Total:      &total,
		HasMore:    hasMore,
		NextCursor: nextPageCursor(page, hasMore),
	}, nil
}

func (p *vodPlugin) biliHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	var response biliPopularResponse
	if err := p.biliGetJSON(ctx, state, bilibiliAPIBase+"/x/web-interface/popular?ps=20&pn=1", "https://www.bilibili.com/", &response); err != nil {
		return spider.HomeResult{}, err
	}
	if err := biliAPIError(response.Code, response.Message); err != nil {
		return spider.HomeResult{}, err
	}
	items := make([]spider.MediaItem, 0, len(response.Data.List))
	seen := make(map[string]bool)
	for _, entry := range response.Data.List {
		bvid := strings.TrimSpace(entry.Bvid)
		title := cleanText(entry.Title)
		if bvid == "" || title == "" || seen[bvid] {
			continue
		}
		seen[bvid] = true
		subtitle := ""
		if author := cleanText(entry.Owner.Name); author != "" {
			subtitle = "UP主 · " + author
		}
		items = append(items, spider.MediaItem{
			ExternalID: biliMediaID(definition, bvid),
			Title:      truncate(title, 512),
			Subtitle:   truncate(subtitle, 256),
			Kind:       spider.MediaKindOther,
			CoverURL:   biliImage(entry.Pic),
			Summary:    truncate(cleanText(entry.Desc), 16384),
			Genres:     cleanGenres(entry.Tname),
		})
	}
	sections := []spider.HomeSection{}
	if len(items) > 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-popular", definition.Name+" · 热门", spider.HomeSectionTypeMediaList, nonNilItems(items)))
	}
	return spider.HomeResult{Sections: sections}, nil
}

func biliViewGroups(definition sourceDefinition, view biliViewResponse) []spider.EpisodeGroup {
	episodes := make([]spider.Episode, 0, len(view.Data.Pages))
	for index, page := range view.Data.Pages {
		if page.Cid <= 0 {
			continue
		}
		number := page.Page
		if number < 1 {
			number = index + 1
		}
		name := firstNonEmpty(cleanText(page.Part), fmt.Sprintf("P%d", number))
		episodeID := biliEpisodeID(definition, firstNonEmpty(view.Data.Bvid, ""), page.Cid)
		episodes = append(episodes, spider.Episode{
			ExternalID: truncate(episodeID, 256),
			Index:      number,
			Name:       truncate(name, 512),
			Resource: spider.ResourceRef{
				ID:         truncate(episodeID, 256),
				Kind:       "spider_play_id",
				ExternalID: truncate(episodeID, 256),
			},
		})
	}
	if len(episodes) == 0 {
		return []spider.EpisodeGroup{}
	}
	return []spider.EpisodeGroup{{
		ExternalID: "pages",
		Name:       "分P",
		Episodes:   episodes,
	}}
}

func (p *vodPlugin) biliDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	bvid, err := parseBiliMediaID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	query := url.Values{"bvid": {bvid}}
	var view biliViewResponse
	if err := p.biliGetJSON(ctx, state, bilibiliAPIBase+"/x/web-interface/view?"+query.Encode(), "https://www.bilibili.com/", &view); err != nil {
		return spider.MediaDetail{}, err
	}
	if err := biliAPIError(view.Code, view.Message); err != nil {
		return spider.MediaDetail{}, err
	}
	if strings.TrimSpace(view.Data.Bvid) == "" {
		view.Data.Bvid = bvid
	}
	title := cleanText(view.Data.Title)
	if title == "" {
		return spider.MediaDetail{}, business("PARSE_ERROR", "Bilibili video has no title", false, nil)
	}
	subtitle := ""
	if author := cleanText(view.Data.Owner.Name); author != "" {
		subtitle = "UP主 · " + author
	}
	media := spider.MediaItem{
		ExternalID: externalID,
		Title:      truncate(title, 512),
		Subtitle:   truncate(subtitle, 256),
		Kind:       spider.MediaKindOther,
		CoverURL:   biliImage(view.Data.Pic),
		Summary:    truncate(cleanText(view.Data.Desc), 16384),
		Genres:     cleanGenres(view.Data.Tname),
	}
	return spider.MediaDetail{
		Media:         media,
		Description:   truncate(cleanText(view.Data.Desc), 16384),
		Genres:        media.Genres,
		EpisodeGroups: biliViewGroups(definition, view),
	}, nil
}

func (p *vodPlugin) biliPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	bvid, err := parseBiliMediaID(definition, mediaExternalID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	query := url.Values{"bvid": {bvid}}
	var view biliViewResponse
	if err := p.biliGetJSON(ctx, state, bilibiliAPIBase+"/x/web-interface/view?"+query.Encode(), "https://www.bilibili.com/", &view); err != nil {
		return spider.EpisodeGroup{}, err
	}
	if err := biliAPIError(view.Code, view.Message); err != nil {
		return spider.EpisodeGroup{}, err
	}
	if strings.TrimSpace(view.Data.Bvid) == "" {
		view.Data.Bvid = bvid
	}
	groups := biliViewGroups(definition, view)
	if len(groups) == 0 {
		return spider.EpisodeGroup{}, business("FILE_NOT_PLAYABLE", "该视频没有可播放的分P", false, nil)
	}
	for _, group := range groups {
		if groupExternalID == "" || group.ExternalID == groupExternalID {
			return group, nil
		}
	}
	return spider.EpisodeGroup{}, business("NOT_FOUND", "分P线路不存在", false, nil)
}

func (p *vodPlugin) biliResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
	if ref.Kind != "spider_play_id" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "不支持的资源类型", false, nil)
	}
	rawID := firstNonEmpty(ref.ExternalID, ref.ID)
	bvid, cid, err := parseBiliEpisodeID(definition, rawID)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	query := url.Values{
		"bvid":         {bvid},
		"cid":          {strconv.FormatInt(cid, 10)},
		"qn":           {"64"},
		"fnval":        {"1"},
		"platform":     {"html5"},
		"high_quality": {"1"},
	}
	var playURL biliPlayURLResponse
	if err := p.biliGetJSON(ctx, state, bilibiliAPIBase+"/x/player/playurl?"+query.Encode(), "https://www.bilibili.com/", &playURL); err != nil {
		return spider.ResolveResult{}, err
	}
	if err := biliAPIError(playURL.Code, playURL.Message); err != nil {
		return spider.ResolveResult{}, err
	}
	if len(playURL.Data.Durl) == 0 {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "Bilibili 没有返回可播放地址", false, nil)
	}
	streamURL := strings.TrimSpace(playURL.Data.Durl[0].URL)
	protocolName, container, mimeType, ok := directMediaType(streamURL)
	if !ok {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "Bilibili 返回的不是可直接播放的视频直链", false, nil)
	}
	return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
		ID:       firstNonEmpty(ref.ID, rawID, "candidate-1"),
		Protocol: protocolName,
		Delivery: "direct",
		URL:      streamURL,
		Headers: map[string]string{
			"Referer":    "https://www.bilibili.com/",
			"User-Agent": browserUA(state),
		},
		MIMEType:  mimeType,
		Container: container,
	}}), nil
}
