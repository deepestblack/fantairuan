package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

var (
	metaTagPattern = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	h1Pattern      = regexp.MustCompile(`(?is)<h1\b[^>]*>(.*?)</h1>`)
	imgTagPattern  = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	anchorPattern  = regexp.MustCompile(`(?is)<a\b[^>]*>`)
)

type playEntry struct {
	number  int
	name    string
	pageURL string
}

func attrValue(tag, name string) string {
	lowerTag := strings.ToLower(tag)
	lowerName := strings.ToLower(name)
	for offset := 0; offset < len(lowerTag); {
		index := strings.Index(lowerTag[offset:], lowerName)
		if index < 0 {
			return ""
		}
		position := offset + index
		afterName := position + len(lowerName)
		beforeOK := position == 0 || !isAttrNameChar(lowerTag[position-1])
		cursor := afterName
		for cursor < len(lowerTag) && isHTMLSpace(lowerTag[cursor]) {
			cursor++
		}
		if !beforeOK || cursor >= len(lowerTag) || lowerTag[cursor] != '=' {
			offset = afterName
			continue
		}
		cursor++
		for cursor < len(lowerTag) && isHTMLSpace(lowerTag[cursor]) {
			cursor++
		}
		if cursor >= len(tag) {
			return ""
		}
		quote := tag[cursor]
		if quote == '"' || quote == '\'' {
			cursor++
			end := strings.IndexByte(tag[cursor:], quote)
			if end < 0 {
				return ""
			}
			return html.UnescapeString(tag[cursor : cursor+end])
		}
		end := cursor
		for end < len(tag) && !isHTMLSpace(tag[end]) && tag[end] != '>' {
			end++
		}
		return html.UnescapeString(tag[cursor:end])
	}
	return ""
}

func isAttrNameChar(char byte) bool {
	return (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
		(char >= '0' && char <= '9') || char == '-' || char == '_' || char == ':'
}

func isHTMLSpace(char byte) bool {
	return char == ' ' || char == '\t' || char == '\n' || char == '\r' || char == '\f'
}

func metaContent(body []byte, attribute, expected string) string {
	for _, tag := range metaTagPattern.FindAllString(string(body), -1) {
		if strings.EqualFold(attrValue(tag, attribute), expected) {
			return attrValue(tag, "content")
		}
	}
	return ""
}

func cleanHeading(value string) string {
	value = cleanText(value)
	value = strings.TrimSpace(strings.TrimLeft(value, "#"))
	return value
}

func firstHeadingText(body []byte) string {
	for _, match := range h1Pattern.FindAllStringSubmatch(string(body), -1) {
		if text := cleanHeading(match[1]); text != "" {
			return text
		}
	}
	return ""
}

func lastHeadingText(body []byte) string {
	matches := h1Pattern.FindAllStringSubmatch(string(body), -1)
	for index := len(matches) - 1; index >= 0; index-- {
		if text := cleanHeading(matches[index][1]); text != "" {
			return text
		}
	}
	return ""
}

func absoluteImage(base, raw string) string {
	raw = html.UnescapeString(strings.TrimSpace(raw))
	if resolved := imageURL(raw); resolved != "" {
		return resolved
	}
	return imageURL(absoluteURL(base, raw))
}

func proxiedImage(base, raw string) string {
	raw = html.UnescapeString(strings.TrimSpace(raw))
	if raw == "" {
		return ""
	}
	if parsed, err := url.Parse(raw); err == nil && strings.HasSuffix(strings.ToLower(parsed.Path), ".php") {
		if target := parsed.Query().Get("url"); target != "" {
			raw = target
		}
	}
	return absoluteImage(base, raw)
}

func kindFromText(value string) spider.MediaKind {
	switch {
	case strings.Contains(value, "动漫"), strings.Contains(value, "动画"):
		return spider.MediaKindAnime
	case strings.Contains(value, "综艺"):
		return spider.MediaKindVariety
	case strings.Contains(value, "纪录"), strings.Contains(value, "记录"):
		return spider.MediaKindDocumentary
	case strings.Contains(value, "剧"):
		return spider.MediaKindSeries
	case strings.Contains(value, "电影"), strings.Contains(value, "片"):
		return spider.MediaKindMovie
	default:
		return spider.MediaKindOther
	}
}

func parseSourceExternalID(definition sourceDefinition, raw string) (string, error) {
	prefix := definition.ID + ":"
	if !strings.HasPrefix(raw, prefix) {
		return "", business("INVALID_ARGUMENT", "media does not belong to this source", false, nil)
	}
	id := strings.TrimSpace(strings.TrimPrefix(raw, prefix))
	if id == "" {
		return "", business("INVALID_ARGUMENT", "media id is required", false, nil)
	}
	return id, nil
}

func digitsOnly(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func sniffEpisode(definition sourceDefinition, mediaKey, lineKey string, index int, name, pageURL string) spider.Episode {
	resourceID := truncate(fmt.Sprintf("sniff-%s-%s-%s-%d", definition.ID, mediaKey, lineKey, index), 256)
	return spider.Episode{
		ExternalID: truncate(fmt.Sprintf("%s:%s:%s:%d", definition.ID, mediaKey, lineKey, index), 256),
		Index:      index,
		Name:       truncate(cleanText(name), 512),
		Resource: spider.ResourceRef{
			ID:   resourceID,
			Kind: "sniff_page",
			URI:  pageURL,
		},
	}
}

func appendSniffGroup(groups []spider.EpisodeGroup, definition sourceDefinition, mediaKey, lineKey, lineName string, episodes []spider.Episode) []spider.EpisodeGroup {
	if len(episodes) == 0 {
		return groups
	}
	if strings.TrimSpace(lineName) == "" {
		lineName = "线路 " + lineKey
	}
	return append(groups, spider.EpisodeGroup{
		ExternalID: truncate(fmt.Sprintf("%s:%s:%s", definition.ID, mediaKey, lineKey), 256),
		Name:       truncate(cleanText(lineName), 128),
		Episodes:   episodes,
	})
}

func containsPageLink(body []byte, nextPage int) bool {
	needle := strconv.Itoa(nextPage)
	for _, tag := range anchorPattern.FindAllString(string(body), -1) {
		href := attrValue(tag, "href")
		if href == "" || href == "#" || strings.HasPrefix(strings.ToLower(href), "javascript:") {
			continue
		}
		if strings.Contains(href, "page="+needle) || strings.Contains(href, "-"+needle+".html") || strings.Contains(href, "/"+needle+".html") {
			return true
		}
	}
	return false
}

var (
	seedMovieLinkPattern = regexp.MustCompile(`href="/movies/(\d+)/"`)
	seedImageAnchor      = regexp.MustCompile(`(?is)<a\b[^>]*class="image"[^>]*>`)
	seedInfoLinePattern  = regexp.MustCompile(`(?is)<li\b[^>]*>([\s\S]*?)</li>`)
	seedTypeBlockPattern = regexp.MustCompile(`(?is)类型:\s*([\s\S]*?)</li>`)
	seedTypeLinkPattern  = regexp.MustCompile(`(?is)<a\b[^>]*title="([^"]+)"[^>]*>`)
	seedNextPattern      = regexp.MustCompile(`(?is)<span[^>]*class="next"[^>]*>\s*<a[^>]*href="([^"]+)"`)
	seedLinkStartAnchor  = regexp.MustCompile(`(?is)<a\b[^>]*href="[^"]*link_start[^"]*"[^>]*>`)
	seedPanLinkPattern   = regexp.MustCompile(`(?i)var\s+panLink\s*=\s*["']([^"']+)["']`)
)

func (p *vodPlugin) seedHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	body, err := p.htmlGet(ctx, state, seedBaseURL+"/", nil, isCloudflareChallenge)
	if err != nil {
		return spider.HomeResult{}, err
	}
	items := parseSeedList(definition, body)
	sections := make([]spider.HomeSection, 0, 2)
	if len(items) > 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-latest", definition.Name+" · 最新", spider.HomeSectionTypeMediaList, items))
	}
	if categories := definition.spiderCategories(); len(categories) > 0 {
		sections = append(sections, spider.NewCategorySection(definition.ID+"-categories", definition.Name+" · 分类", categories))
	}
	if len(sections) == 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-latest", definition.Name+" · 最新", spider.HomeSectionTypeMediaList, []spider.MediaItem{}))
	}
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) seedCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	target := seedBaseURL + "/categories/" + categoryID + "/movies/"
	if page > 1 {
		target += "?page=" + strconv.Itoa(page)
	}
	body, err := p.htmlGet(ctx, state, target, nil, isCloudflareChallenge)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items := parseSeedList(definition, body)
	hasMore := seedNextPattern.Match(body)
	return finishPage(items, -1, page, hasMore), nil
}

func (p *vodPlugin) seedSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	target := seedBaseURL + "/s/" + url.PathEscape(keyword) + "/"
	if page > 1 {
		target += "?page=" + strconv.Itoa(page)
	}
	body, err := p.htmlGet(ctx, state, target, nil, isCloudflareChallenge)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items := parseSeedList(definition, body)
	hasMore := seedNextPattern.Match(body)
	return finishPage(items, -1, page, hasMore), nil
}

func parseSeedList(definition sourceDefinition, body []byte) []spider.MediaItem {
	chunks := strings.Split(string(body), `<div class="cover">`)
	items := make([]spider.MediaItem, 0, len(chunks))
	seen := make(map[string]bool)
	for _, chunk := range chunks[1:] {
		link := seedMovieLinkPattern.FindStringSubmatch(chunk)
		if link == nil || seen[link[1]] {
			continue
		}
		title := ""
		if anchor := seedImageAnchor.FindString(chunk); anchor != "" {
			title = cleanText(attrValue(anchor, "title"))
		}
		if title == "" {
			if matched := h1Pattern.FindStringSubmatch(chunk); matched != nil {
				title = cleanHeading(matched[1])
			}
		}
		if title == "" {
			continue
		}
		seen[link[1]] = true
		item := spider.MediaItem{
			ExternalID: definition.ID + ":" + link[1],
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
			Summary:    "",
		}
		if imageTag := imgTagPattern.FindString(chunk); imageTag != "" {
			rawImage := firstNonEmpty(attrValue(imageTag, "src"), attrValue(imageTag, "data-src"))
			item.CoverURL = proxiedImage(seedBaseURL, rawImage)
		}
		genres := make([]string, 0, 4)
		if typeBlock := seedTypeBlockPattern.FindStringSubmatch(chunk); typeBlock != nil {
			for _, matched := range seedTypeLinkPattern.FindAllStringSubmatch(typeBlock[1], -1) {
				genres = append(genres, matched[1])
			}
		}
		item.Genres = cleanGenres(genres...)
		for _, line := range seedInfoLinePattern.FindAllStringSubmatch(chunk, -1) {
			text := cleanText(line[1])
			if text == "" || strings.HasPrefix(text, "#") || strings.Contains(text, "类型:") || strings.Contains(text, "豆瓣评分") {
				continue
			}
			fields := strings.Split(text, "/")
			if len(fields) < 2 {
				continue
			}
			yearText := strings.TrimSpace(fields[0])
			if year, err := strconv.Atoi(yearText); err == nil && year >= 1900 && year <= 2100 {
				item.Year = &year
			}
			category := strings.TrimSpace(fields[1])
			area := ""
			if len(fields) > 2 {
				area = strings.TrimSpace(fields[2])
			}
			item.Subtitle = truncate(strings.Trim(strings.Join([]string{category, area}, " · "), " ·"), 256)
			if area != "" {
				item.Area = []string{truncate(area, 64)}
			}
			item.Kind = kindFromText(category)
			break
		}
		items = append(items, item)
	}
	return items
}

func (p *vodPlugin) seedDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	id, err := parseSourceExternalID(definition, externalID)
	if err != nil || !digitsOnly(id) {
		return spider.MediaDetail{}, business("INVALID_ARGUMENT", "invalid seed media id", false, err)
	}
	detailURL := seedBaseURL + "/movies/" + id + "/"
	body, err := p.htmlGet(ctx, state, detailURL, nil, isCloudflareChallenge)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	page := string(body)
	title := firstHeadingText(body)
	if title == "" {
		ogTitle := cleanText(metaContent(body, "property", "og:title"))
		title = strings.TrimSpace(strings.SplitN(ogTitle, " - ", 2)[0])
	}
	if title == "" {
		title = "SeedHub"
	}
	summary := cleanText(metaContent(body, "name", "description"))
	if summary == "" {
		summary = cleanText(metaContent(body, "property", "og:description"))
	}
	cover := absoluteImage(seedBaseURL, metaContent(body, "property", "og:image"))
	if cover == "" {
		if imageTag := imgTagPattern.FindString(page); imageTag != "" {
			cover = proxiedImage(seedBaseURL, firstNonEmpty(attrValue(imageTag, "src"), attrValue(imageTag, "data-src")))
		}
	}
	genres := make([]string, 0, 4)
	if typeBlock := seedTypeBlockPattern.FindStringSubmatch(page); typeBlock != nil {
		for _, matched := range seedTypeLinkPattern.FindAllStringSubmatch(typeBlock[1], -1) {
			genres = append(genres, matched[1])
		}
	}
	genres = cleanGenres(genres...)

	groups := make([]netdiskGroup, 0, 8)
	seen := make(map[string]bool)
	seenSeeds := make(map[string]bool)
	requests := 0
	for _, anchor := range seedLinkStartAnchor.FindAllString(page, -1) {
		if len(groups) >= 20 || requests >= 24 {
			break
		}
		href := attrValue(anchor, "href")
		if href == "" {
			continue
		}
		linkURL := absoluteURL(seedBaseURL, href)
		if linkURL == "" || seenSeeds[linkURL] {
			continue
		}
		seenSeeds[linkURL] = true
		requests++
		linkBody, linkErr := p.htmlGet(ctx, state, linkURL, map[string]string{"Referer": detailURL}, isCloudflareChallenge)
		if linkErr != nil {
			var businessErr *spider.BusinessError
			if errors.As(linkErr, &businessErr) {
				switch businessErr.DomainCode {
				case "CAPTCHA_REQUIRED", "RATE_LIMITED", "TIMEOUT":
					return spider.MediaDetail{}, linkErr
				}
			}
			if ctx.Err() != nil {
				return spider.MediaDetail{}, linkErr
			}
			continue
		}
		pan := seedPanLinkPattern.FindSubmatch(linkBody)
		if pan == nil {
			continue
		}
		shareURL := html.UnescapeString(strings.TrimSpace(string(pan[1])))
		provider, ok := netdiskProviderFromURL(shareURL)
		if !ok || !shareCapableProvider(provider) || !validShareLink(shareURL) {
			continue
		}
		key := provider + "|" + shareURL
		if seen[key] {
			continue
		}
		seen[key] = true
		name := firstNonEmpty(cleanText(attrValue(anchor, "title")), title)
		groups = append(groups, netdiskGroup{
			Title: name,
			Cover: cover,
			Link: netdiskLink{
				Provider: provider,
				URL:      shareURL,
				Password: sharePassword(shareURL),
			},
		})
	}
	episodeGroups := netdiskResolveGroups(ctx, groups, "", state.timeoutMs)
	if episodeGroups == nil {
		episodeGroups = []spider.EpisodeGroup{}
	}
	kind := kindFromText(strings.Join(genres, " "))
	return spider.MediaDetail{
		Media: spider.MediaItem{
			ExternalID: externalID,
			Title:      truncate(title, 512),
			Kind:       kind,
			CoverURL:   cover,
			Summary:    truncate(summary, 16384),
			Genres:     genres,
		},
		Description:   truncate(summary, 16384),
		Genres:        genres,
		EpisodeGroups: episodeGroups,
	}, nil
}

var (
	hanjuCardSplit   = regexp.MustCompile(`(?is)<div\s+class="module-item(?:\s[^"]*)?">`)
	hanjuCardLink    = regexp.MustCompile(`(?i)href="/hanxiaoquan/(\d+)\.html"`)
	hanjuCaption     = regexp.MustCompile(`(?is)<div class="module-item-caption">([\s\S]*?)</div>`)
	hanjuSpan        = regexp.MustCompile(`(?is)<span[^>]*>([^<]*)</span>`)
	hanjuTextPattern = regexp.MustCompile(`(?is)<div class="module-item-style video-text">([\s\S]*?)</div>`)
	hanjuPlayLink    = regexp.MustCompile(`(?is)<a\b[^>]*href="(/play/(\d+)-(\d+)-(\d+)\.html)"[^>]*>([\s\S]*?)</a>`)
)

func hanjuChallenge(response rawHTTPResponse) bool {
	return isCloudflareChallenge(response) || isHanjuChallenge(response)
}

func (p *vodPlugin) hanjuHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	body, err := p.htmlGet(ctx, state, hanjuBaseURL+"/", nil, hanjuChallenge)
	if err != nil {
		return spider.HomeResult{}, err
	}
	items := parseHanjuList(definition, body)
	sections := make([]spider.HomeSection, 0, 2)
	if len(items) > 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-latest", definition.Name+" · 最新", spider.HomeSectionTypeMediaList, items))
	}
	if categories := definition.spiderCategories(); len(categories) > 0 {
		sections = append(sections, spider.NewCategorySection(definition.ID+"-categories", definition.Name+" · 分类", categories))
	}
	if len(sections) == 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-latest", definition.Name+" · 最新", spider.HomeSectionTypeMediaList, []spider.MediaItem{}))
	}
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) hanjuCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	target := hanjuBaseURL + "/hxq/" + categoryID + ".html"
	if page > 1 {
		target = hanjuBaseURL + "/hxq/" + categoryID + "-" + strconv.Itoa(page) + ".html"
	}
	body, err := p.htmlGet(ctx, state, target, nil, hanjuChallenge)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items := parseHanjuList(definition, body)
	marker := "/hxq/" + categoryID + "-" + strconv.Itoa(page+1) + ".html"
	hasMore := strings.Contains(string(body), marker)
	return finishPage(items, -1, page, hasMore), nil
}

func (p *vodPlugin) hanjuSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	query := url.Values{"searchword": {keyword}}
	if page > 1 {
		query.Set("page", strconv.Itoa(page))
	}
	body, err := p.htmlGet(ctx, state, hanjuBaseURL+"/search.php?"+query.Encode(), nil, hanjuChallenge)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items := parseHanjuList(definition, body)
	hasMore := containsPageLink(body, page+1)
	return finishPage(items, -1, page, hasMore), nil
}

func parseHanjuList(definition sourceDefinition, body []byte) []spider.MediaItem {
	chunks := hanjuCardSplit.Split(string(body), -1)
	items := make([]spider.MediaItem, 0, len(chunks))
	seen := make(map[string]bool)
	for _, chunk := range chunks[1:] {
		link := hanjuCardLink.FindStringSubmatch(chunk)
		if link == nil || seen[link[1]] {
			continue
		}
		title := ""
		for _, anchor := range anchorPattern.FindAllString(chunk, -1) {
			if strings.Contains(attrValue(anchor, "href"), "/hanxiaoquan/"+link[1]+".html") {
				title = cleanText(attrValue(anchor, "title"))
				if title != "" {
					break
				}
			}
		}
		if title == "" {
			continue
		}
		seen[link[1]] = true
		item := spider.MediaItem{
			ExternalID: definition.ID + ":" + link[1],
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
		}
		if imageTag := imgTagPattern.FindString(chunk); imageTag != "" {
			raw := firstNonEmpty(attrValue(imageTag, "data-src"), attrValue(imageTag, "src"))
			item.CoverURL = proxiedImage(hanjuBaseURL, raw)
		}
		if caption := hanjuCaption.FindStringSubmatch(chunk); caption != nil {
			spans := hanjuSpan.FindAllStringSubmatch(caption[1], -1)
			if len(spans) > 0 {
				if year, err := strconv.Atoi(strings.TrimSpace(spans[0][1])); err == nil && year >= 1900 && year <= 2100 {
					item.Year = &year
				}
			}
			if len(spans) > 2 {
				category := cleanText(spans[2][1])
				item.Subtitle = truncate(category, 256)
				item.Genres = cleanGenres(category)
				item.Kind = kindFromText(category)
			}
		}
		if summary := hanjuTextPattern.FindStringSubmatch(chunk); summary != nil {
			item.Summary = truncate(cleanText(summary[1]), 16384)
		}
		items = append(items, item)
	}
	return items
}

func (p *vodPlugin) hanjuDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	id, err := parseSourceExternalID(definition, externalID)
	if err != nil || !digitsOnly(id) {
		return spider.MediaDetail{}, business("INVALID_ARGUMENT", "invalid hanju media id", false, err)
	}
	body, err := p.htmlGet(ctx, state, hanjuBaseURL+"/hanxiaoquan/"+id+".html", nil, hanjuChallenge)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	page := string(body)
	title := ""
	if matched := regexp.MustCompile(`(?is)<h1[^>]*class="[^"]*page-title[^"]*"[^>]*>([\s\S]*?)</h1>`).FindStringSubmatch(page); matched != nil {
		title = cleanHeading(matched[1])
	}
	if title == "" {
		title = firstHeadingText(body)
	}
	if title == "" {
		title = cleanText(metaContent(body, "property", "og:title"))
	}
	summary := cleanText(metaContent(body, "name", "description"))
	if summary == "" {
		summary = cleanText(metaContent(body, "property", "og:description"))
	}
	cover := absoluteImage(hanjuBaseURL, metaContent(body, "property", "og:image"))
	if cover == "" {
		if imageTag := imgTagPattern.FindString(page); imageTag != "" {
			cover = proxiedImage(hanjuBaseURL, firstNonEmpty(attrValue(imageTag, "data-src"), attrValue(imageTag, "src")))
		}
	}
	type lineState struct {
		key     string
		entries []playEntry
		seen    map[string]bool
	}
	lines := make([]*lineState, 0, 4)
	lineIndex := make(map[string]int)
	for _, matched := range hanjuPlayLink.FindAllStringSubmatch(page, -1) {
		pageURL := absoluteURL(hanjuBaseURL, matched[1])
		if pageURL == "" {
			continue
		}
		lineKey := matched[3]
		epKey := matched[4]
		episodeNumber, _ := strconv.Atoi(epKey)
		position, ok := lineIndex[lineKey]
		if !ok {
			position = len(lines)
			lineIndex[lineKey] = position
			lines = append(lines, &lineState{key: lineKey, seen: make(map[string]bool)})
		}
		episodeName := firstNonEmpty(cleanText(attrValue(matched[0], "title")), cleanText(matched[5]))
		if episodeName == "" {
			episodeName = "第" + epKey + "集"
		}
		line := lines[position]
		if line.seen[pageURL] {
			continue
		}
		line.seen[pageURL] = true
		line.entries = append(line.entries, playEntry{number: episodeNumber, name: episodeName, pageURL: pageURL})
	}
	groups := make([]spider.EpisodeGroup, 0, len(lines))
	for index, line := range lines {
		sort.SliceStable(line.entries, func(i, j int) bool { return line.entries[i].number < line.entries[j].number })
		episodes := make([]spider.Episode, 0, len(line.entries))
		for entryIndex, entry := range line.entries {
			episodes = append(episodes, sniffEpisode(definition, id, line.key, entryIndex+1, entry.name, entry.pageURL))
		}
		groups = appendSniffGroup(groups, definition, id, line.key, fmt.Sprintf("线路 %d", index+1), episodes)
	}
	if groups == nil {
		groups = []spider.EpisodeGroup{}
	}
	genres := []string{}
	return spider.MediaDetail{
		Media: spider.MediaItem{
			ExternalID: externalID,
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
			CoverURL:   cover,
			Summary:    truncate(summary, 16384),
		},
		Description:   truncate(summary, 16384),
		Genres:        genres,
		EpisodeGroups: groups,
	}, nil
}

var (
	biteCardAnchor  = regexp.MustCompile(`(?is)<a\b[^>]*class="block"[^>]*?(?:[^>"']|"[^"]*"|'[^']*')*>[\s\S]*?</a>`)
	biteHeading     = regexp.MustCompile(`(?is)<h3[^>]*>([\s\S]*?)</h3>`)
	biteLineName    = regexp.MustCompile(`(?is)lineName\s*:\s*['"]([^'"]*)['"]`)
	biteEpisodeLink = regexp.MustCompile(`(?is)<a\b((?:[^>"']|"[^"]*"|'[^']*')*class="[^"]*episode-link[^"]*"(?:[^>"']|"[^"]*"|'[^']*')*)>([\s\S]*?)</a>`)
)

func (p *vodPlugin) biteHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	body, err := p.htmlGet(ctx, state, biteBaseURL+"/", nil, isCloudflareChallenge)
	if err != nil {
		return spider.HomeResult{}, err
	}
	items := parseBiteList(definition, body)
	sections := make([]spider.HomeSection, 0, 2)
	if len(items) > 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-latest", definition.Name+" · 最新", spider.HomeSectionTypeMediaList, items))
	}
	if categories := definition.spiderCategories(); len(categories) > 0 {
		sections = append(sections, spider.NewCategorySection(definition.ID+"-categories", definition.Name+" · 分类", categories))
	}
	if len(sections) == 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-latest", definition.Name+" · 最新", spider.HomeSectionTypeMediaList, []spider.MediaItem{}))
	}
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) biteCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	target := biteBaseURL + categoryID
	if page > 1 {
		target += "?page=" + strconv.Itoa(page)
	}
	body, err := p.htmlGet(ctx, state, target, nil, isCloudflareChallenge)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items := parseBiteList(definition, body)
	hasMore := containsPageLink(body, page+1)
	return finishPage(items, -1, page, hasMore), nil
}

func (p *vodPlugin) biteSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	query := url.Values{"q": {keyword}}
	if page > 1 {
		query.Set("page", strconv.Itoa(page))
	}
	body, err := p.htmlGet(ctx, state, biteBaseURL+"/search?"+query.Encode(), nil, isCloudflareChallenge)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items := parseBiteList(definition, body)
	hasMore := containsPageLink(body, page+1)
	return finishPage(items, -1, page, hasMore), nil
}

func parseBiteList(definition sourceDefinition, body []byte) []spider.MediaItem {
	items := make([]spider.MediaItem, 0, 24)
	seen := make(map[string]bool)
	for _, card := range biteCardAnchor.FindAllString(string(body), -1) {
		href := attrValue(card, "href")
		if !strings.HasPrefix(href, "/play/") {
			continue
		}
		slug := strings.TrimPrefix(href, "/play/")
		if slug == "" || seen[slug] {
			continue
		}
		title := ""
		for _, tag := range regexp.MustCompile(`(?is)<[a-z][^>]*>`).FindAllString(card, -1) {
			if value := cleanText(attrValue(tag, "data-title")); value != "" {
				title = value
				break
			}
		}
		if title == "" {
			if matched := biteHeading.FindStringSubmatch(card); matched != nil {
				title = cleanText(matched[1])
			}
		}
		imageTag := imgTagPattern.FindString(card)
		if title == "" && imageTag != "" {
			title = cleanText(attrValue(imageTag, "alt"))
		}
		if title == "" {
			continue
		}
		seen[slug] = true
		item := spider.MediaItem{
			ExternalID: definition.ID + ":" + slug,
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
		}
		if imageTag != "" {
			item.CoverURL = proxiedImage(biteBaseURL, firstNonEmpty(attrValue(imageTag, "src"), attrValue(imageTag, "data-src")))
		}
		for _, tag := range regexp.MustCompile(`(?is)<[a-z][^>]*>`).FindAllString(card, -1) {
			if subtitle := cleanText(attrValue(tag, "data-subtitle")); subtitle != "" {
				item.Subtitle = truncate(subtitle, 256)
				break
			}
		}
		for _, tag := range regexp.MustCompile(`(?is)<[a-z][^>]*>`).FindAllString(card, -1) {
			if info := cleanText(attrValue(tag, "data-info")); info != "" {
				item.Summary = truncate(info, 16384)
				break
			}
		}
		for _, tag := range regexp.MustCompile(`(?is)<[a-z][^>]*>`).FindAllString(card, -1) {
			if ratingText := attrValue(tag, "data-rating"); ratingText != "" {
				if rating, err := strconv.ParseFloat(ratingText, 64); err == nil && rating > 0 {
					value := rating
					item.Rating = &value
				}
				break
			}
		}
		items = append(items, item)
	}
	return items
}

func (p *vodPlugin) biteDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	slug, err := parseSourceExternalID(definition, externalID)
	if err != nil || slug == "" || strings.ContainsAny(slug, "/?#") {
		return spider.MediaDetail{}, business("INVALID_ARGUMENT", "invalid bite media id", false, err)
	}
	body, err := p.htmlGet(ctx, state, biteBaseURL+"/play/"+slug, nil, isCloudflareChallenge)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	page := string(body)
	title := cleanText(metaContent(body, "property", "og:title"))
	if cut := strings.Index(title, " - "); cut > 0 {
		title = strings.TrimSpace(title[:cut])
	}
	if title == "" {
		title = firstHeadingText(body)
	}
	if title == "" {
		title = slug
	}
	summary := cleanText(metaContent(body, "name", "description"))
	if summary == "" {
		summary = cleanText(metaContent(body, "property", "og:description"))
	}
	cover := absoluteImage(biteBaseURL, metaContent(body, "property", "og:image"))
	lineNames := make([]string, 0, 4)
	for _, matched := range biteLineName.FindAllStringSubmatch(page, -1) {
		lineNames = append(lineNames, cleanText(matched[1]))
	}
	type lineState struct {
		key      string
		index    int
		episodes []spider.Episode
		seen     map[string]bool
	}
	lines := make([]*lineState, 0, 4)
	lineIndex := make(map[string]int)
	for _, matched := range biteEpisodeLink.FindAllStringSubmatch(page, -1) {
		tag := "<a " + matched[1] + ">"
		lineKey := firstNonEmpty(attrValue(tag, "data-line"), "1")
		epKey := attrValue(tag, "data-episode")
		href := attrValue(tag, "href")
		if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(strings.ToLower(href), "javascript:") {
			dataID := attrValue(tag, "dataid")
			if dataID != "" {
				href = "/play/" + dataID
			}
		}
		pageURL := absoluteURL(biteBaseURL, href)
		if pageURL == "" {
			continue
		}
		position, ok := lineIndex[lineKey]
		if !ok {
			position = len(lines)
			lineIndex[lineKey] = position
			number, _ := strconv.Atoi(lineKey)
			if number < 1 {
				number = position + 1
			}
			lines = append(lines, &lineState{key: lineKey, index: number, seen: make(map[string]bool)})
		}
		line := lines[position]
		if line.seen[pageURL] {
			continue
		}
		line.seen[pageURL] = true
		name := cleanText(matched[2])
		if name == "" {
			if epKey != "" {
				name = "第" + epKey + "集"
			} else {
				name = fmt.Sprintf("第%d集", len(line.episodes)+1)
			}
		}
		line.episodes = append(line.episodes, sniffEpisode(definition, slug, lineKey, len(line.episodes)+1, name, pageURL))
	}
	groups := make([]spider.EpisodeGroup, 0, len(lines))
	for index, line := range lines {
		lineName := ""
		if line.index > 0 && line.index-1 < len(lineNames) {
			lineName = lineNames[line.index-1]
		}
		if lineName == "" && index < len(lineNames) {
			lineName = lineNames[index]
		}
		if lineName == "" {
			lineName = fmt.Sprintf("线路 %d", index+1)
		}
		groups = appendSniffGroup(groups, definition, slug, line.key, lineName, line.episodes)
	}
	if groups == nil {
		groups = []spider.EpisodeGroup{}
	}
	genres := []string{}
	return spider.MediaDetail{
		Media: spider.MediaItem{
			ExternalID: externalID,
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
			CoverURL:   cover,
			Summary:    truncate(summary, 16384),
		},
		Description:   truncate(summary, 16384),
		Genres:        genres,
		EpisodeGroups: groups,
	}, nil
}
