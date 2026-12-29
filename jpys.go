package main

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	jpysBaseURL       = "https://www.ghw9zwp5.com"
	jpysUserAgent     = "Mozilla/5.0 (X11; Linux aarch64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36"
	jpysHomeSign      = "key=cb808529bae6b6be45ecfab29a4889bc&t="
	jpysKeyParam      = "&key=cb808529bae6b6be45ecfab29a4889bc&t="
	jpysHomePath      = "/api/mw-movie/anonymous/home/hotSearch"
	jpysListPath      = "/api/mw-movie/anonymous/video/list"
	jpysSearchPath    = "/api/mw-movie/anonymous/video/searchByWord"
	jpysDetailPath    = "/api/mw-movie/anonymous/video/detail"
	jpysPlayPath      = "/api/mw-movie/anonymous/v2/video/episode/url"
	jpysDefaultLineID = "default"
)

type jpysVideo struct {
	ID       flexNumber `json:"vodId"`
	Name     string     `json:"vodName"`
	Pic      string     `json:"vodPic"`
	Remarks  string     `json:"vodRemarks"`
	Version  string     `json:"vodVersion"`
	Class    string     `json:"vodClass"`
	Area     string     `json:"vodArea"`
	Blurb    string     `json:"vodBlurb"`
	TypeID1  flexNumber `json:"typeId1"`
	TypeName string     `json:"typeName"`
}

type jpysEpisode struct {
	Nid  flexString `json:"nid"`
	Name string     `json:"name"`
	Sort flexNumber `json:"sort"`
}

type jpysDetailData struct {
	jpysVideo
	Year        flexString    `json:"vodYear"`
	Actor       string        `json:"vodActor"`
	Director    string        `json:"vodDirector"`
	Content     string        `json:"vodContent"`
	EpisodeList []jpysEpisode `json:"episodeList"`
}

func jpysSign(text string) string {
	md5Sum := md5.Sum([]byte(text))
	md5Hex := hex.EncodeToString(md5Sum[:])
	sha1Sum := sha1.Sum([]byte(md5Hex))
	return hex.EncodeToString(sha1Sum[:])
}

func newUUID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		now := time.Now().UnixNano()
		for index := range raw {
			raw[index] = byte(now >> (index * 3))
		}
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16])
}

func (p *vodPlugin) jpysDevice() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.jpysDeviceID == "" {
		p.jpysDeviceID = newUUID()
	}
	return p.jpysDeviceID
}

func (p *vodPlugin) jpysRequest(ctx context.Context, state sourceState, definition sourceDefinition, path string, query url.Values, signPrefix string) (json.RawMessage, error) {
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	headers := map[string]string{
		"Accept":     "application/json, text/plain, */*",
		"User-Agent": firstNonEmpty(state.userAgent, jpysUserAgent),
		"deviceid":   p.jpysDevice(),
		"T":          timestamp,
		"sign":       jpysSign(signPrefix + timestamp),
	}
	target := strings.TrimRight(definition.BaseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	body, err := httpGet(ctx, target, headers, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	var response struct {
		Code flexNumber      `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(trimJSONPrefix(body), &response); err != nil {
		return nil, business("PARSE_ERROR", definition.Name+" 返回的 JSON 无法解析", false, err)
	}
	if response.Code != 200 {
		return nil, business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(response.Msg), definition.Name+" 拒绝了请求"), false, nil)
	}
	return response.Data, nil
}

func jpysKind(typeID int64, class string) spider.MediaKind {
	switch typeID {
	case 1:
		return spider.MediaKindMovie
	case 2:
		return spider.MediaKindSeries
	case 3:
		return spider.MediaKindVariety
	case 4:
		return spider.MediaKindAnime
	default:
		return maccmsKind(class)
	}
}

func jpysItem(definition sourceDefinition, video jpysVideo) spider.MediaItem {
	id := int64(video.ID)
	title := truncate(cleanText(video.Name), 512)
	if id <= 0 || title == "" {
		return spider.MediaItem{}
	}
	subtitle := cleanText(video.Remarks)
	if version := cleanText(video.Version); version != "" && version != subtitle {
		subtitle = firstNonEmpty(subtitle+" · "+version, subtitle, version)
	}
	return spider.MediaItem{
		ExternalID: definition.ID + ":" + strconv.FormatInt(id, 10),
		Title:      title,
		Subtitle:   truncate(subtitle, 256),
		Kind:       jpysKind(int64(video.TypeID1), firstNonEmpty(video.TypeName, video.Class)),
		CoverURL:   maccmsImage(definition, video.Pic),
		Summary:    truncate(cleanText(video.Blurb), 16384),
		Genres:     cleanGenres(video.Class),
	}
}

func jpysItems(definition sourceDefinition, videos []jpysVideo) []spider.MediaItem {
	items := make([]spider.MediaItem, 0, len(videos))
	seen := make(map[string]bool, len(videos))
	for _, video := range videos {
		item := jpysItem(definition, video)
		if item.ExternalID == "" || seen[item.ExternalID] {
			continue
		}
		seen[item.ExternalID] = true
		items = append(items, item)
	}
	return items
}

func (p *vodPlugin) jpysHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	data, err := p.jpysRequest(ctx, state, definition, jpysHomePath, nil, jpysHomeSign)
	if err != nil {
		return spider.HomeResult{}, err
	}
	var videos []jpysVideo
	if err := json.Unmarshal(data, &videos); err != nil {
		return spider.HomeResult{}, business("PARSE_ERROR", definition.Name+" 首页数据无法解析", false, err)
	}
	sections := make([]spider.HomeSection, 0, 2)
	if items := jpysItems(definition, videos); len(items) > 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-hot", definition.Name+" · 热门", spider.HomeSectionTypeMediaList, items))
	}
	sections = append(sections, spider.NewCategorySection(definition.ID+"-categories", definition.Name+" · 分类", definition.spiderCategories()))
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) jpysCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	pageText := strconv.Itoa(page)
	query := url.Values{
		"type1":   {categoryID},
		"pageNum": {pageText},
		"area":    {""},
		"year":    {""},
	}
	signPrefix := "area=&pageNum=" + pageText + "&type1=" + categoryID + "&year=" + jpysKeyParam
	data, err := p.jpysRequest(ctx, state, definition, jpysListPath, query, signPrefix)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	var payload struct {
		List       []jpysVideo `json:"list"`
		TotalCount flexNumber  `json:"totalCount"`
		TotalPage  flexNumber  `json:"totalPage"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", definition.Name+" 列表数据无法解析", false, err)
	}
	hasMore := int64(payload.TotalPage) > int64(page)
	return finishPage(jpysItems(definition, payload.List), int64(payload.TotalCount), page, hasMore), nil
}

func (p *vodPlugin) jpysSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, _ int) (spider.PageResult[spider.MediaItem], error) {
	query := url.Values{
		"keyword":  {keyword},
		"pageNum":  {"1"},
		"pageSize": {"8"},
	}
	signPrefix := "keyword=" + keyword + "&pageNum=1&pageSize=8" + jpysKeyParam
	data, err := p.jpysRequest(ctx, state, definition, jpysSearchPath, query, signPrefix)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	var payload struct {
		Result struct {
			List []jpysVideo `json:"list"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", definition.Name+" 搜索数据无法解析", false, err)
	}
	items := jpysItems(definition, payload.Result.List)
	return finishPage(items, int64(len(items)), 1, false), nil
}

func jpysMediaID(definition sourceDefinition, externalID string) (int64, error) {
	prefix := definition.ID + ":"
	if !strings.HasPrefix(externalID, prefix) {
		return 0, business("INVALID_ARGUMENT", "media does not belong to this source", false, nil)
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(externalID, prefix), 10, 64)
	if err != nil || id <= 0 {
		return 0, business("INVALID_ARGUMENT", "invalid media id", false, nil)
	}
	return id, nil
}

func (p *vodPlugin) jpysDetailData(ctx context.Context, state sourceState, definition sourceDefinition, id int64) (jpysDetailData, error) {
	query := url.Values{"id": {strconv.FormatInt(id, 10)}}
	signPrefix := "id=" + strconv.FormatInt(id, 10) + jpysKeyParam
	data, err := p.jpysRequest(ctx, state, definition, jpysDetailPath, query, signPrefix)
	if err != nil {
		return jpysDetailData{}, err
	}
	var detail jpysDetailData
	if err := json.Unmarshal(data, &detail); err != nil {
		return jpysDetailData{}, business("PARSE_ERROR", definition.Name+" 详情数据无法解析", false, err)
	}
	if int64(detail.ID) <= 0 || cleanText(detail.Name) == "" {
		return jpysDetailData{}, business("NOT_FOUND", "上游没有该媒体", false, nil)
	}
	return detail, nil
}

func jpysGroups(definition sourceDefinition, mediaID int64, episodes []jpysEpisode) []spider.EpisodeGroup {
	entries := make([]spider.Episode, 0, len(episodes))
	seen := make(map[string]bool, len(episodes))
	for index, episode := range episodes {
		nid := strings.TrimSpace(string(episode.Nid))
		if nid == "" || nid == "0" || seen[nid] {
			continue
		}
		seen[nid] = true
		name := firstNonEmpty(cleanText(episode.Name), fmt.Sprintf("第%d集", index+1))
		shortID := fmt.Sprintf("%s:%d:%s", definition.ID, mediaID, nid)
		entries = append(entries, spider.Episode{
			ExternalID: truncate(shortID, 256),
			Index:      index + 1,
			Name:       truncate(name, 512),
			Resource: spider.ResourceRef{
				ID:         truncate(fmt.Sprintf("jpys-%s-%d-%s", definition.ID, mediaID, nid), 256),
				Kind:       "spider_play_id",
				ExternalID: truncate(shortID, 256),
			},
		})
	}
	if len(entries) == 0 {
		return []spider.EpisodeGroup{}
	}
	return []spider.EpisodeGroup{{
		ExternalID: truncate(fmt.Sprintf("%s:%d:%s", definition.ID, mediaID, jpysDefaultLineID), 256),
		Name:       "默认线路",
		Episodes:   entries,
	}}
}

func jpysCredits(director, actor string) []spider.Credit {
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

func (p *vodPlugin) jpysDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	id, err := jpysMediaID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	detail, err := p.jpysDetailData(ctx, state, definition, id)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	item := jpysItem(definition, detail.jpysVideo)
	if item.ExternalID == "" {
		return spider.MediaDetail{}, business("PARSE_ERROR", "上游返回了空媒体信息", false, nil)
	}
	item.Kind = jpysKind(int64(detail.TypeID1), firstNonEmpty(detail.TypeName, detail.Class))
	if year, err := strconv.Atoi(strings.TrimSpace(string(detail.Year))); err == nil && year >= 1900 && year <= 2100 {
		item.Year = &year
	}
	if area := cleanText(detail.Area); area != "" {
		item.Area = []string{truncate(area, 64)}
	}
	description := firstNonEmpty(cleanText(detail.Content), cleanText(detail.Blurb))
	return spider.MediaDetail{
		Media:         item,
		Description:   truncate(description, 16384),
		Credits:       jpysCredits(detail.Director, detail.Actor),
		Genres:        item.Genres,
		EpisodeGroups: jpysGroups(definition, id, detail.EpisodeList),
	}, nil
}

func (p *vodPlugin) jpysPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	id, err := jpysMediaID(definition, mediaExternalID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	detail, err := p.jpysDetailData(ctx, state, definition, id)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	groups := jpysGroups(definition, id, detail.EpisodeList)
	if len(groups) == 0 {
		return spider.EpisodeGroup{}, business("FILE_NOT_PLAYABLE", "该媒体没有可播放的剧集", false, nil)
	}
	if groupExternalID == "" {
		return groups[0], nil
	}
	for _, group := range groups {
		if group.ExternalID == groupExternalID {
			return group, nil
		}
	}
	return spider.EpisodeGroup{}, business("NOT_FOUND", "线路不存在", false, nil)
}

func (p *vodPlugin) jpysResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
	if ref.Kind != "spider_play_id" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "不支持的资源类型", false, nil)
	}
	rawID := firstNonEmpty(ref.ExternalID, ref.ID)
	prefix := definition.ID + ":"
	if !strings.HasPrefix(rawID, prefix) {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "资源不属于当前源", false, nil)
	}
	parts := strings.Split(strings.TrimPrefix(rawID, prefix), ":")
	if len(parts) != 2 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	mediaID, err := strconv.ParseInt(parts[0], 10, 64)
	nid := strings.TrimSpace(parts[1])
	if err != nil || mediaID <= 0 || nid == "" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	mediaText := strconv.FormatInt(mediaID, 10)
	query := url.Values{
		"clientType": {"3"},
		"id":         {mediaText},
		"nid":        {nid},
	}
	signPrefix := "clientType=3&id=" + mediaText + "&nid=" + nid + jpysKeyParam
	data, err := p.jpysRequest(ctx, state, definition, jpysPlayPath, query, signPrefix)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	var payload struct {
		List []struct {
			URL            string `json:"url"`
			ResolutionName string `json:"resolutionName"`
		} `json:"list"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return spider.ResolveResult{}, business("PARSE_ERROR", definition.Name+" 播放数据无法解析", false, err)
	}
	origin := strings.TrimRight(definition.BaseURL, "/")
	headers := map[string]string{
		"User-Agent": firstNonEmpty(state.userAgent, jpysUserAgent),
		"Origin":     origin,
		"Referer":    origin,
	}
	candidates := make([]spider.VODMediaCandidate, 0, len(payload.List))
	seen := make(map[string]bool, len(payload.List))
	for _, entry := range payload.List {
		streamURL := strings.TrimSpace(entry.URL)
		if streamURL == "" || seen[streamURL] {
			continue
		}
		protocolName, container, mimeType, ok := directMediaType(streamURL)
		if !ok {
			continue
		}
		seen[streamURL] = true
		candidates = append(candidates, spider.VODMediaCandidate{
			ID:        truncate(fmt.Sprintf("%s-%d", firstNonEmpty(ref.ID, "candidate"), len(candidates)+1), 256),
			Protocol:  protocolName,
			Delivery:  "direct",
			URL:       streamURL,
			Headers:   headers,
			MIMEType:  mimeType,
			Container: container,
		})
	}
	if len(candidates) == 0 {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该剧集没有可播放的视频直链", false, nil)
	}
	return spider.NewCandidatesResult(candidates), nil
}
