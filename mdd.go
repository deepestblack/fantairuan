package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	mddAppBaseURL    = "https://mob.mddcloud.com.cn"
	mddWebBaseURL    = "https://activity.mddcloud.com.cn"
	mddMobileBaseURL = "https://m.mddcloud.com.cn"
	mddChannel       = "2250"
	mddVersion       = "5.6.01"
	mddRows          = 18
	mddMaxEpisodes   = 300
	mddAppUserAgent  = "Mdd/5.6.01 (Android+31+)"
	mddWebUserAgent  = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
)

var (
	mddAppPrivateKey = "e1be6b4cf4021b3d181170d1879a530a9e4130b69032144d5568abfd6cd6c1c2"
	mddWebPrivateKey = "8a4af424bd714be5b2baacbe3cf5bbbe0131effeb92e99356ef1662884558f28"
)

var (
	mddYearPattern = regexp.MustCompile(`(19\d{2}|20\d{2}|21\d{2})`)
	mddCST         = time.FixedZone("CST", 8*60*60)
)

// 详情接口返回毫秒时间戳，列表接口返回日期字符串，展示前统一成 YYYY-MM-DD。
func mddDateText(value string) string {
	value = cleanText(value)
	if !digitsOnly(value) {
		return value
	}
	millis, err := strconv.ParseInt(value, 10, 64)
	if err != nil || millis <= 0 {
		return value
	}
	if millis < 1e12 {
		millis *= 1000
	}
	return time.UnixMilli(millis).In(mddCST).Format("2006-01-02")
}

func mddCategoryName(definition sourceDefinition, vodType int64) string {
	for _, category := range definition.Categories {
		id, err := strconv.ParseInt(category.ID, 10, 64)
		if err == nil && id == vodType {
			return category.Name
		}
	}
	return ""
}

func mddClassification(definition sourceDefinition, vod mddVod) (spider.MediaKind, []string) {
	material := cleanText(string(vod.MaterialName))
	categoryName := mddCategoryName(definition, int64(vod.VodType))
	genres := cleanGenres(material)
	if len(genres) == 0 && categoryName != "" {
		genres = cleanGenres(categoryName)
	}
	kind := kindFromText(material)
	if kind == spider.MediaKindOther {
		kind = kindFromText(vod.Name)
	}
	if kind == spider.MediaKindOther {
		kind = kindFromText(categoryName)
	}
	return kind, genres
}

func mddQuote(value string) string {
	var builder strings.Builder
	builder.WriteByte('"')
	for _, char := range value {
		switch char {
		case '"', '\\':
			builder.WriteByte('\\')
			builder.WriteRune(char)
		case '\b':
			builder.WriteString(`\b`)
		case '\f':
			builder.WriteString(`\f`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		default:
			if char < 0x20 {
				fmt.Fprintf(&builder, `\u%04x`, char)
			} else {
				builder.WriteRune(char)
			}
		}
	}
	builder.WriteByte('"')
	return builder.String()
}

func mddWriteJSON(builder *strings.Builder, value any) {
	switch typed := value.(type) {
	case nil:
		builder.WriteString("null")
	case bool:
		builder.WriteString(strconv.FormatBool(typed))
	case string:
		builder.WriteString(mddQuote(typed))
	case json.Number:
		builder.WriteString(typed.String())
	case int:
		builder.WriteString(strconv.Itoa(typed))
	case int64:
		builder.WriteString(strconv.FormatInt(typed, 10))
	case float64:
		builder.WriteString(strconv.FormatFloat(typed, 'f', -1, 64))
	case []any:
		builder.WriteByte('[')
		for index, item := range typed {
			if index > 0 {
				builder.WriteByte(',')
			}
			mddWriteJSON(builder, item)
		}
		builder.WriteByte(']')
	case map[string]any:
		mddWriteObject(builder, typed)
	default:
		builder.WriteString("null")
	}
}

func mddWriteObject(builder *strings.Builder, object map[string]any) {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	builder.WriteByte('{')
	for index, key := range keys {
		if index > 0 {
			builder.WriteByte(',')
		}
		builder.WriteString(mddQuote(key))
		builder.WriteByte(':')
		mddWriteJSON(builder, object[key])
	}
	builder.WriteByte('}')
}

func mddWriteFormValue(builder *strings.Builder, value any) {
	switch typed := value.(type) {
	case nil:
		builder.WriteString("null")
	case bool:
		builder.WriteString(strconv.FormatBool(typed))
	case string:
		builder.WriteString(typed)
	case json.Number:
		builder.WriteString(typed.String())
	case int:
		builder.WriteString(strconv.Itoa(typed))
	case int64:
		builder.WriteString(strconv.FormatInt(typed, 10))
	case float64:
		builder.WriteString(strconv.FormatFloat(typed, 'f', -1, 64))
	case []any:
		builder.WriteByte('[')
		for index, item := range typed {
			if index > 0 {
				builder.WriteByte(',')
			}
			mddWriteJSON(builder, item)
		}
		builder.WriteByte(']')
	case map[string]any:
		mddWriteObject(builder, typed)
	default:
		builder.WriteString("null")
	}
}

func mddFormData(data map[string]any) string {
	keys := make([]string, 0, len(data))
	for key := range data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var builder strings.Builder
	for _, key := range keys {
		builder.WriteString(key)
		builder.WriteByte('=')
		mddWriteFormValue(&builder, data[key])
		builder.WriteByte('&')
	}
	return builder.String()
}

func mddMD5(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

func mddSignYq(action string, data map[string]any, timestamp int64) string {
	return mddMD5(fmt.Sprintf("os:Android|version:%s|action:%s|time:%d|appToken:|privateKey:%s|data:%s",
		mddVersion, action, timestamp, mddAppPrivateKey, mddFormData(data)))
}

func mddSignGd(data map[string]any, timestamp int64) string {
	return mddMD5(fmt.Sprintf("time:%d|privateKey:%s|data:%s",
		timestamp, mddWebPrivateKey, mddFormData(data)))
}

func mddResponseData(body []byte) (json.RawMessage, error) {
	var payload struct {
		Msg     string          `json:"msg"`
		MsgType flexNumber      `json:"msgType"`
		Status  bool            `json:"status"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(trimJSONPrefix(body), &payload); err != nil {
		return nil, business("PARSE_ERROR", "粤迷返回的 JSON 无法解析", false, err)
	}
	if !payload.Status || payload.MsgType != 0 {
		return nil, business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(payload.Msg), "粤迷拒绝了请求"), false, nil)
	}
	if len(payload.Data) == 0 {
		return json.RawMessage("null"), nil
	}
	return payload.Data, nil
}

func (p *vodPlugin) mddAppRequest(ctx context.Context, state sourceState, action string, data map[string]any) (json.RawMessage, error) {
	action = "/" + strings.TrimPrefix(strings.TrimSpace(action), "/")
	timestamp := time.Now().UnixMilli()
	body, err := json.Marshal(map[string]any{
		"channel":       mddChannel,
		"data":          data,
		"deviceNum":     "",
		"deviceType":    0,
		"jsonSign":      0,
		"os":            "Android",
		"sign":          mddSignYq(action, data, timestamp),
		"sourceVersion": 0,
		"terminalType":  "APP",
		"thirdStatus":   0,
		"time":          timestamp,
		"version":       mddVersion,
		"visitorStatus": 0,
	})
	if err != nil {
		return nil, business("INTERNAL_ERROR", "粤迷请求编码失败", false, err)
	}
	headers := map[string]string{
		"User-Agent":   firstNonEmpty(state.userAgent, mddAppUserAgent),
		"Accept":       "application/json, text/plain, */*",
		"Content-Type": "application/json; charset=UTF-8",
		"Referer":      "mdd",
		"version":      mddVersion,
	}
	response, err := httpPost(ctx, mddAppBaseURL+action, headers, body, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	return mddResponseData(response)
}

func (p *vodPlugin) mddWebRequest(ctx context.Context, state sourceState, path string, data map[string]any) (json.RawMessage, error) {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	timestamp := time.Now().UnixMilli()
	body, err := json.Marshal(map[string]any{
		"time": timestamp,
		"sign": mddSignGd(data, timestamp),
		"data": data,
	})
	if err != nil {
		return nil, business("INTERNAL_ERROR", "粤迷请求编码失败", false, err)
	}
	headers := map[string]string{
		"User-Agent":       firstNonEmpty(state.userAgent, mddWebUserAgent),
		"Accept":           "application/json, text/plain, */*",
		"Content-Type":     "application/json;charset=UTF-8",
		"Referer":          mddMobileBaseURL + "/",
		"Origin":           mddMobileBaseURL,
		"X-Requested-With": "XMLHttpRequest",
	}
	response, err := httpPost(ctx, mddWebBaseURL+path, headers, body, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	return mddResponseData(response)
}

type mddVod struct {
	UUID            flexString `json:"uuid"`
	VodUUID         flexString `json:"vodUuid"`
	Name            string     `json:"name"`
	CoverImage      string     `json:"coverImage"`
	SideImage       string     `json:"sideImage"`
	DownImage       string     `json:"downImage"`
	UpdateNum       flexString `json:"updateNum"`
	YearName        flexString `json:"yearName"`
	MaterialName    flexString `json:"materialName"`
	Starring        string     `json:"starring"`
	Director        string     `json:"director"`
	Introduction    string     `json:"introduction"`
	ReleaseTime     flexString `json:"releaseTime"`
	FirstSowingTime flexString `json:"firstSowingTime"`
	VodType         flexNumber `json:"vodType"`
}

type mddEpisode struct {
	UUID      flexString `json:"uuid"`
	VodUUID   flexString `json:"vodUuid"`
	Name      string     `json:"name"`
	Num       flexNumber `json:"num"`
	NumTitle  string     `json:"numTitle"`
	VideoType flexString `json:"videoType"`
}

type mddDetailData struct {
	mddVod
	VodSactionList []mddEpisode `json:"vodSactionList"`
}

func mddMediaItem(definition sourceDefinition, vod mddVod) (spider.MediaItem, bool) {
	uid := firstNonEmpty(strings.TrimSpace(string(vod.UUID)), strings.TrimSpace(string(vod.VodUUID)))
	title := cleanText(vod.Name)
	if uid == "" || title == "" {
		return spider.MediaItem{}, false
	}
	subtitle := cleanText(string(vod.UpdateNum))
	if subtitle != "" && digitsOnly(subtitle) && subtitle != "0" {
		subtitle = "更新至" + subtitle + "集"
	}
	kind, genres := mddClassification(definition, vod)
	item := spider.MediaItem{
		ExternalID: truncate(definition.ID+":"+uid, 256),
		Title:      truncate(title, 512),
		Subtitle:   truncate(subtitle, 256),
		Kind:       kind,
		CoverURL:   imageURL(firstNonEmpty(vod.CoverImage, vod.SideImage, vod.DownImage)),
		Summary:    truncate(cleanText(vod.Introduction), 16384),
		Genres:     genres,
	}
	if yearText := firstNonEmpty(string(vod.YearName), mddDateText(string(vod.ReleaseTime))); yearText != "" {
		if match := mddYearPattern.FindString(yearText); match != "" {
			if year, err := strconv.Atoi(match); err == nil {
				item.Year = &year
			}
		}
	}
	return item, true
}

func (p *vodPlugin) mddHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	categoryID := "0"
	categoryName := "剧集"
	if len(definition.Categories) > 0 {
		categoryID = definition.Categories[0].ID
		categoryName = definition.Categories[0].Name
	}
	catalog, err := p.mddCatalog(ctx, state, definition, categoryID, 1)
	if err != nil {
		return spider.HomeResult{}, err
	}
	sections := make([]spider.HomeSection, 0, 2)
	if len(catalog.Items) > 0 {
		section := spider.NewMediaSection(definition.ID+"-home", definition.Name+" · "+categoryName, spider.HomeSectionTypeMediaList, catalog.Items)
		section.CategoryExternalID = definition.ID + ":" + categoryID
		sections = append(sections, section)
	}
	sections = append(sections, spider.NewCategorySection(definition.ID+"-categories", definition.Name+" · 分类", definition.spiderCategories()))
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) mddCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	vodType, err := strconv.Atoi(categoryID)
	if err != nil || vodType < 0 {
		return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "invalid category", false, nil)
	}
	if page < 1 {
		page = 1
	}
	data, err := p.mddAppRequest(ctx, state, "api/vod/classify/word/search.action", map[string]any{
		"isVip":     -1,
		"orderType": -1,
		"rows":      mddRows,
		"startRow":  (page - 1) * mddRows,
		"uuidList":  []any{},
		"vodType":   vodType,
	})
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	var videos []mddVod
	if len(data) > 0 && string(data) != "null" {
		if err := json.Unmarshal(data, &videos); err != nil {
			return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", "粤迷返回的列表无法解析", false, err)
		}
	}
	items := make([]spider.MediaItem, 0, len(videos))
	seen := make(map[string]bool)
	for _, video := range videos {
		item, ok := mddMediaItem(definition, video)
		if !ok || seen[item.ExternalID] {
			continue
		}
		seen[item.ExternalID] = true
		items = append(items, item)
	}
	return finishPage(items, -1, page, len(videos) >= mddRows), nil
}

func mddCredits(director, starring string) []spider.Credit {
	credits := make([]spider.Credit, 0, 8)
	seen := make(map[string]bool)
	appendNames := func(raw, role string) {
		for _, name := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == '，' || r == '/' || r == '、'
		}) {
			name = truncate(cleanText(name), 128)
			if name == "" || seen[role+name] {
				continue
			}
			seen[role+name] = true
			credits = append(credits, spider.Credit{Name: name, Role: role})
		}
	}
	appendNames(director, "导演")
	appendNames(starring, "演员")
	return credits
}

func (p *vodPlugin) mddDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	uid, err := parseSourceExternalID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return spider.MediaDetail{}, business("INVALID_ARGUMENT", "media id is required", false, nil)
	}
	data, err := p.mddWebRequest(ctx, state, "/api/vod/getVodInfo.action/", map[string]any{
		"vodUuid": uid,
		"num":     1,
	})
	if err != nil {
		return spider.MediaDetail{}, err
	}
	if len(data) == 0 || string(data) == "null" {
		return spider.MediaDetail{}, business("NOT_FOUND", "上游没有该媒体", false, nil)
	}
	var payload mddDetailData
	if err := json.Unmarshal(data, &payload); err != nil {
		return spider.MediaDetail{}, business("PARSE_ERROR", "粤迷返回的详情无法解析", false, err)
	}
	title := cleanText(payload.Name)
	if title == "" {
		return spider.MediaDetail{}, business("NOT_FOUND", "上游没有该媒体", false, nil)
	}
	kind, genres := mddClassification(definition, payload.mddVod)
	item := spider.MediaItem{
		ExternalID: truncate(definition.ID+":"+uid, 256),
		Title:      truncate(title, 512),
		Kind:       kind,
		CoverURL:   imageURL(firstNonEmpty(payload.CoverImage, payload.SideImage, payload.DownImage)),
		Summary:    truncate(cleanText(payload.Introduction), 16384),
		Genres:     genres,
	}
	if release := mddDateText(firstNonEmpty(string(payload.ReleaseTime), string(payload.FirstSowingTime))); release != "" {
		item.Subtitle = truncate(release, 256)
		if match := mddYearPattern.FindString(release); match != "" {
			if year, err := strconv.Atoi(match); err == nil {
				item.Year = &year
			}
		}
	}
	entries := append([]mddEpisode(nil), payload.VodSactionList...)
	sort.SliceStable(entries, func(i, j int) bool { return int64(entries[i].Num) < int64(entries[j].Num) })
	episodes := make([]spider.Episode, 0, len(entries))
	seenNums := make(map[int64]bool)
	for _, entry := range entries {
		num := int64(entry.Num)
		if num <= 0 || seenNums[num] || len(episodes) >= mddMaxEpisodes {
			continue
		}
		seenNums[num] = true
		name := cleanText(entry.Name)
		if name == "" {
			name = fmt.Sprintf("第%d集", num)
		}
		episodeExternalID := truncate(fmt.Sprintf("%s:%s:%d", definition.ID, uid, num), 256)
		episodes = append(episodes, spider.Episode{
			ExternalID: episodeExternalID,
			Index:      len(episodes) + 1,
			Name:       truncate(name, 512),
			Resource: spider.ResourceRef{
				ID:         truncate(fmt.Sprintf("mdd-%s-%d", uid, num), 256),
				Kind:       "spider_play_id",
				ExternalID: episodeExternalID,
			},
		})
	}
	groups := []spider.EpisodeGroup{}
	if len(episodes) > 0 {
		groups = append(groups, spider.EpisodeGroup{
			ExternalID: truncate(definition.ID+":"+uid+":default", 256),
			Name:       "默认线路",
			Episodes:   episodes,
		})
	}
	description := cleanText(payload.Introduction)
	return spider.MediaDetail{
		Media:         item,
		Description:   truncate(description, 16384),
		Credits:       mddCredits(payload.Director, payload.Starring),
		Genres:        item.Genres,
		EpisodeGroups: groups,
	}, nil
}

func (p *vodPlugin) mddPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	detail, err := p.mddDetail(ctx, state, definition, mediaExternalID)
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

func (p *vodPlugin) mddResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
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
	uid := strings.TrimSpace(parts[0])
	num, numErr := strconv.Atoi(strings.TrimSpace(parts[1]))
	if uid == "" || numErr != nil || num <= 0 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	data, err := p.mddWebRequest(ctx, state, "/api/vod/getTrySaction.action/", map[string]any{
		"vodUuid": uid,
		"num":     num,
	})
	if err != nil {
		return spider.ResolveResult{}, err
	}
	if len(data) == 0 || string(data) == "null" {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该剧集没有可播放的视频地址", false, nil)
	}
	var payload struct {
		TryM3u8URL string `json:"tryM3u8Url"`
		TryURL     string `json:"tryUrl"`
		TryMp4URL  string `json:"tryMp4Url"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return spider.ResolveResult{}, business("PARSE_ERROR", "粤迷返回的播放地址无法解析", false, err)
	}
	streamURL := firstNonEmpty(payload.TryM3u8URL, payload.TryURL, payload.TryMp4URL)
	if streamURL == "" {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该剧集没有可播放的视频地址", false, nil)
	}
	protocolName, container, mimeType, ok := directMediaType(streamURL)
	if !ok {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "不支持的视频格式", false, nil)
	}
	return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
		ID:        truncate(firstNonEmpty(ref.ID, "mdd-candidate"), 256),
		Protocol:  protocolName,
		Delivery:  "direct",
		URL:       streamURL,
		Headers:   mddResolveHeaders(state),
		MIMEType:  mimeType,
		Container: container,
	}}), nil
}

func mddResolveHeaders(state sourceState) map[string]string {
	return map[string]string{
		"User-Agent": firstNonEmpty(state.userAgent, mddWebUserAgent),
		"Referer":    mddMobileBaseURL + "/",
		"Origin":     mddMobileBaseURL,
	}
}
