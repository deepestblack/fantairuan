package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	pidanUserAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/151.0.0.0 Safari/537.36"
	pidanBuildVersion    = "dongpiandi-v2026.10.04.1-episode-resume-efd9a7f2e87e-web"
	pidanProtocolVersion = "2026-07-05.library-v2.playback-v1"
	pidanSigningKey      = "8b9a908a05eac640e1ee06f52acaa741bfe4ba9e004eeffdbeb635e532e06666"
	pidanPageSize        = 20
)

type pidanCard struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	NormalizedTitle string     `json:"normalized_title"`
	PosterURL       string     `json:"poster_url"`
	BackdropURL     string     `json:"backdrop_url"`
	Remarks         string     `json:"remarks"`
	Badge           string     `json:"badge"`
	Year            flexNumber `json:"year"`
	Area            string     `json:"area"`
	ContentKind     string     `json:"content_kind"`
	Genres          []string   `json:"genres"`
	Actors          []string   `json:"actors"`
	Directors       []string   `json:"directors"`
	Description     string     `json:"description"`
}

type pidanEpisode struct {
	Title       string     `json:"title"`
	DisplayName string     `json:"display_name"`
	Number      flexNumber `json:"number"`
	Token       string     `json:"token"`
}

type pidanLineOption struct {
	ProviderID       string `json:"provider_id"`
	Label            string `json:"label"`
	URL              string `json:"url"`
	Selected         bool   `json:"selected"`
	DefaultPriority  bool   `json:"default_priority"`
	PreferenceWeight int    `json:"preference_weight"`
}

type pidanCatalogDetail struct {
	pidanCard
	Card                *pidanCard     `json:"card"`
	Episodes            []pidanEpisode `json:"episodes"`
	EpisodeCount        int            `json:"episode_count"`
	Description         string         `json:"description"`
	Summary             string         `json:"summary"`
	UpdateStatus        string         `json:"update_status"`
	EpisodeProgressText string         `json:"episode_progress_text"`
}

func pidanNonce() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		now := time.Now().UnixNano()
		for index := range raw {
			raw[index] = byte(now >> (index * 3))
		}
	}
	return hex.EncodeToString(raw[:])
}

func pidanSignature(method, path, timestamp, nonce string) string {
	mac := hmac.New(sha256.New, []byte(pidanSigningKey))
	mac.Write([]byte(method + "\n" + path + "\n" + timestamp + "\n" + nonce))
	return hex.EncodeToString(mac.Sum(nil))
}

func (p *vodPlugin) pidanRequest(ctx context.Context, state sourceState, definition sourceDefinition, method, path string, body []byte) (json.RawMessage, error) {
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	nonce := pidanNonce()
	headers := map[string]string{
		"Accept":                      "application/json",
		"User-Agent":                  firstNonEmpty(state.userAgent, pidanUserAgent),
		"x-ai-movie-client-name":      "movie-search-frontend",
		"x-ai-movie-client-version":   "1.0.0",
		"x-ai-movie-build-version":    pidanBuildVersion,
		"x-ai-movie-protocol-version": pidanProtocolVersion,
		"x-ai-movie-timestamp":        timestamp,
		"x-ai-movie-nonce":            nonce,
		"x-ai-movie-signature":        pidanSignature(method, path, timestamp, nonce),
	}
	if method == "POST" {
		headers["Content-Type"] = "application/json"
	}
	base := strings.TrimRight(definition.BaseURL, "/")
	response, err := rawHTTPRequest(ctx, method, base+path, headers, body, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, upstreamStatusError(response.Status, response.Headers)
	}
	var envelope struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	raw := json.RawMessage(response.Body)
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, business("PARSE_ERROR", definition.Name+" 返回的 JSON 无法解析", false, err)
	}
	if envelope.Error != nil {
		return nil, business("PROVIDER_UNAVAILABLE", firstNonEmpty(cleanText(envelope.Error.Message), definition.Name+" 拒绝了请求"), false, nil)
	}
	return raw, nil
}

func pidanCardAllowed(card pidanCard) bool {
	kind := strings.ToLower(strings.TrimSpace(card.ContentKind))
	if kind == "short_drama" || kind == "variety" {
		return false
	}
	for _, genre := range card.Genres {
		if genre == "短剧" || genre == "综艺" {
			return false
		}
	}
	return true
}

func pidanKind(contentKind string) spider.MediaKind {
	switch strings.ToLower(strings.TrimSpace(contentKind)) {
	case "movie":
		return spider.MediaKindMovie
	case "series":
		return spider.MediaKindSeries
	case "anime":
		return spider.MediaKindAnime
	default:
		return spider.MediaKindOther
	}
}

func pidanCleanLookup(value string) string {
	value = strings.ReplaceAll(value, "\u00a0", " ")
	value = strings.ReplaceAll(value, "$", " ")
	value = strings.ReplaceAll(value, "#", " ")
	return cleanText(value)
}

func pidanCover(definition sourceDefinition, card pidanCard) string {
	raw := firstNonEmpty(strings.TrimSpace(card.PosterURL), strings.TrimSpace(card.BackdropURL))
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	return coverURL(raw)
}

func pidanItems(definition sourceDefinition, cards []pidanCard) []spider.MediaItem {
	items := make([]spider.MediaItem, 0, len(cards))
	seen := make(map[string]bool, len(cards))
	for _, card := range cards {
		if !pidanCardAllowed(card) {
			continue
		}
		title := pidanCleanLookup(firstNonEmpty(card.Title, card.NormalizedTitle))
		id := strings.TrimSpace(card.ID)
		if title == "" || id == "" {
			continue
		}
		externalID := definition.ID + ":" + id
		if seen[externalID] {
			continue
		}
		seen[externalID] = true
		item := spider.MediaItem{
			ExternalID: externalID,
			Title:      truncate(title, 512),
			Subtitle:   truncate(pidanCleanLookup(firstNonEmpty(card.Remarks, card.Badge)), 256),
			Kind:       pidanKind(card.ContentKind),
			CoverURL:   pidanCover(definition, card),
			Summary:    truncate(pidanCleanLookup(firstNonEmpty(card.Description, "")), 16384),
		}
		year := int64(card.Year)
		if year >= 1900 && year <= 2100 {
			value := int(year)
			item.Year = &value
		}
		if area := pidanCleanLookup(card.Area); area != "" {
			item.Area = []string{truncate(area, 64)}
		}
		for _, genre := range card.Genres {
			genre = pidanCleanLookup(genre)
			if genre != "" {
				item.Genres = append(item.Genres, truncate(genre, 64))
			}
		}
		items = append(items, item)
	}
	return items
}

func (p *vodPlugin) pidanHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	raw, err := p.pidanRequest(ctx, state, definition, "GET", "/v1/feed/home?scope=public&mode=preview&sections=3&cards=12", nil)
	if err != nil {
		return spider.HomeResult{}, err
	}
	var payload struct {
		Sections []struct {
			ID    string      `json:"id"`
			Type  string      `json:"type"`
			Cards []pidanCard `json:"cards"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return spider.HomeResult{}, business("PARSE_ERROR", definition.Name+" 首页数据无法解析", false, err)
	}
	mediaCards := []pidanCard(nil)
	fallback := []pidanCard(nil)
	for _, section := range payload.Sections {
		if len(fallback) == 0 && len(section.Cards) > 0 {
			fallback = section.Cards
		}
		if section.ID == "feed_sec_everyone_watching" || section.Type == "trend" {
			if len(section.Cards) > 0 {
				mediaCards = section.Cards
				break
			}
		}
	}
	if len(mediaCards) == 0 {
		mediaCards = fallback
	}
	sections := make([]spider.HomeSection, 0, 2)
	if items := pidanItems(definition, mediaCards); len(items) > 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-hot", definition.Name+" · 热门", spider.HomeSectionTypeMediaList, items))
	}
	sections = append(sections, spider.NewCategorySection(definition.ID+"-categories", definition.Name+" · 分类", definition.spiderCategories()))
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) pidanCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	query := url.Values{
		"sort":   {"trending"},
		"window": {"day"},
		"page":   {strconv.Itoa(page)},
		"limit":  {strconv.Itoa(pidanPageSize)},
	}
	if categoryID != "" && categoryID != "all" {
		query.Set("kind", categoryID)
	}
	return p.pidanCatalogPage(ctx, state, definition, "/v1/browse/catalog?"+query.Encode(), page)
}

func (p *vodPlugin) pidanSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	query := url.Values{
		"q":     {keyword},
		"page":  {strconv.Itoa(page)},
		"limit": {strconv.Itoa(pidanPageSize)},
	}
	return p.pidanCatalogPage(ctx, state, definition, "/v1/browse/catalog?"+query.Encode(), page)
}

func (p *vodPlugin) pidanCatalogPage(ctx context.Context, state sourceState, definition sourceDefinition, path string, page int) (spider.PageResult[spider.MediaItem], error) {
	raw, err := p.pidanRequest(ctx, state, definition, "GET", path, nil)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	var payload struct {
		Cards      []pidanCard `json:"cards"`
		Pagination struct {
			HasMore bool `json:"has_more"`
		} `json:"pagination"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", definition.Name+" 列表数据无法解析", false, err)
	}
	items := pidanItems(definition, payload.Cards)
	total := int64((page-1)*pidanPageSize + len(items))
	if payload.Pagination.HasMore {
		total = 999999
	}
	return finishPage(items, total, page, payload.Pagination.HasMore), nil
}

func pidanMediaID(definition sourceDefinition, externalID string) (string, error) {
	prefix := definition.ID + ":"
	if !strings.HasPrefix(externalID, prefix) {
		return "", business("INVALID_ARGUMENT", "media does not belong to this source", false, nil)
	}
	id := strings.TrimSpace(strings.TrimPrefix(externalID, prefix))
	if id == "" {
		return "", business("INVALID_ARGUMENT", "invalid media id", false, nil)
	}
	return id, nil
}

func (p *vodPlugin) pidanEpisodes(ctx context.Context, state sourceState, definition sourceDefinition, id string, initial []pidanEpisode, count int) ([]pidanEpisode, error) {
	episodes := append([]pidanEpisode(nil), initial...)
	for attempt := 0; attempt < 20 && count > len(episodes); attempt++ {
		path := fmt.Sprintf("/v1/catalog/%s/episodes?limit=48&offset=%d", url.PathEscape(id), len(episodes))
		raw, err := p.pidanRequest(ctx, state, definition, "GET", path, nil)
		if err != nil {
			return nil, err
		}
		var page struct {
			Episodes   []pidanEpisode `json:"episodes"`
			Pagination struct {
				HasMore bool `json:"has_more"`
			} `json:"episode_pagination"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, business("PARSE_ERROR", definition.Name+" 剧集数据无法解析", false, err)
		}
		if len(page.Episodes) == 0 {
			break
		}
		episodes = append(episodes, page.Episodes...)
		if !page.Pagination.HasMore {
			break
		}
	}
	return episodes, nil
}

func (p *vodPlugin) pidanDetailData(ctx context.Context, state sourceState, definition sourceDefinition, id string) (pidanCatalogDetail, []pidanEpisode, error) {
	raw, err := p.pidanRequest(ctx, state, definition, "GET", "/v1/catalog/"+url.PathEscape(id), nil)
	if err != nil {
		return pidanCatalogDetail{}, nil, err
	}
	var detail pidanCatalogDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		return pidanCatalogDetail{}, nil, business("PARSE_ERROR", definition.Name+" 详情数据无法解析", false, err)
	}
	if detail.Card != nil {
		merged := *detail.Card
		if merged.Title == "" {
			merged.Title = detail.Title
		}
		if merged.PosterURL == "" {
			merged.PosterURL = detail.PosterURL
		}
		if merged.BackdropURL == "" {
			merged.BackdropURL = detail.BackdropURL
		}
		if len(merged.Genres) == 0 {
			merged.Genres = detail.Genres
		}
		if merged.ContentKind == "" {
			merged.ContentKind = detail.ContentKind
		}
		if merged.Year == 0 {
			merged.Year = detail.Year
		}
		if merged.Area == "" {
			merged.Area = detail.Area
		}
		detail.pidanCard = merged
	}
	if pidanCleanLookup(detail.Title) == "" {
		return pidanCatalogDetail{}, nil, business("NOT_FOUND", "上游没有该媒体", false, nil)
	}
	episodes, err := p.pidanEpisodes(ctx, state, definition, id, detail.Episodes, detail.EpisodeCount)
	if err != nil {
		return pidanCatalogDetail{}, nil, err
	}
	detail.Episodes = episodes
	return detail, episodes, nil
}

func pidanProviderAllowed(providerID string) bool {
	lower := strings.ToLower(strings.TrimSpace(providerID))
	return strings.HasPrefix(lower, "bytedance") || strings.HasPrefix(lower, "bytevod") || strings.HasPrefix(lower, "official")
}

func pidanEpisodeName(episode pidanEpisode, index int) string {
	name := pidanCleanLookup(firstNonEmpty(episode.Title, episode.DisplayName))
	if name == "" {
		number := int64(episode.Number)
		if number <= 0 {
			number = int64(index + 1)
		}
		name = fmt.Sprintf("第%d集", number)
	}
	return truncate(name, 512)
}

func (p *vodPlugin) pidanLineOptions(ctx context.Context, state sourceState, definition sourceDefinition, episodes []pidanEpisode) ([]pidanLineOption, error) {
	var token string
	for _, episode := range episodes {
		if value := strings.TrimSpace(episode.Token); value != "" {
			token = value
			break
		}
	}
	if token == "" {
		return nil, nil
	}
	raw, err := p.pidanRequest(ctx, state, definition, "GET", "/v1/playback/resolve/"+url.PathEscape(token)+"?view=compact", nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		LineOptions []pidanLineOption `json:"line_options"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, business("PARSE_ERROR", definition.Name+" 线路数据无法解析", false, err)
	}
	return payload.LineOptions, nil
}

func pidanGroups(definition sourceDefinition, id string, episodes []pidanEpisode, options []pidanLineOption) []spider.EpisodeGroup {
	groups := make([]spider.EpisodeGroup, 0, len(options))
	seen := make(map[string]bool, len(options))
	ordered := append([]pidanLineOption(nil), options...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Selected != ordered[j].Selected {
			return ordered[i].Selected
		}
		if ordered[i].DefaultPriority != ordered[j].DefaultPriority {
			return ordered[i].DefaultPriority
		}
		return ordered[i].PreferenceWeight > ordered[j].PreferenceWeight
	})
	for _, option := range ordered {
		providerID := strings.TrimSpace(option.ProviderID)
		if !pidanProviderAllowed(providerID) || seen[providerID] {
			continue
		}
		seen[providerID] = true
		entries := make([]spider.Episode, 0, len(episodes))
		for index, episode := range episodes {
			token := strings.TrimSpace(episode.Token)
			if token == "" {
				continue
			}
			externalID := definition.ID + ":" + token + "|" + providerID
			entries = append(entries, spider.Episode{
				ExternalID: truncate(externalID, 256),
				Index:      index + 1,
				Name:       pidanEpisodeName(episode, index),
				Resource: spider.ResourceRef{
					ID:         truncate(fmt.Sprintf("pidan-%s-%d-%s", definition.ID, index+1, providerID), 256),
					Kind:       "spider_play_id",
					ExternalID: truncate(externalID, 256),
				},
			})
		}
		if len(entries) == 0 {
			continue
		}
		groups = append(groups, spider.EpisodeGroup{
			ExternalID: truncate(definition.ID+":"+id+":"+providerID, 256),
			Name:       truncate(firstNonEmpty(pidanCleanLookup(option.Label), providerID), 128),
			Episodes:   entries,
		})
	}
	return groups
}

func pidanCredits(values []string, role string) []spider.Credit {
	credits := make([]spider.Credit, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		name := truncate(pidanCleanLookup(value), 128)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		credits = append(credits, spider.Credit{Name: name, Role: role})
	}
	return credits
}

func pidanDetailMedia(definition sourceDefinition, detail pidanCatalogDetail) spider.MediaItem {
	title := pidanCleanLookup(firstNonEmpty(detail.Title, detail.NormalizedTitle))
	item := spider.MediaItem{
		ExternalID: definition.ID + ":" + strings.TrimSpace(detail.ID),
		Title:      truncate(title, 512),
		Subtitle:   truncate(pidanCleanLookup(firstNonEmpty(detail.EpisodeProgressText, detail.UpdateStatus, detail.Remarks, detail.Badge)), 256),
		Kind:       pidanKind(detail.ContentKind),
		CoverURL:   pidanCover(definition, detail.pidanCard),
		Summary:    truncate(pidanCleanLookup(detail.Description), 16384),
	}
	year := int64(detail.Year)
	if year >= 1900 && year <= 2100 {
		value := int(year)
		item.Year = &value
	}
	if area := pidanCleanLookup(detail.Area); area != "" {
		item.Area = []string{truncate(area, 64)}
	}
	for _, genre := range detail.Genres {
		if cleaned := pidanCleanLookup(genre); cleaned != "" {
			item.Genres = append(item.Genres, truncate(cleaned, 64))
		}
	}
	return item
}

func (p *vodPlugin) pidanDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	id, err := pidanMediaID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	detail, episodes, err := p.pidanDetailData(ctx, state, definition, id)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	item := pidanDetailMedia(definition, detail)
	if item.Title == "" {
		return spider.MediaDetail{}, business("PARSE_ERROR", "上游返回了空媒体信息", false, nil)
	}
	credits := pidanCredits(detail.Directors, "导演")
	credits = append(credits, pidanCredits(detail.Actors, "演员")...)
	options, err := p.pidanLineOptions(ctx, state, definition, episodes)
	if err != nil {
		options = nil
	}
	description := pidanCleanLookup(firstNonEmpty(detail.Description, detail.Summary))
	return spider.MediaDetail{
		Media:         item,
		Description:   truncate(description, 16384),
		Credits:       credits,
		Genres:        item.Genres,
		EpisodeGroups: pidanGroups(definition, id, episodes, options),
	}, nil
}

func (p *vodPlugin) pidanPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	id, err := pidanMediaID(definition, mediaExternalID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	detail, episodes, err := p.pidanDetailData(ctx, state, definition, id)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	_ = detail
	options, err := p.pidanLineOptions(ctx, state, definition, episodes)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	groups := pidanGroups(definition, id, episodes, options)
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

func (p *vodPlugin) pidanResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
	if ref.Kind != "spider_play_id" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "不支持的资源类型", false, nil)
	}
	rawID := firstNonEmpty(ref.ExternalID, ref.ID)
	prefix := definition.ID + ":"
	if !strings.HasPrefix(rawID, prefix) {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "资源不属于当前源", false, nil)
	}
	body := strings.TrimPrefix(rawID, prefix)
	separator := strings.LastIndex(body, "|")
	if separator <= 0 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	token := strings.TrimSpace(body[:separator])
	providerID := strings.TrimSpace(body[separator+1:])
	if token == "" || providerID == "" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	raw, err := p.pidanRequest(ctx, state, definition, "GET", "/v1/playback/resolve/"+url.PathEscape(token)+"?view=compact", nil)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	var resolvePayload struct {
		LineOptions []pidanLineOption `json:"line_options"`
	}
	if err := json.Unmarshal(raw, &resolvePayload); err != nil {
		return spider.ResolveResult{}, business("PARSE_ERROR", definition.Name+" 线路数据无法解析", false, err)
	}
	lineURL := ""
	for _, option := range resolvePayload.LineOptions {
		if strings.TrimSpace(option.ProviderID) == providerID {
			lineURL = strings.TrimSpace(option.URL)
			break
		}
	}
	if lineURL == "" {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该线路没有可用地址", false, nil)
	}
	if strings.HasPrefix(lineURL, "resolve://") {
		ticket := strings.TrimPrefix(lineURL, "resolve://")
		payloadBody := `{"ticket":` + huashuQuoteJSON(ticket) + `}`
		lineRaw, err := p.pidanRequest(ctx, state, definition, "POST", "/v1/playback/resolve-line?view=compact", []byte(payloadBody))
		if err != nil {
			return spider.ResolveResult{}, err
		}
		var linePayload struct {
			Line *struct {
				URL     string `json:"url"`
				URLKind string `json:"url_kind"`
			} `json:"line"`
		}
		if err := json.Unmarshal(lineRaw, &linePayload); err != nil {
			return spider.ResolveResult{}, business("PARSE_ERROR", definition.Name+" 播放地址无法解析", false, err)
		}
		if linePayload.Line == nil {
			return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该线路没有返回播放地址", false, nil)
		}
		lineURL = strings.TrimSpace(linePayload.Line.URL)
		return pidanCandidate(ctx, state, ref, lineURL, linePayload.Line.URLKind)
	}
	return pidanCandidate(ctx, state, ref, lineURL, "")
}

func pidanCandidate(ctx context.Context, state sourceState, ref spider.ResourceRef, rawURL, urlKind string) (spider.ResolveResult, error) {
	lineURL := strings.TrimSpace(rawURL)
	if lineURL == "" {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该线路没有返回播放地址", false, nil)
	}
	if !strings.HasPrefix(lineURL, "http://") && !strings.HasPrefix(lineURL, "https://") {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该线路没有可播放的视频直链", false, nil)
	}
	protocolName, container, mimeType, ok := pidanMediaType(lineURL, urlKind)
	if !ok {
		protocolName, container, mimeType, ok = pidanSniffMediaType(ctx, lineURL, state)
	}
	if !ok {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "不支持的视频格式", false, nil)
	}
	return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
		ID:        truncate(firstNonEmpty(ref.ID, "pidan-candidate"), 256),
		Protocol:  protocolName,
		Delivery:  "direct",
		URL:       lineURL,
		Headers:   map[string]string{"User-Agent": firstNonEmpty(state.userAgent, pidanUserAgent)},
		MIMEType:  mimeType,
		Container: container,
	}}), nil
}

func pidanSniffMediaType(ctx context.Context, rawURL string, state sourceState) (protocolName, container, mimeType string, ok bool) {
	response, err := rawHTTPRequest(ctx, "GET", rawURL, map[string]string{
		"User-Agent": firstNonEmpty(state.userAgent, pidanUserAgent),
		"Range":      "bytes=0-63",
	}, nil, state.timeoutMs)
	if err != nil || response.Status < 200 || response.Status >= 300 {
		return "", "", "", false
	}
	body := response.Body
	switch {
	case bytes.HasPrefix(body, []byte("#EXTM3U")):
		return "hls", "m3u8", "application/vnd.apple.mpegurl", true
	case len(body) >= 8 && bytes.Equal(body[4:8], []byte("ftyp")):
		return "progressive", "mp4", "video/mp4", true
	case bytes.HasPrefix(body, []byte("FLV")):
		return "progressive", "flv", "video/x-flv", true
	case len(body) >= 4 && bytes.Equal(body[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return "progressive", "mkv", "video/x-matroska", true
	}
	return "", "", "", false
}

func pidanMediaType(rawURL, urlKind string) (protocolName, container, mimeType string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(urlKind)) {
	case "m3u8", "hls":
		return "hls", "m3u8", "application/vnd.apple.mpegurl", true
	case "mp4":
		return "progressive", "mp4", "video/mp4", true
	case "flv":
		return "progressive", "flv", "video/x-flv", true
	case "mkv":
		return "progressive", "mkv", "video/x-matroska", true
	}
	return directMediaType(rawURL)
}
