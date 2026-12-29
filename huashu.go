package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	huashuOrigin      = "https://www.wasu.cn"
	huashuSuggestURL  = "https://ups.5g.wasu.tv/rmp-user-suggest/1000101/hzhs/searchServlet"
	huashuNewsURL     = "https://mcspapp.5g.wasu.tv/bvradio_app/hzhs/newsServlet"
	huashuPlayURL     = "https://mcspapp.5g.wasu.tv/thirdApiFile/file/getPlayUrl"
	huashuUAOld       = "Mozilla/5.0 (Windows NT 6.1; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/50.0.2661.87 Safari/537.36"
	huashuUAEdge      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0"
	huashuKeyTTL      = 10 * time.Minute
	huashuDefaultLine = "default"
)

var (
	huashuIndexPattern = regexp.MustCompile(`src="(/[\d.]+/assets/js/index-[\w.-]+\.js)"`)
	huashuKeyPattern   = regexp.MustCompile(`const \w+="([^"]+)",\w+="([^"]+)",\w+="([^"]+)"`)
)

type huashuItem struct {
	NodeID      flexString `json:"nodeId"`
	NewsID      flexString `json:"newsId"`
	Title       string     `json:"title"`
	HPic        string     `json:"hPic"`
	EpisodeDesc string     `json:"episodeDesc"`
	PubTime     string     `json:"pubTime"`
}

type huashuFile struct {
	PlayURL string `json:"playUrl"`
}

type huashuVod struct {
	Title    string       `json:"title"`
	Episode  flexString   `json:"episode"`
	FileList []huashuFile `json:"fileList"`
}

type huashuDetail struct {
	Title        string      `json:"title"`
	HPic         string      `json:"hPic"`
	Director     string      `json:"director"`
	Actor        string      `json:"actor"`
	EpisodeDesc  string      `json:"episodeDesc"`
	PubTime      string      `json:"pubTime"`
	CountryTag   string      `json:"countryTag"`
	NewsAbstract string      `json:"newsAbstract"`
	VodList      []huashuVod `json:"vodList"`
}

func huashuSign(key []byte, payload string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (p *vodPlugin) huashuSigningKey(ctx context.Context, state sourceState) ([]byte, error) {
	p.mu.RLock()
	cached := p.huashuKeyVal
	fetchedAt := p.huashuKeyAt
	p.mu.RUnlock()
	if cached != "" && time.Since(fetchedAt) < huashuKeyTTL {
		return base64.StdEncoding.DecodeString(cached)
	}
	home, err := httpGet(ctx, huashuOrigin, map[string]string{"User-Agent": huashuUAOld}, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	indexMatch := huashuIndexPattern.FindSubmatch(home)
	if len(indexMatch) < 2 {
		return nil, business("PROVIDER_UNAVAILABLE", "花生站点未找到首页脚本", false, nil)
	}
	script, err := httpGet(ctx, huashuOrigin+string(indexMatch[1]), map[string]string{"User-Agent": huashuUAOld}, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	keyMatch := huashuKeyPattern.FindSubmatch(script)
	if len(keyMatch) < 3 {
		return nil, business("PROVIDER_UNAVAILABLE", "花生站点未找到签名密钥", false, nil)
	}
	key, err := base64.StdEncoding.DecodeString(string(keyMatch[2]))
	if err != nil || len(key) == 0 {
		return nil, business("PROVIDER_UNAVAILABLE", "花生站点签名密钥无效", false, nil)
	}
	p.mu.Lock()
	p.huashuKeyVal = string(keyMatch[2])
	p.huashuKeyAt = time.Now()
	p.mu.Unlock()
	return key, nil
}

func huashuHeaders(key []byte, payload string) map[string]string {
	return map[string]string{
		"Accept":             "application/json, text/plain, */*",
		"Accept-Language":    "zh-CN,zh;q=0.9,en;q=0.8,en-GB;q=0.7,en-US;q=0.6",
		"Cache-Control":      "no-cache",
		"launchchannel":      "web_channel",
		"Origin":             huashuOrigin,
		"Pragma":             "no-cache",
		"Priority":           "u=1, i",
		"Referer":            huashuOrigin,
		"sec-ch-ua":          `"Microsoft Edge";v="143", "Chromium";v="143", "Not A(Brand";v="24"`,
		"sec-ch-ua-mobile":   "?0",
		"sec-ch-ua-platform": `"Windows"`,
		"sec-fetch-dest":     "empty",
		"sec-fetch-mode":     "cors",
		"sec-fetch-site":     "cross-site",
		"siteid":             "1000101",
		"User-Agent":         huashuUAEdge,
		"x-sign":             huashuSign(key, payload),
	}
}

func (p *vodPlugin) huashuRequest(ctx context.Context, state sourceState, definition sourceDefinition, target string, query url.Values, method string, body []byte) ([]byte, error) {
	key, err := p.huashuSigningKey(ctx, state)
	if err != nil {
		return nil, err
	}
	payload := "{}"
	if method == "POST" {
		payload = string(body)
	} else if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := huashuHeaders(key, payload)
	var response []byte
	if method == "POST" {
		headers["Content-Type"] = "application/json"
		response, err = httpPost(ctx, target, headers, body, state.timeoutMs)
	} else {
		response, err = httpGet(ctx, target, headers, state.timeoutMs)
	}
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Code    flexNumber      `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(response, &envelope); err != nil {
		return nil, business("PARSE_ERROR", definition.Name+" 返回的 JSON 无法解析", false, err)
	}
	if envelope.Code != 200 {
		return nil, business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(envelope.Message), definition.Name+" 拒绝了请求"), false, nil)
	}
	return envelope.Data, nil
}

func huashuQueryItems(data []byte, definition sourceDefinition) ([]spider.MediaItem, error) {
	var raw []huashuItem
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, business("PARSE_ERROR", definition.Name+" 列表数据无法解析", false, err)
	}
	items := make([]spider.MediaItem, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, entry := range raw {
		nodeID := strings.TrimSpace(string(entry.NodeID))
		newsID := strings.TrimSpace(string(entry.NewsID))
		title := truncate(cleanText(entry.Title), 512)
		if nodeID == "" || newsID == "" || title == "" {
			continue
		}
		externalID := definition.ID + ":" + nodeID + "@" + newsID
		if seen[externalID] {
			continue
		}
		seen[externalID] = true
		subtitle := cleanText(entry.EpisodeDesc)
		if date := cleanText(entry.PubTime); date != "" {
			subtitle = firstNonEmpty(subtitle, date)
		}
		items = append(items, spider.MediaItem{
			ExternalID: externalID,
			Title:      title,
			Subtitle:   truncate(subtitle, 256),
			Kind:       huashuKind(nodeID),
			CoverURL:   imageURL(entry.HPic),
		})
	}
	return items, nil
}

func huashuKind(nodeID string) spider.MediaKind {
	switch nodeID {
	case "961":
		return spider.MediaKindMovie
	case "962":
		return spider.MediaKindSeries
	case "963":
		return spider.MediaKindAnime
	default:
		return spider.MediaKindOther
	}
}

func huashuConditionParams(categoryID string, page, pageSize int) url.Values {
	return url.Values{
		"functionName": {"getNewsSearchedByCondition"},
		"nodeId":       {categoryID},
		"nodeTag":      {""},
		"yearTag":      {""},
		"countryTag":   {""},
		"orderType":    {"0"},
		"pageSize":     {strconv.Itoa(pageSize)},
		"page":         {strconv.Itoa(page)},
		"keyword":      {""},
		"siteId":       {"1000101"},
	}
}

func (p *vodPlugin) huashuHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	data, err := p.huashuRequest(ctx, state, definition, huashuSuggestURL, huashuConditionParams("961", 1, 12), "GET", nil)
	if err != nil {
		return spider.HomeResult{}, err
	}
	items, err := huashuQueryItems(data, definition)
	if err != nil {
		return spider.HomeResult{}, err
	}
	sections := make([]spider.HomeSection, 0, 2)
	if len(items) > 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-hot", definition.Name+" · 热门", spider.HomeSectionTypeMediaList, items))
	}
	sections = append(sections, spider.NewCategorySection(definition.ID+"-categories", definition.Name+" · 分类", definition.spiderCategories()))
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) huashuCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	data, err := p.huashuRequest(ctx, state, definition, huashuSuggestURL, huashuConditionParams(categoryID, page, 40), "GET", nil)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items, err := huashuQueryItems(data, definition)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	return finishPage(items, int64(len(items)), page, len(items) >= 40), nil
}

func (p *vodPlugin) huashuSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	query := url.Values{
		"functionName":   {"getNewsSearched"},
		"searchNewsType": {"3,4,5"},
		"keyword":        {keyword},
		"pageSize":       {"10"},
		"page":           {strconv.Itoa(page)},
		"siteId":         {"1000101"},
	}
	data, err := p.huashuRequest(ctx, state, definition, huashuSuggestURL, query, "GET", nil)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items, err := huashuQueryItems(data, definition)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	return finishPage(items, int64(len(items)), page, len(items) >= 10), nil
}

func huashuMediaID(definition sourceDefinition, externalID string) (string, string, error) {
	prefix := definition.ID + ":"
	if !strings.HasPrefix(externalID, prefix) {
		return "", "", business("INVALID_ARGUMENT", "media does not belong to this source", false, nil)
	}
	parts := strings.Split(strings.TrimPrefix(externalID, prefix), "@")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", business("INVALID_ARGUMENT", "invalid media id", false, nil)
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
}

func (p *vodPlugin) huashuDetailData(ctx context.Context, state sourceState, definition sourceDefinition, nodeID, newsID string) (huashuDetail, error) {
	query := url.Values{
		"siteId":       {"1000101"},
		"functionName": {"getCurrentNews"},
		"nodeId":       {nodeID},
		"newsId":       {newsID},
		"platform":     {"web"},
	}
	data, err := p.huashuRequest(ctx, state, definition, huashuNewsURL, query, "GET", nil)
	if err != nil {
		return huashuDetail{}, err
	}
	var detail huashuDetail
	if err := json.Unmarshal(data, &detail); err != nil {
		return huashuDetail{}, business("PARSE_ERROR", definition.Name+" 详情数据无法解析", false, err)
	}
	if cleanText(detail.Title) == "" && len(detail.VodList) == 0 {
		return huashuDetail{}, business("NOT_FOUND", "上游没有该媒体", false, nil)
	}
	return detail, nil
}

func huashuPlayableVods(detail huashuDetail) []huashuVod {
	result := make([]huashuVod, 0, len(detail.VodList))
	for _, vod := range detail.VodList {
		for _, file := range vod.FileList {
			if strings.TrimSpace(file.PlayURL) != "" {
				result = append(result, vod)
				break
			}
		}
	}
	return result
}

func huashuEpisodeName(detail huashuDetail, vod huashuVod, total int) string {
	title := cleanText(detail.Title)
	if title == "" {
		title = cleanText(vod.Title)
	}
	episode := cleanText(string(vod.Episode))
	if total == 1 || episode == "" {
		return firstNonEmpty(title, cleanText(vod.Title))
	}
	return "第" + episode + "集"
}

func huashuGroups(definition sourceDefinition, nodeID, newsID string, detail huashuDetail) []spider.EpisodeGroup {
	vods := huashuPlayableVods(detail)
	if len(vods) == 0 {
		return []spider.EpisodeGroup{}
	}
	baseID := definition.ID + ":" + nodeID + "@" + newsID
	episodes := make([]spider.Episode, 0, len(vods))
	for index, vod := range vods {
		externalID := fmt.Sprintf("%s:%d", baseID, index)
		episodes = append(episodes, spider.Episode{
			ExternalID: truncate(externalID, 256),
			Index:      index + 1,
			Name:       truncate(huashuEpisodeName(detail, vod, len(vods)), 512),
			Resource: spider.ResourceRef{
				ID:         truncate(fmt.Sprintf("huasheng-%s-%s-%s-%d", definition.ID, nodeID, newsID, index), 256),
				Kind:       "spider_play_id",
				ExternalID: truncate(externalID, 256),
			},
		})
	}
	return []spider.EpisodeGroup{{
		ExternalID: truncate(baseID+":"+huashuDefaultLine, 256),
		Name:       "专线",
		Episodes:   episodes,
	}}
}

func huashuCredits(director, actor string) []spider.Credit {
	credits := make([]spider.Credit, 0, 8)
	seen := make(map[string]bool)
	appendNames := func(raw, role string) {
		for _, name := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '，' || r == '/' }) {
			name = truncate(cleanText(name), 128)
			if name == "" || seen[role+name] {
				continue
			}
			seen[role+name] = true
			credits = append(credits, spider.Credit{Name: name, Role: role})
		}
	}
	appendNames(director, "导演")
	appendNames(actor, "演员")
	return credits
}

func (p *vodPlugin) huashuDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	nodeID, newsID, err := huashuMediaID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	detail, err := p.huashuDetailData(ctx, state, definition, nodeID, newsID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	title := truncate(cleanText(detail.Title), 512)
	if title == "" {
		return spider.MediaDetail{}, business("PARSE_ERROR", "上游返回了空媒体信息", false, nil)
	}
	item := spider.MediaItem{
		ExternalID: definition.ID + ":" + nodeID + "@" + newsID,
		Title:      title,
		Subtitle:   truncate(cleanText(detail.EpisodeDesc), 256),
		Kind:       huashuKind(nodeID),
		CoverURL:   imageURL(detail.HPic),
		Summary:    truncate(cleanText(detail.NewsAbstract), 16384),
	}
	if year, err := strconv.Atoi(strings.TrimSpace(detail.PubTime[:min(4, len(detail.PubTime))])); err == nil && year >= 1900 && year <= 2100 {
		item.Year = &year
	}
	if area := cleanText(detail.CountryTag); area != "" {
		item.Area = []string{truncate(area, 64)}
	}
	return spider.MediaDetail{
		Media:         item,
		Description:   truncate(firstNonEmpty(cleanText(detail.NewsAbstract), cleanText(detail.EpisodeDesc)), 16384),
		Credits:       huashuCredits(detail.Director, detail.Actor),
		EpisodeGroups: huashuGroups(definition, nodeID, newsID, detail),
	}, nil
}

func (p *vodPlugin) huashuPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	nodeID, newsID, err := huashuMediaID(definition, mediaExternalID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	detail, err := p.huashuDetailData(ctx, state, definition, nodeID, newsID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	groups := huashuGroups(definition, nodeID, newsID, detail)
	if len(groups) == 0 {
		return spider.EpisodeGroup{}, business("FILE_NOT_PLAYABLE", "该媒体没有可播放的剧集", false, nil)
	}
	if groupExternalID == "" || groups[0].ExternalID == groupExternalID {
		return groups[0], nil
	}
	return spider.EpisodeGroup{}, business("NOT_FOUND", "线路不存在", false, nil)
}

func huashuQuoteJSON(value string) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return `""`
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func (p *vodPlugin) huashuResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
	if ref.Kind != "spider_play_id" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "不支持的资源类型", false, nil)
	}
	rawID := firstNonEmpty(ref.ExternalID, ref.ID)
	prefix := definition.ID + ":"
	if !strings.HasPrefix(rawID, prefix) {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "资源不属于当前源", false, nil)
	}
	body := strings.TrimPrefix(rawID, prefix)
	lastColon := strings.LastIndex(body, ":")
	if lastColon <= 0 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	mediaPart := body[:lastColon]
	index, err := strconv.Atoi(body[lastColon+1:])
	if err != nil || index < 0 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	nodeID, newsID, err := huashuMediaID(definition, definition.ID+":"+mediaPart)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	detail, err := p.huashuDetailData(ctx, state, definition, nodeID, newsID)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	vods := huashuPlayableVods(detail)
	if index >= len(vods) {
		return spider.ResolveResult{}, business("NOT_FOUND", "剧集不存在", false, nil)
	}
	files := vods[index].FileList
	ordered := make([]string, 0, len(files))
	if len(files) > 1 {
		ordered = append(ordered, strings.TrimSpace(files[1].PlayURL))
	}
	if len(files) > 0 {
		ordered = append(ordered, strings.TrimSpace(files[0].PlayURL))
	}
	for _, raw := range ordered {
		if raw == "" {
			continue
		}
		playPath := strings.ReplaceAll(raw, ".mp4", "/playlist.m3u8")
		payloadBody := `{"playUrl":` + huashuQuoteJSON(playPath) + `,"platform":"web"}`
		data, err := p.huashuRequest(ctx, state, definition, huashuPlayURL, nil, "POST", []byte(payloadBody))
		if err != nil {
			continue
		}
		var playData struct {
			PlayURL string `json:"playUrl"`
		}
		if err := json.Unmarshal(data, &playData); err != nil {
			continue
		}
		streamURL := strings.TrimSpace(playData.PlayURL)
		if streamURL == "" {
			continue
		}
		protocolName, container, mimeType, ok := directMediaType(streamURL)
		if !ok {
			continue
		}
		return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
			ID:       truncate(firstNonEmpty(ref.ID, "huasheng-candidate"), 256),
			Protocol: protocolName,
			Delivery: "direct",
			URL:      streamURL,
			Headers: map[string]string{
				"User-Agent": huashuUAEdge,
				"Origin":     huashuOrigin,
				"Referer":    huashuOrigin,
			},
			MIMEType:  mimeType,
			Container: container,
		}}), nil
	}
	return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该剧集没有可播放的视频直链", false, nil)
}
