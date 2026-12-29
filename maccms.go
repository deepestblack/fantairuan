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

type maccmsVideo struct {
	ID       flexNumber `json:"vod_id"`
	Name     string     `json:"vod_name"`
	TypeID   flexNumber `json:"type_id"`
	TypeName string     `json:"type_name"`
	Remarks  string     `json:"vod_remarks"`
	Pic      string     `json:"vod_pic"`
	Year     flexNumber `json:"vod_year"`
	Area     string     `json:"vod_area"`
	Class    string     `json:"vod_class"`
	Actor    string     `json:"vod_actor"`
	Director string     `json:"vod_director"`
	Content  string     `json:"vod_content"`
	PlayFrom string     `json:"vod_play_from"`
	PlayURL  string     `json:"vod_play_url"`
}

type maccmsResponse struct {
	Code      flexNumber `json:"code"`
	Msg       string     `json:"msg"`
	Total     flexNumber `json:"total"`
	PageCount flexNumber `json:"pagecount"`
	Class     []struct {
		TypeID   flexNumber `json:"type_id"`
		TypeName string     `json:"type_name"`
	} `json:"class"`
	List []maccmsVideo `json:"list"`
}

func maccmsURL(base string, values url.Values) (string, error) {
	parsed, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	for key, entries := range values {
		for _, value := range entries {
			query.Set(key, value)
		}
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func (p *vodPlugin) maccmsRequest(ctx context.Context, state sourceState, definition sourceDefinition, values url.Values) (maccmsResponse, error) {
	target, err := maccmsURL(definition.BaseURL, values)
	if err != nil {
		return maccmsResponse{}, business("INVALID_ARGUMENT", "invalid maccms base URL", false, err)
	}
	headers := map[string]string{
		"Accept":     "application/json, text/plain, */*",
		"User-Agent": browserUA(state),
	}
	if state.cookie != "" {
		headers["Cookie"] = state.cookie
	}
	body, err := httpGet(ctx, target, headers, state.timeoutMs)
	if err != nil {
		return maccmsResponse{}, err
	}
	var response maccmsResponse
	if err := json.Unmarshal(trimJSONPrefix(body), &response); err != nil {
		return maccmsResponse{}, business("PARSE_ERROR", definition.Name+" 返回的 JSON 无法解析", false, err)
	}
	if response.Code != 1 {
		return maccmsResponse{}, business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(response.Msg), definition.Name+" 拒绝了请求"), false, nil)
	}
	return response, nil
}

func (p *vodPlugin) maccmsCategories(ctx context.Context, state sourceState, definition sourceDefinition) ([]spider.Category, error) {
	response, err := p.maccmsRequest(ctx, state, definition, url.Values{"ac": {"list"}})
	if err != nil {
		return nil, err
	}
	categories := make([]spider.Category, 0, len(response.Class))
	for _, entry := range response.Class {
		id := strconv.FormatInt(int64(entry.TypeID), 10)
		name := truncate(cleanText(entry.TypeName), 128)
		if id == "0" || name == "" {
			continue
		}
		categories = append(categories, spider.Category{
			ExternalID: definition.ID + ":" + id,
			Name:       name,
			Order:      len(categories) + 1,
		})
	}
	return categories, nil
}

func (p *vodPlugin) maccmsHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	latest, err := p.maccmsRequest(ctx, state, definition, url.Values{"ac": {"detail"}, "pg": {"1"}})
	if err != nil {
		return spider.HomeResult{}, err
	}
	sections := make([]spider.HomeSection, 0, 2)
	if items := maccmsItems(definition, latest.List); len(items) > 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-latest", definition.Name+" · 最新", spider.HomeSectionTypeMediaList, items))
	}
	categories, err := p.maccmsCategories(ctx, state, definition)
	if err == nil && len(categories) > 0 {
		sections = append(sections, spider.NewCategorySection(definition.ID+"-categories", definition.Name+" · 分类", categories))
	}
	if len(sections) == 0 {
		return spider.HomeResult{Sections: []spider.HomeSection{}}, nil
	}
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) maccmsCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	response, err := p.maccmsRequest(ctx, state, definition, url.Values{
		"ac": {"detail"},
		"t":  {categoryID},
		"pg": {strconv.Itoa(page)},
	})
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	hasMore := int64(response.PageCount) > int64(page)
	return finishPage(maccmsItems(definition, response.List), int64(response.Total), page, hasMore), nil
}

func (p *vodPlugin) maccmsSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	response, err := p.maccmsRequest(ctx, state, definition, url.Values{
		"ac": {"detail"},
		"wd": {keyword},
		"pg": {strconv.Itoa(page)},
	})
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	hasMore := int64(response.PageCount) > int64(page)
	return finishPage(maccmsItems(definition, response.List), int64(response.Total), page, hasMore), nil
}

func maccmsItems(definition sourceDefinition, videos []maccmsVideo) []spider.MediaItem {
	items := make([]spider.MediaItem, 0, len(videos))
	for _, video := range videos {
		if item := maccmsItem(definition, video); item.ExternalID != "" {
			items = append(items, item)
		}
	}
	return items
}

func maccmsItem(definition sourceDefinition, video maccmsVideo) spider.MediaItem {
	id := int64(video.ID)
	title := truncate(cleanText(video.Name), 512)
	if id <= 0 || title == "" {
		return spider.MediaItem{}
	}
	subtitle := firstNonEmpty(cleanText(video.TypeName), definition.Name)
	if remarks := cleanText(video.Remarks); remarks != "" {
		subtitle += " · " + remarks
	}
	item := spider.MediaItem{
		ExternalID: definition.ID + ":" + strconv.FormatInt(id, 10),
		Title:      title,
		Subtitle:   truncate(subtitle, 256),
		Kind:       maccmsKind(video.TypeName),
		CoverURL:   maccmsImage(definition, video.Pic),
		Summary:    truncate(cleanText(video.Content), 16384),
		Genres:     cleanGenres(video.TypeName, video.Class),
	}
	if year := int64(video.Year); year >= 1900 && year <= 2100 {
		value := int(year)
		item.Year = &value
	}
	if area := cleanText(video.Area); area != "" {
		item.Area = []string{truncate(area, 64)}
	}
	return item
}

func maccmsImage(definition sourceDefinition, raw string) string {
	if resolved := imageURL(raw); resolved != "" {
		return resolved
	}
	return imageURL(absoluteURL(definition.BaseURL, raw))
}

func maccmsKind(typeName string) spider.MediaKind {
	switch {
	case strings.Contains(typeName, "动漫"), strings.Contains(typeName, "动画"):
		return spider.MediaKindAnime
	case strings.Contains(typeName, "综艺"):
		return spider.MediaKindVariety
	case strings.Contains(typeName, "纪录"), strings.Contains(typeName, "记录"):
		return spider.MediaKindDocumentary
	case strings.Contains(typeName, "剧"):
		return spider.MediaKindSeries
	case strings.Contains(typeName, "片"), strings.Contains(typeName, "电影"):
		return spider.MediaKindMovie
	default:
		return spider.MediaKindOther
	}
}

func cleanGenres(values ...string) []string {
	result := make([]string, 0, 4)
	seen := make(map[string]bool)
	for _, value := range values {
		for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '/' || r == '，' }) {
			part = truncate(cleanText(part), 64)
			if part == "" || seen[part] {
				continue
			}
			seen[part] = true
			result = append(result, part)
		}
	}
	return result
}

func maccmsExternalID(definition sourceDefinition, raw string) (int64, error) {
	prefix := definition.ID + ":"
	if !strings.HasPrefix(raw, prefix) {
		return 0, business("INVALID_ARGUMENT", "media does not belong to this source", false, nil)
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(raw, prefix), 10, 64)
	if err != nil || id <= 0 {
		return 0, business("INVALID_ARGUMENT", "invalid media id", false, nil)
	}
	return id, nil
}

func (p *vodPlugin) maccmsVideoByID(ctx context.Context, state sourceState, definition sourceDefinition, id int64) (maccmsVideo, error) {
	response, err := p.maccmsRequest(ctx, state, definition, url.Values{
		"ac":  {"detail"},
		"ids": {strconv.FormatInt(id, 10)},
	})
	if err != nil {
		return maccmsVideo{}, err
	}
	if len(response.List) == 0 {
		return maccmsVideo{}, business("NOT_FOUND", "上游没有该媒体", false, nil)
	}
	return response.List[0], nil
}

func (p *vodPlugin) maccmsDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	id, err := maccmsExternalID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	video, err := p.maccmsVideoByID(ctx, state, definition, id)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	item := maccmsItem(definition, video)
	if item.ExternalID == "" {
		return spider.MediaDetail{}, business("PARSE_ERROR", "上游返回了空媒体信息", false, nil)
	}
	return spider.MediaDetail{
		Media:         item,
		Description:   truncate(cleanText(video.Content), 16384),
		Genres:        item.Genres,
		EpisodeGroups: maccmsGroups(definition, video),
	}, nil
}

func maccmsGroups(definition sourceDefinition, video maccmsVideo) []spider.EpisodeGroup {
	id := int64(video.ID)
	if id <= 0 || strings.TrimSpace(video.PlayURL) == "" {
		return []spider.EpisodeGroup{}
	}
	lines := strings.Split(video.PlayURL, "$$$")
	names := strings.Split(video.PlayFrom, "$$$")
	groups := make([]spider.EpisodeGroup, 0, len(lines))
	for lineIndex, line := range lines {
		entryIndex := 0
		episodes := make([]spider.Episode, 0, 16)
		for _, entry := range strings.Split(line, "#") {
			parts := strings.SplitN(strings.TrimSpace(entry), "$", 2)
			if len(parts) != 2 {
				continue
			}
			streamURL := strings.TrimSpace(parts[1])
			_, _, _, ok := directMediaType(streamURL)
			if !ok {
				continue
			}
			entryIndex++
			episodeName := firstNonEmpty(cleanText(parts[0]), fmt.Sprintf("第%d集", entryIndex))
			shortID := fmt.Sprintf("%s:%d:%d:%d", definition.ID, id, lineIndex, entryIndex)
			episodes = append(episodes, spider.Episode{
				ExternalID: truncate(shortID, 256),
				Index:      entryIndex,
				Name:       truncate(episodeName, 512),
				Resource: spider.ResourceRef{
					ID:         truncate(fmt.Sprintf("maccms-%s-%d-%d-%d", definition.ID, id, lineIndex, entryIndex), 256),
					Kind:       "spider_play_id",
					ExternalID: truncate(shortID, 256),
				},
			})
		}
		if len(episodes) == 0 {
			continue
		}
		lineName := fmt.Sprintf("线路%d", lineIndex+1)
		if lineIndex < len(names) {
			lineName = firstNonEmpty(cleanText(names[lineIndex]), lineName)
		}
		groups = append(groups, spider.EpisodeGroup{
			ExternalID: truncate(fmt.Sprintf("%s:%d:%d", definition.ID, id, lineIndex), 256),
			Name:       truncate(lineName, 128),
			Episodes:   episodes,
		})
	}
	return groups
}

func (p *vodPlugin) maccmsPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	id, err := maccmsExternalID(definition, mediaExternalID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	video, err := p.maccmsVideoByID(ctx, state, definition, id)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	groups := maccmsGroups(definition, video)
	if len(groups) == 0 {
		return spider.EpisodeGroup{}, business("FILE_NOT_PLAYABLE", "该媒体没有可播放的直链剧集", false, nil)
	}
	for _, group := range groups {
		if groupExternalID == "" || group.ExternalID == groupExternalID {
			return group, nil
		}
	}
	return spider.EpisodeGroup{}, business("NOT_FOUND", "线路不存在", false, nil)
}

func (p *vodPlugin) maccmsResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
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
	mediaID, errMedia := strconv.ParseInt(parts[0], 10, 64)
	lineIndex, errLine := strconv.Atoi(parts[1])
	entryIndex, errEntry := strconv.Atoi(parts[2])
	if errMedia != nil || errLine != nil || errEntry != nil || mediaID <= 0 || lineIndex < 0 || entryIndex <= 0 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	video, err := p.maccmsVideoByID(ctx, state, definition, mediaID)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	lines := strings.Split(video.PlayURL, "$$$")
	if lineIndex >= len(lines) {
		return spider.ResolveResult{}, business("NOT_FOUND", "线路不存在", false, nil)
	}
	streamURL := ""
	seen := 0
	for _, entry := range strings.Split(lines[lineIndex], "#") {
		parts := strings.SplitN(strings.TrimSpace(entry), "$", 2)
		if len(parts) != 2 {
			continue
		}
		candidate := strings.TrimSpace(parts[1])
		if _, _, _, ok := directMediaType(candidate); !ok {
			continue
		}
		seen++
		if seen == entryIndex {
			streamURL = candidate
			break
		}
	}
	protocolName, container, mimeType, ok := directMediaType(streamURL)
	if !ok {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "不是可直接播放的视频直链", false, nil)
	}
	parsed, err := url.Parse(definition.BaseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "invalid site URL", false, nil)
	}
	referer := parsed.Scheme + "://" + parsed.Host + "/"
	return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
		ID:        firstNonEmpty(ref.ID, "candidate-1"),
		Protocol:  protocolName,
		Delivery:  "direct",
		URL:       streamURL,
		Headers:   map[string]string{"Referer": referer, "User-Agent": browserUA(state)},
		MIMEType:  mimeType,
		Container: container,
	}}), nil
}
