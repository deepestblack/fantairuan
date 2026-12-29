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
	douyuMobileBase  = "https://m.douyu.com"
	douyuWebsiteBase = "https://www.douyu.com"
	douyuDeviceID    = "10000000000000000000000000001501"
	douyuSearchLimit = 20
	douyuPageSize    = 20
)

type douyuRoom struct {
	Rid       flexNumber `json:"rid"`
	RoomID    flexNumber `json:"roomId"`
	RoomName  string     `json:"roomName"`
	RoomSrc   string     `json:"roomSrc"`
	Nickname  string     `json:"nickname"`
	Hot       flexString `json:"hn"`
	Cate2Name string     `json:"cate2Name"`
	CateName  string     `json:"cateName"`
	Avatar    string     `json:"avatar"`
	OwnerUID  flexNumber `json:"ownerUID"`
	IsLive    flexString `json:"isLive"`
}

func douyuRoomID(room douyuRoom) int64 {
	if id := int64(room.Rid); id > 0 {
		return id
	}
	return int64(room.RoomID)
}

func douyuItem(definition sourceDefinition, room douyuRoom) spider.MediaItem {
	roomID := douyuRoomID(room)
	if roomID <= 0 {
		return spider.MediaItem{}
	}
	title := firstNonEmpty(cleanText(room.RoomName), cleanText(room.Nickname), "斗鱼直播")
	subtitleParts := make([]string, 0, 2)
	if nickname := cleanText(room.Nickname); nickname != "" && nickname != title {
		subtitleParts = append(subtitleParts, nickname)
	}
	if category := firstNonEmpty(cleanText(room.Cate2Name), cleanText(room.CateName)); category != "" {
		subtitleParts = append(subtitleParts, category)
	}
	summary := ""
	if hot := strings.TrimSpace(string(room.Hot)); hot != "" {
		summary = "热度 " + hot
	}
	return spider.MediaItem{
		ExternalID: definition.ID + ":live:" + strconv.FormatInt(roomID, 10),
		Title:      truncate(title, 512),
		Subtitle:   truncate(strings.Join(subtitleParts, " · "), 256),
		Kind:       spider.MediaKindOther,
		CoverURL:   coverURL(firstNonEmpty(room.RoomSrc, room.Avatar)),
		Summary:    truncate(summary, 16384),
	}
}

func douyuItems(definition sourceDefinition, rooms []douyuRoom) []spider.MediaItem {
	items := make([]spider.MediaItem, 0, len(rooms))
	seen := make(map[string]bool, len(rooms))
	for _, room := range rooms {
		item := douyuItem(definition, room)
		if item.ExternalID == "" || seen[item.ExternalID] {
			continue
		}
		seen[item.ExternalID] = true
		items = append(items, item)
	}
	return items
}

func (p *vodPlugin) douyuHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	body, err := p.searchHTTPGet(ctx, state, douyuMobileBase+"/api/home/mix", map[string]string{
		"Referer": "https://m.douyu.com/",
	})
	if err != nil {
		return spider.HomeResult{}, err
	}
	var payload struct {
		Code flexNumber `json:"code"`
		Msg  string     `json:"msg"`
		Data []struct {
			TabName   string      `json:"tabName"`
			ShortName string      `json:"shortName"`
			List      []douyuRoom `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(trimJSONPrefix(body), &payload); err != nil {
		return spider.HomeResult{}, business("PARSE_ERROR", definition.Name+" 首页数据无法解析", false, err)
	}
	if payload.Code != 0 {
		return spider.HomeResult{}, business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(payload.Msg), definition.Name+" 拒绝了请求"), false, nil)
	}
	sections := []spider.HomeSection{
		spider.NewCategorySection(definition.ID+"-categories", "分类", definition.spiderCategories()),
	}
	for index, tab := range payload.Data {
		items := douyuItems(definition, tab.List)
		if len(items) == 0 {
			continue
		}
		sections = append(sections, spider.NewMediaSection(
			fmt.Sprintf("%s-home-%d", definition.ID, index),
			definition.Name+" · "+firstNonEmpty(cleanText(tab.TabName), cleanText(tab.ShortName), "推荐"),
			spider.HomeSectionTypeMediaList,
			items,
		))
	}
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) douyuCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	query := url.Values{
		"page": {strconv.Itoa(page)},
		"type": {categoryID},
	}
	body, err := p.searchHTTPGet(ctx, state, douyuMobileBase+"/api/room/list?"+query.Encode(), map[string]string{
		"Referer": "https://m.douyu.com/",
	})
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	var payload struct {
		Code flexNumber `json:"code"`
		Msg  string     `json:"msg"`
		Data struct {
			List      []douyuRoom `json:"list"`
			NowPage   flexNumber  `json:"nowPage"`
			PageCount flexNumber  `json:"pageCount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(trimJSONPrefix(body), &payload); err != nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", definition.Name+" 列表数据无法解析", false, err)
	}
	if payload.Code != 0 {
		return spider.PageResult[spider.MediaItem]{}, business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(payload.Msg), definition.Name+" 拒绝了请求"), false, nil)
	}
	items := douyuItems(definition, payload.Data.List)
	hasMore := len(payload.Data.List) >= douyuPageSize
	if pageCount := int64(payload.Data.PageCount); pageCount > 0 {
		hasMore = int64(page) < pageCount
	}
	return finishPage(items, -1, page, hasMore), nil
}

func (p *vodPlugin) douyuSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	form := url.Values{
		"sk":     {keyword},
		"limit":  {strconv.Itoa(douyuSearchLimit)},
		"offset": {strconv.Itoa((page - 1) * douyuSearchLimit)},
		"did":    {douyuDeviceID},
	}
	headers := map[string]string{
		"Accept":  "application/json, text/plain, */*",
		"Referer": "https://m.douyu.com/",
	}
	body, err := p.htmlPost(ctx, state, douyuMobileBase+"/api/search/liveRoom", headers, []byte(form.Encode()), nil)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	var payload struct {
		Error flexNumber `json:"error"`
		Msg   string     `json:"msg"`
		Data  struct {
			List []douyuRoom `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(trimJSONPrefix(body), &payload); err != nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", "斗鱼返回的 JSON 无法解析", false, err)
	}
	if payload.Error != 0 {
		return spider.PageResult[spider.MediaItem]{}, business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(payload.Msg), "斗鱼拒绝了请求"), false, nil)
	}
	items := douyuItems(definition, payload.Data.List)
	return finishPage(items, -1, page, len(payload.Data.List) >= douyuSearchLimit), nil
}

func douyuRoomExternalID(definition sourceDefinition, externalID string) (int64, error) {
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

func douyuRoomInfo(ctx context.Context, p *vodPlugin, state sourceState, definition sourceDefinition, roomID int64) (douyuRoom, error) {
	query := url.Values{"rid": {strconv.FormatInt(roomID, 10)}}
	body, err := p.searchHTTPGet(ctx, state, douyuMobileBase+"/api/room/info?"+query.Encode(), map[string]string{
		"Referer": "https://m.douyu.com/",
	})
	if err != nil {
		return douyuRoom{}, err
	}
	var payload struct {
		Code flexNumber `json:"code"`
		Msg  string     `json:"msg"`
		Data struct {
			RoomInfo douyuRoom `json:"roomInfo"`
		} `json:"data"`
	}
	if err := json.Unmarshal(trimJSONPrefix(body), &payload); err != nil {
		return douyuRoom{}, business("PARSE_ERROR", definition.Name+" 直播详情无法解析", false, err)
	}
	if payload.Code != 0 {
		return douyuRoom{}, business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(payload.Msg), definition.Name+" 拒绝了请求"), false, nil)
	}
	if douyuRoomID(payload.Data.RoomInfo) <= 0 && cleanText(payload.Data.RoomInfo.RoomName) == "" && cleanText(payload.Data.RoomInfo.Nickname) == "" {
		return douyuRoom{}, business("NOT_FOUND", "上游没有该直播间", false, nil)
	}
	return payload.Data.RoomInfo, nil
}

func douyuEpisodeGroups(definition sourceDefinition, roomID int64) []spider.EpisodeGroup {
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
				ID:         "douyu-" + strconv.FormatInt(roomID, 10),
				Kind:       "spider_play_id",
				ExternalID: mediaExternalID,
			},
		}},
	}}
}

func (p *vodPlugin) douyuDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	roomID, err := douyuRoomExternalID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	room, err := douyuRoomInfo(ctx, p, state, definition, roomID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	if douyuRoomID(room) <= 0 {
		room.Rid = flexNumber(roomID)
	}
	item := douyuItem(definition, room)
	item.ExternalID = definition.ID + ":live:" + strconv.FormatInt(roomID, 10)
	if item.Title == "" {
		return spider.MediaDetail{}, business("NOT_FOUND", "上游没有该直播间", false, nil)
	}
	return spider.MediaDetail{
		Media:         item,
		Description:   item.Summary,
		EpisodeGroups: douyuEpisodeGroups(definition, roomID),
	}, nil
}

func (p *vodPlugin) douyuPlaySources(_ context.Context, _ sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	roomID, err := douyuRoomExternalID(definition, mediaExternalID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	groups := douyuEpisodeGroups(definition, roomID)
	if groupExternalID == "" || groups[0].ExternalID == groupExternalID {
		return groups[0], nil
	}
	return spider.EpisodeGroup{}, business("NOT_FOUND", "直播线路不存在", false, nil)
}

func (p *vodPlugin) douyuResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
	if ref.Kind != "spider_play_id" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "不支持的资源类型", false, nil)
	}
	roomID, err := douyuRoomExternalID(definition, firstNonEmpty(ref.ExternalID, ref.ID))
	if err != nil {
		return spider.ResolveResult{}, err
	}
	streamURL, err := p.douyuStreamURL(ctx, state, definition, roomID)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
		ID:       truncate(firstNonEmpty(ref.ID, "douyu-"+strconv.FormatInt(roomID, 10)+"-stream"), 256),
		Protocol: "progressive",
		Delivery: "direct",
		URL:      streamURL,
		Headers: map[string]string{
			"User-Agent": browserUA(state),
			"Referer":    "https://www.douyu.com/",
		},
		MIMEType:  "video/x-flv",
		Container: "flv",
	}}), nil
}

func (p *vodPlugin) douyuStreamURL(ctx context.Context, state sourceState, definition sourceDefinition, roomID int64) (string, error) {
	encryptionBody, err := p.searchHTTPGet(
		ctx,
		state,
		douyuWebsiteBase+"/wgapi/livenc/liveweb/websec/getEncryption?did="+url.QueryEscape(douyuDeviceID),
		map[string]string{"Referer": "https://www.douyu.com/"},
	)
	if err != nil {
		return "", err
	}
	var encryption struct {
		Error flexNumber `json:"error"`
		Msg   string     `json:"msg"`
		Data  struct {
			Key       string     `json:"key"`
			RandStr   string     `json:"rand_str"`
			EncTime   flexNumber `json:"enc_time"`
			IsSpecial flexNumber `json:"is_special"`
			EncData   string     `json:"enc_data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(trimJSONPrefix(encryptionBody), &encryption); err != nil {
		return "", business("PARSE_ERROR", "斗鱼直播密钥数据无法解析", false, err)
	}
	if encryption.Error != 0 {
		return "", business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(encryption.Msg), "斗鱼拒绝了直播密钥请求"), false, nil)
	}
	if encryption.Data.Key == "" || encryption.Data.RandStr == "" || encryption.Data.EncData == "" {
		return "", business("PARSE_ERROR", "斗鱼直播密钥数据不完整", false, nil)
	}
	timestamp := time.Now().Unix()
	auth := douyuAuth(
		roomID,
		timestamp,
		int(encryption.Data.IsSpecial),
		encryption.Data.RandStr,
		encryption.Data.Key,
		int(encryption.Data.EncTime),
	)
	form := url.Values{
		"enc_data": {encryption.Data.EncData},
		"tt":       {strconv.FormatInt(timestamp, 10)},
		"did":      {douyuDeviceID},
		"auth":     {auth},
		"cdn":      {""},
		"ver":      {"Douyu_new"},
		"rate":     {"-1"},
		"hevc":     {"0"},
		"fa":       {"0"},
		"ive":      {"0"},
	}
	headers := map[string]string{
		"Accept":  "application/json, text/plain, */*",
		"Referer": "https://www.douyu.com/" + strconv.FormatInt(roomID, 10),
	}
	body, err := p.htmlPost(
		ctx,
		state,
		douyuWebsiteBase+"/lapi/live/getH5PlayV1/"+strconv.FormatInt(roomID, 10),
		headers,
		[]byte(form.Encode()),
		nil,
	)
	if err != nil {
		return "", err
	}
	var playback struct {
		Error flexNumber `json:"error"`
		Msg   string     `json:"msg"`
		Data  struct {
			RtmpURL  string `json:"rtmp_url"`
			RtmpLive string `json:"rtmp_live"`
		} `json:"data"`
	}
	if err := json.Unmarshal(trimJSONPrefix(body), &playback); err != nil {
		return "", business("PARSE_ERROR", "斗鱼直播播放数据无法解析", false, err)
	}
	if playback.Error != 0 {
		return "", business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(playback.Msg), "斗鱼拒绝了播放请求"), false, nil)
	}
	rtmpURL := strings.TrimSpace(playback.Data.RtmpURL)
	rtmpLive := strings.TrimSpace(playback.Data.RtmpLive)
	if rtmpURL == "" || rtmpLive == "" {
		return "", business("FILE_NOT_PLAYABLE", "直播流暂不可用", false, nil)
	}
	rtmpURL = strings.Replace(rtmpURL, "http:", "https:", 1)
	streamURL := strings.TrimRight(rtmpURL, "/") + "/" + strings.TrimLeft(rtmpLive, "/")
	parsed, err := url.Parse(streamURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", business("FILE_NOT_PLAYABLE", "直播流地址无法播放", false, err)
	}
	return streamURL, nil
}

func douyuAuth(roomID, timestamp int64, isSpecial int, randStr, key string, encTime int) string {
	value := randStr
	for index := 0; index < encTime; index++ {
		sum := md5.Sum([]byte(value + key))
		value = hex.EncodeToString(sum[:])
	}
	opaque := ""
	if isSpecial != 1 {
		opaque = strconv.FormatInt(roomID, 10) + strconv.FormatInt(timestamp, 10)
	}
	sum := md5.Sum([]byte(value + key + opaque))
	return hex.EncodeToString(sum[:])
}
