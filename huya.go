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
	huyaListURL    = "https://www.huya.com/cache.php"
	huyaProfileURL = "https://mp.huya.com/cache.php"
	huyaSearchURL  = "https://search.cdn.huya.com/"
	huyaSearchRows = 40
	huyaPageSize   = 20
)

type huyaRoom struct {
	ProfileRoom    flexNumber `json:"profileRoom"`
	RoomID         flexNumber `json:"room_id"`
	UID            flexNumber `json:"uid"`
	Nick           string     `json:"nick"`
	RoomName       string     `json:"roomName"`
	Introduction   string     `json:"introduction"`
	Screenshot     string     `json:"screenshot"`
	Avatar180      string     `json:"avatar180"`
	Avatar         string     `json:"avatar"`
	GameFullName   string     `json:"gameFullName"`
	GameHostName   string     `json:"gameHostName"`
	TotalCount     flexNumber `json:"totalCount"`
	ContentIntro   string     `json:"contentIntro"`
	GameNick       string     `json:"game_nick"`
	GameName       string     `json:"game_name"`
	GameRoomName   string     `json:"game_roomName"`
	LiveIntro      string     `json:"live_intro"`
	GameAvatar     string     `json:"game_avatarUrl180"`
	GameImage      string     `json:"game_imgUrl"`
	GameScreenshot string     `json:"game_screenshot"`
}

type huyaStreamLine struct {
	URL string `json:"url"`
}

type huyaStreams struct {
	MultiLine []huyaStreamLine `json:"multiLine"`
}

type huyaProfileResponse struct {
	Data struct {
		LiveStatus flexString `json:"liveStatus"`
		LiveData   huyaRoom   `json:"liveData"`
		Stream     struct {
			FLV huyaStreams `json:"flv"`
			HLS huyaStreams `json:"hls"`
		} `json:"stream"`
	} `json:"data"`
}

func huyaRoomID(room huyaRoom) int64 {
	if id := int64(room.ProfileRoom); id > 0 {
		return id
	}
	return int64(room.RoomID)
}

func huyaItem(definition sourceDefinition, room huyaRoom) spider.MediaItem {
	roomID := huyaRoomID(room)
	if roomID <= 0 {
		return spider.MediaItem{}
	}
	title := firstNonEmpty(
		cleanText(room.RoomName),
		cleanText(room.GameRoomName),
		cleanText(room.Introduction),
		cleanText(room.LiveIntro),
		cleanText(room.GameNick),
		cleanText(room.Nick),
		cleanText(room.GameFullName),
		cleanText(room.GameName),
		"虎牙直播",
	)
	subtitle := firstNonEmpty(
		cleanText(room.GameFullName),
		cleanText(room.GameHostName),
		cleanText(room.GameName),
		cleanText(room.GameNick),
		cleanText(room.Nick),
	)
	summary := firstNonEmpty(cleanText(room.ContentIntro), cleanText(room.Introduction), cleanText(room.LiveIntro))
	if summary == "" && int64(room.TotalCount) > 0 {
		summary = fmt.Sprintf("热度 %d", int64(room.TotalCount))
	}
	return spider.MediaItem{
		ExternalID: definition.ID + ":live:" + strconv.FormatInt(roomID, 10),
		Title:      truncate(title, 512),
		Subtitle:   truncate(subtitle, 256),
		Kind:       spider.MediaKindOther,
		CoverURL: coverURL(firstNonEmpty(
			room.Screenshot,
			room.GameScreenshot,
			room.Avatar180,
			room.GameAvatar,
			room.Avatar,
			room.GameImage,
		)),
		Summary: truncate(summary, 16384),
	}
}

func huyaItems(definition sourceDefinition, rooms []huyaRoom) []spider.MediaItem {
	items := make([]spider.MediaItem, 0, len(rooms))
	seen := make(map[string]bool, len(rooms))
	for _, room := range rooms {
		item := huyaItem(definition, room)
		if item.ExternalID == "" || seen[item.ExternalID] {
			continue
		}
		seen[item.ExternalID] = true
		items = append(items, item)
	}
	return items
}

func (p *vodPlugin) huyaList(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	query := url.Values{
		"m":      {"LiveList"},
		"do":     {"getLiveListByPage"},
		"gameId": {categoryID},
		"tagAll": {"0"},
		"page":   {strconv.Itoa(page)},
	}
	headers := map[string]string{"Referer": "https://www.huya.com/"}
	body, err := p.searchHTTPGet(ctx, state, huyaListURL+"?"+query.Encode(), headers)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	var payload struct {
		Data struct {
			Datas      []huyaRoom `json:"datas"`
			TotalCount flexNumber `json:"totalCount"`
			PageSize   flexNumber `json:"pageSize"`
			TotalPage  flexNumber `json:"totalPage"`
		} `json:"data"`
	}
	if err := json.Unmarshal(trimJSONPrefix(body), &payload); err != nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", definition.Name+" 列表数据无法解析", false, err)
	}
	items := huyaItems(definition, payload.Data.Datas)
	total := int64(payload.Data.TotalCount)
	hasMore := false
	switch {
	case int64(payload.Data.TotalPage) > 0:
		hasMore = int64(page) < int64(payload.Data.TotalPage)
	case total > 0:
		pageSize := int64(payload.Data.PageSize)
		if pageSize <= 0 {
			pageSize = huyaPageSize
		}
		hasMore = int64(page)*pageSize < total
	default:
		hasMore = len(payload.Data.Datas) >= huyaPageSize
	}
	if total <= 0 {
		total = -1
	}
	return finishPage(items, total, page, hasMore), nil
}

func (p *vodPlugin) huyaHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	result, err := p.huyaList(ctx, state, definition, "8", 1)
	if err != nil {
		return spider.HomeResult{}, err
	}
	if len(result.Items) == 0 {
		return spider.HomeResult{Sections: []spider.HomeSection{}}, nil
	}
	return spider.HomeResult{Sections: []spider.HomeSection{
		spider.NewMediaSection(
			definition.ID+"-home",
			definition.Name+" · 推荐",
			spider.HomeSectionTypeMediaList,
			result.Items,
		),
	}}, nil
}

func (p *vodPlugin) huyaCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	return p.huyaList(ctx, state, definition, categoryID, page)
}

func (p *vodPlugin) huyaSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	query := url.Values{
		"m":         {"Search"},
		"do":        {"getSearchContent"},
		"q":         {keyword},
		"uid":       {"0"},
		"v":         {"4"},
		"typ":       {"-5"},
		"livestate": {"0"},
		"rows":      {strconv.Itoa(huyaSearchRows)},
		"start":     {strconv.Itoa((page - 1) * huyaSearchRows)},
	}
	headers := map[string]string{
		"Referer": "https://www.huya.com/",
		"Origin":  "https://www.huya.com",
	}
	body, err := p.searchHTTPGet(ctx, state, huyaSearchURL+"?"+query.Encode(), headers)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	var payload struct {
		Response map[string]json.RawMessage `json:"response"`
	}
	if err := json.Unmarshal(trimJSONPrefix(body), &payload); err != nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", "虎牙返回的 JSON 无法解析", false, err)
	}
	if payload.Response == nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", "虎牙返回的数据缺少 response 字段", false, nil)
	}
	items := make([]spider.MediaItem, 0)
	seen := make(map[string]bool)
	total := int64(0)
	for _, key := range []string{"1", "3"} {
		raw, ok := payload.Response[key]
		if !ok {
			continue
		}
		var group struct {
			Docs     []huyaRoom `json:"docs"`
			NumFound flexNumber `json:"numFound"`
		}
		if err := json.Unmarshal(raw, &group); err != nil {
			continue
		}
		total += int64(group.NumFound)
		for _, item := range huyaItems(definition, group.Docs) {
			if seen[item.ExternalID] {
				continue
			}
			seen[item.ExternalID] = true
			items = append(items, item)
		}
	}
	hasMore := total > 0 && int64(page*huyaSearchRows) < total
	if total <= 0 && len(items) >= huyaSearchRows {
		hasMore = true
		total = -1
	}
	return finishPage(items, total, page, hasMore), nil
}

func (p *vodPlugin) huyaProfileData(ctx context.Context, state sourceState, definition sourceDefinition, roomID int64) (huyaProfileResponse, error) {
	query := url.Values{
		"m":      {"Live"},
		"do":     {"profileRoom"},
		"roomid": {strconv.FormatInt(roomID, 10)},
	}
	headers := map[string]string{"Referer": "https://www.huya.com/"}
	body, err := p.searchHTTPGet(ctx, state, huyaProfileURL+"?"+query.Encode(), headers)
	if err != nil {
		return huyaProfileResponse{}, err
	}
	var payload huyaProfileResponse
	if err := json.Unmarshal(trimJSONPrefix(body), &payload); err != nil {
		return huyaProfileResponse{}, business("PARSE_ERROR", definition.Name+" 直播详情无法解析", false, err)
	}
	return payload, nil
}

func huyaRoomExternalID(definition sourceDefinition, externalID string) (int64, error) {
	prefix := definition.ID + ":live:"
	raw := strings.TrimSpace(externalID)
	if !strings.HasPrefix(raw, prefix) {
		return 0, business("INVALID_ARGUMENT", "直播资源不属于当前源", false, nil)
	}
	roomID, err := strconv.ParseInt(strings.TrimPrefix(raw, prefix), 10, 64)
	if err != nil || roomID <= 0 {
		return 0, business("INVALID_ARGUMENT", "无效的直播资源标识", false, nil)
	}
	return roomID, nil
}

func huyaEpisodeGroups(definition sourceDefinition, roomID int64) []spider.EpisodeGroup {
	mediaExternalID := definition.ID + ":live:" + strconv.FormatInt(roomID, 10)
	groupExternalID := definition.ID + ":live:" + strconv.FormatInt(roomID, 10) + ":group"
	return []spider.EpisodeGroup{{
		ExternalID: groupExternalID,
		Name:       "直播",
		Episodes: []spider.Episode{{
			ExternalID: definition.ID + ":live:" + strconv.FormatInt(roomID, 10) + ":play",
			Index:      1,
			Name:       "直播",
			Resource: spider.ResourceRef{
				ID:         "huya-" + strconv.FormatInt(roomID, 10),
				Kind:       "spider_play_id",
				ExternalID: mediaExternalID,
			},
		}},
	}}
}

func (p *vodPlugin) huyaDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	roomID, err := huyaRoomExternalID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	profile, err := p.huyaProfileData(ctx, state, definition, roomID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	room := profile.Data.LiveData
	if huyaRoomID(room) <= 0 {
		room.ProfileRoom = flexNumber(roomID)
	}
	item := huyaItem(definition, room)
	item.ExternalID = definition.ID + ":live:" + strconv.FormatInt(roomID, 10)
	if item.Title == "" {
		return spider.MediaDetail{}, business("NOT_FOUND", "上游没有该直播间", false, nil)
	}
	return spider.MediaDetail{
		Media:         item,
		Description:   item.Summary,
		EpisodeGroups: huyaEpisodeGroups(definition, roomID),
	}, nil
}

func (p *vodPlugin) huyaPlaySources(_ context.Context, _ sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	roomID, err := huyaRoomExternalID(definition, mediaExternalID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	groups := huyaEpisodeGroups(definition, roomID)
	if groupExternalID == "" || groups[0].ExternalID == groupExternalID {
		return groups[0], nil
	}
	return spider.EpisodeGroup{}, business("NOT_FOUND", "直播线路不存在", false, nil)
}

func (p *vodPlugin) huyaResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
	if ref.Kind != "spider_play_id" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "不支持的资源类型", false, nil)
	}
	roomID, err := huyaRoomExternalID(definition, firstNonEmpty(ref.ExternalID, ref.ID))
	if err != nil {
		return spider.ResolveResult{}, err
	}
	profile, err := p.huyaProfileData(ctx, state, definition, roomID)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	if !strings.EqualFold(strings.TrimSpace(string(profile.Data.LiveStatus)), "ON") {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "主播当前未开播", false, nil)
	}
	rawStream := firstNonEmpty(
		huyaFirstStreamURL(profile.Data.Stream.FLV.MultiLine),
		huyaFirstStreamURL(profile.Data.Stream.HLS.MultiLine),
	)
	if rawStream == "" {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "直播流暂不可用", false, nil)
	}
	streamURL, err := huyaRealURL(rawStream, time.Now())
	if err != nil {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "直播流地址无法播放", false, err)
	}
	return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
		ID:       truncate(firstNonEmpty(ref.ID, "huya-"+strconv.FormatInt(roomID, 10)+"-stream"), 256),
		Protocol: "progressive",
		Delivery: "direct",
		URL:      streamURL,
		Headers: map[string]string{
			"User-Agent": browserUA(state),
			"Referer":    "https://www.huya.com/",
		},
		MIMEType:  "video/x-flv",
		Container: "flv",
	}}), nil
}

func huyaFirstStreamURL(lines []huyaStreamLine) string {
	for _, line := range lines {
		if streamURL := strings.TrimSpace(line.URL); streamURL != "" {
			return streamURL
		}
	}
	return ""
}

func huyaRealURL(raw string, now time.Time) (string, error) {
	base, rawQuery, ok := strings.Cut(strings.TrimSpace(raw), "?")
	if !ok || strings.TrimSpace(base) == "" || strings.TrimSpace(rawQuery) == "" {
		return "", fmt.Errorf("huya stream URL has no query")
	}
	params := make([]string, 0, 8)
	for _, param := range strings.Split(rawQuery, "&") {
		if strings.TrimSpace(param) != "" {
			params = append(params, param)
		}
	}
	if len(params) < 3 {
		return "", fmt.Errorf("huya stream URL has too few query parameters")
	}
	var fm, wsTime string
	for index, param := range params {
		key, value, found := strings.Cut(param, "=")
		if !found {
			continue
		}
		if index < 3 {
			switch key {
			case "fm":
				fm = value
			case "wsTime":
				wsTime = value
			}
		}
	}
	if fm == "" || wsTime == "" {
		return "", fmt.Errorf("huya stream URL is missing fm or wsTime")
	}
	decodedFM, err := url.PathUnescape(fm)
	if err != nil {
		return "", err
	}
	decodedFM = strings.SplitN(decodedFM, "&", 2)[0]
	decoded, err := decodeBase64Payload(decodedFM)
	if err != nil {
		return "", err
	}
	secretPrefix := strings.SplitN(string(decoded), "_", 2)[0]
	if secretPrefix == "" {
		return "", fmt.Errorf("huya fm payload is empty")
	}
	segment := base[strings.LastIndex(base, "/")+1:]
	lowerSegment := strings.ToLower(segment)
	for _, extension := range []string{".flv", ".m3u8"} {
		if strings.HasSuffix(lowerSegment, extension) {
			segment = segment[:len(segment)-len(extension)]
			break
		}
	}
	sequence := strconv.FormatInt(now.UnixMilli(), 10) + "0000"
	sum := md5.Sum([]byte(secretPrefix + "_0_" + segment + "_" + sequence + "_" + wsTime))
	streamURL := base + "?wsSecret=" + hex.EncodeToString(sum[:]) +
		"&wsTime=" + wsTime + "&u=0&seqid=" + sequence
	trailing := params[3:]
	if len(trailing) > 0 {
		streamURL += "&" + trailing[len(trailing)-1]
	}
	streamURL = strings.Replace(streamURL, "hls", "flv", 1)
	streamURL = strings.Replace(streamURL, "m3u8", "flv", 1)
	return streamURL, nil
}
