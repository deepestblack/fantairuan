package main

import (
	"context"
	"crypto/md5"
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
	reboUserAgent  = "okhttp/3.12.11"
	reboSignSalt   = "7gp0bnd2sr85ydii2j32pcypscoc4w6c7g5spl"
	reboTopPath    = "/v3/type/top_type"
	reboTjPath     = "/v3/type/tj_vod"
	reboListPath   = "/v3/home/type_search"
	reboDetailPath = "/v3/home/vod_details"
	reboSearchPath = "/v3/home/search"
	reboPageSize   = 20
)

type reboVideo struct {
	ID       flexNumber `json:"vod_id"`
	Name     string     `json:"vod_name"`
	Pic      string     `json:"vod_pic"`
	PicThumb string     `json:"vod_pic_thumb"`
	Remarks  string     `json:"vod_remarks"`
	TypeID   flexNumber `json:"type_id"`
	TypeName string     `json:"type_name"`
	Class    string     `json:"vod_class"`
	Area     string     `json:"vod_area"`
	Year     flexString `json:"vod_year"`
	Actor    string     `json:"vod_actor"`
	Director string     `json:"vod_director"`
	Content  string     `json:"vod_content"`
}

type reboDetailData struct {
	reboVideo
	PlayList []reboPlayLine `json:"vod_play_list"`
}

type reboPlayLine struct {
	SID   flexNumber `json:"sid"`
	Title string     `json:"title"`
	Name  string     `json:"name"`
	URLs  []reboURL  `json:"urls"`
}

type reboURL struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func reboSign(timestamp string) string {
	sum := md5.Sum([]byte(reboSignSalt + timestamp))
	return hex.EncodeToString(sum[:])
}

func (p *vodPlugin) reboRequest(ctx context.Context, state sourceState, definition sourceDefinition, path string, params map[string]string) (json.RawMessage, error) {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	form := url.Values{}
	form.Set("sign", reboSign(timestamp))
	form.Set("timestamp", timestamp)
	for key, value := range params {
		form.Set(key, value)
	}
	headers := map[string]string{
		"Accept":       "application/json, text/plain, */*",
		"Content-Type": "application/x-www-form-urlencoded",
		"User-Agent":   firstNonEmpty(state.userAgent, reboUserAgent),
	}
	body, err := httpPost(ctx, strings.TrimRight(definition.BaseURL, "/")+path, headers, []byte(form.Encode()), state.timeoutMs)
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
	if response.Code != 1 {
		message := firstNonEmpty(cleanText(response.Msg), definition.Name+" 拒绝了请求")
		if strings.Contains(message, "不存在") {
			return nil, business("NOT_FOUND", message, false, nil)
		}
		return nil, business("PROVIDER_UNAVAILABLE", message, false, nil)
	}
	return response.Data, nil
}

func reboKind(typeID int64, typeName string) spider.MediaKind {
	switch typeID {
	case 1:
		return spider.MediaKindMovie
	case 11:
		return spider.MediaKindAnime
	case 13:
		return spider.MediaKindVariety
	case 2, 4, 5, 7, 8, 9, 10:
		return spider.MediaKindSeries
	default:
		return maccmsKind(typeName)
	}
}

func reboItem(definition sourceDefinition, video reboVideo) spider.MediaItem {
	id := int64(video.ID)
	title := truncate(cleanText(video.Name), 512)
	if id <= 0 || title == "" {
		return spider.MediaItem{}
	}
	return spider.MediaItem{
		ExternalID: definition.ID + ":" + strconv.FormatInt(id, 10),
		Title:      title,
		Subtitle:   truncate(cleanText(video.Remarks), 256),
		Kind:       reboKind(int64(video.TypeID), firstNonEmpty(video.TypeName, video.Class)),
		CoverURL:   maccmsImage(definition, firstNonEmpty(video.Pic, video.PicThumb)),
		Genres:     cleanGenres(video.Class),
	}
}

func reboItems(definition sourceDefinition, videos []reboVideo) []spider.MediaItem {
	items := make([]spider.MediaItem, 0, len(videos))
	seen := make(map[string]bool, len(videos))
	for _, video := range videos {
		item := reboItem(definition, video)
		if item.ExternalID == "" || seen[item.ExternalID] {
			continue
		}
		seen[item.ExternalID] = true
		items = append(items, item)
	}
	return items
}

func (p *vodPlugin) reboHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	data, err := p.reboRequest(ctx, state, definition, reboTjPath, nil)
	if err != nil {
		return spider.HomeResult{}, err
	}
	var payload struct {
		TypeVod []struct {
			TypeID   flexNumber  `json:"type_id"`
			TypeName string      `json:"type_name"`
			Vod      []reboVideo `json:"vod"`
		} `json:"type_vod"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return spider.HomeResult{}, business("PARSE_ERROR", definition.Name+" 首页数据无法解析", false, err)
	}
	sections := make([]spider.HomeSection, 0, len(payload.TypeVod))
	for index, group := range payload.TypeVod {
		if int64(group.TypeID) < 0 {
			continue
		}
		items := reboItems(definition, group.Vod)
		if len(items) == 0 {
			continue
		}
		name := firstNonEmpty(cleanText(group.TypeName), "推荐")
		sections = append(sections, spider.NewMediaSection(
			fmt.Sprintf("%s-home-%d", definition.ID, index),
			definition.Name+" · "+name,
			spider.HomeSectionTypeMediaList,
			items,
		))
	}
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) reboCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	data, err := p.reboRequest(ctx, state, definition, reboListPath, map[string]string{
		"page":    strconv.Itoa(page),
		"limit":   strconv.Itoa(reboPageSize),
		"type_id": categoryID,
	})
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	var payload struct {
		List []reboVideo `json:"list"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", definition.Name+" 列表数据无法解析", false, err)
	}
	items := reboItems(definition, payload.List)
	return finishPage(items, -1, page, len(payload.List) >= reboPageSize), nil
}

func (p *vodPlugin) reboSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	data, err := p.reboRequest(ctx, state, definition, reboSearchPath, map[string]string{
		"keyword": keyword,
		"page":    strconv.Itoa(page),
		"limit":   strconv.Itoa(reboPageSize),
	})
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	var payload struct {
		List []reboVideo `json:"list"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", definition.Name+" 搜索数据无法解析", false, err)
	}
	items := reboItems(definition, payload.List)
	return finishPage(items, -1, page, len(payload.List) >= reboPageSize), nil
}

func reboMediaID(definition sourceDefinition, externalID string) (int64, error) {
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

func (p *vodPlugin) reboDetailData(ctx context.Context, state sourceState, definition sourceDefinition, id int64) (reboDetailData, error) {
	data, err := p.reboRequest(ctx, state, definition, reboDetailPath, map[string]string{
		"vod_id": strconv.FormatInt(id, 10),
	})
	if err != nil {
		return reboDetailData{}, err
	}
	var detail reboDetailData
	if err := json.Unmarshal(data, &detail); err != nil {
		return reboDetailData{}, business("PARSE_ERROR", definition.Name+" 详情数据无法解析", false, err)
	}
	if int64(detail.ID) <= 0 || cleanText(detail.Name) == "" {
		return reboDetailData{}, business("NOT_FOUND", "上游没有该媒体", false, nil)
	}
	return detail, nil
}

func reboGroups(definition sourceDefinition, mediaID int64, lines []reboPlayLine) []spider.EpisodeGroup {
	groups := make([]spider.EpisodeGroup, 0, len(lines))
	for _, line := range lines {
		sid := strconv.FormatInt(int64(line.SID), 10)
		if strings.TrimSpace(sid) == "" {
			continue
		}
		episodes := make([]spider.Episode, 0, len(line.URLs))
		for index, entry := range line.URLs {
			streamURL := strings.TrimSpace(entry.URL)
			if _, _, _, ok := directMediaType(streamURL); !ok {
				continue
			}
			name := firstNonEmpty(cleanText(entry.Name), fmt.Sprintf("第%d集", index+1))
			shortID := fmt.Sprintf("%s:%d:%s:%d", definition.ID, mediaID, sid, index)
			episodes = append(episodes, spider.Episode{
				ExternalID: truncate(shortID, 256),
				Index:      index + 1,
				Name:       truncate(name, 512),
				Resource: spider.ResourceRef{
					ID:         truncate(fmt.Sprintf("rebo-%d-%s-%d", mediaID, sid, index), 256),
					Kind:       "spider_play_id",
					ExternalID: truncate(shortID, 256),
				},
			})
		}
		if len(episodes) == 0 {
			continue
		}
		groups = append(groups, spider.EpisodeGroup{
			ExternalID: truncate(definition.ID+":"+strconv.FormatInt(mediaID, 10)+":"+sid, 256),
			Name:       truncate(firstNonEmpty(cleanText(line.Title), cleanText(line.Name), "线路"+sid), 128),
			Episodes:   episodes,
		})
	}
	return groups
}

func (p *vodPlugin) reboDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	id, err := reboMediaID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	detail, err := p.reboDetailData(ctx, state, definition, id)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	item := reboItem(definition, detail.reboVideo)
	if item.ExternalID == "" {
		return spider.MediaDetail{}, business("PARSE_ERROR", "上游返回了空媒体信息", false, nil)
	}
	item.Kind = reboKind(int64(detail.TypeID), firstNonEmpty(detail.TypeName, detail.Class))
	if year, err := strconv.Atoi(strings.TrimSpace(string(detail.Year))); err == nil && year >= 1900 && year <= 2100 {
		item.Year = &year
	}
	if area := cleanText(detail.Area); area != "" {
		item.Area = []string{truncate(area, 64)}
	}
	description := cleanText(detail.Content)
	return spider.MediaDetail{
		Media:         item,
		Description:   truncate(description, 16384),
		Credits:       jpysCredits(detail.Director, detail.Actor),
		Genres:        item.Genres,
		EpisodeGroups: reboGroups(definition, id, detail.PlayList),
	}, nil
}

func (p *vodPlugin) reboPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	id, err := reboMediaID(definition, mediaExternalID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	detail, err := p.reboDetailData(ctx, state, definition, id)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	groups := reboGroups(definition, id, detail.PlayList)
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

func (p *vodPlugin) reboResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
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
	mediaID, err := strconv.ParseInt(parts[0], 10, 64)
	sid := strings.TrimSpace(parts[1])
	index, indexErr := strconv.Atoi(parts[2])
	if err != nil || mediaID <= 0 || sid == "" || indexErr != nil || index < 0 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	detail, err := p.reboDetailData(ctx, state, definition, mediaID)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	for _, line := range detail.PlayList {
		if strconv.FormatInt(int64(line.SID), 10) != sid || index >= len(line.URLs) {
			continue
		}
		streamURL := strings.TrimSpace(line.URLs[index].URL)
		protocolName, container, mimeType, ok := directMediaType(streamURL)
		if !ok {
			return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该剧集没有可播放的视频直链", false, nil)
		}
		return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
			ID:       truncate(firstNonEmpty(ref.ID, "rebo-candidate"), 256),
			Protocol: protocolName,
			Delivery: "direct",
			URL:      streamURL,
			Headers: map[string]string{
				"User-Agent": firstNonEmpty(state.userAgent, reboUserAgent),
				"Referer":    definition.BaseURL,
			},
			MIMEType:  mimeType,
			Container: container,
		}}), nil
	}
	return spider.ResolveResult{}, business("NOT_FOUND", "剧集不存在", false, nil)
}
