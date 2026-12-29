package main

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	woggCatalogPageSize = 70
	woggSearchPageSize  = 40
)

var (
	woggDetailLinkPattern  = regexp.MustCompile(`href="/voddetail/(\d+)\.html"[^>]*title="([^"]+)"`)
	woggCoverPattern       = regexp.MustCompile(`data-src="([^"]+)"`)
	woggTotalPattern       = regexp.MustCompile(`mac_total"\)\.text\('(\d+)'\)`)
	woggDetailTitlePattern = regexp.MustCompile(`<h1 class="page-title">([^<]+)</h1>`)
	woggDetailSummary      = regexp.MustCompile(`<p class="sqjj_a"[^>]*>([\s\S]*?)</p>`)
	woggSharePattern       = regexp.MustCompile(`data-clipboard-text="(https?://[^"]+)"`)
	woggCaptionPattern     = regexp.MustCompile(`<div class="module-item-caption">([\s\S]*?)</div>`)
	woggCaptionSpanPattern = regexp.MustCompile(`<span[^>]*>([^<]*)</span>`)
	woggItemTextPattern    = regexp.MustCompile(`<div class="module-item-text">([\s\S]*?)</div>`)
	woggItemSummaryPattern = regexp.MustCompile(`<div class="module-item-style video-text">([\s\S]*?)</div>`)
	woggSerialPattern      = regexp.MustCompile(`class="video-serial"[^>]*>([^<]*)<`)
	woggTagLinkPattern     = regexp.MustCompile(`<a href="/vodtype/[0-9]+\.html" title="([^"]+)" class="tag-link"`)
	woggVideoClassPattern  = regexp.MustCompile(`<span class="video-class">([^<]+)</span>`)
	woggSearchSummary      = regexp.MustCompile(`<div class="video-info-item">([\s\S]*?)</div>`)
)

func woggCatalogURL(categoryID string, page int) string {
	segments := make([]string, 12)
	segments[0] = categoryID
	if page > 1 {
		segments[8] = strconv.Itoa(page)
	}
	return woggBaseURL + "/vodshow/" + strings.Join(segments, "-") + ".html"
}

func woggExternalID(definition sourceDefinition, id string) string {
	return definition.ID + ":" + id
}

func parseWoggID(definition sourceDefinition, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	prefix := definition.ID + ":"
	if !strings.HasPrefix(raw, prefix) {
		return "", business("INVALID_ARGUMENT", "invalid wogg media id", false, nil)
	}
	id := strings.TrimPrefix(raw, prefix)
	if id == "" {
		return "", business("INVALID_ARGUMENT", "invalid wogg media id", false, nil)
	}
	for _, char := range id {
		if char < '0' || char > '9' {
			return "", business("INVALID_ARGUMENT", "invalid wogg media id", false, nil)
		}
	}
	return id, nil
}

func woggImage(raw string) string {
	raw = html.UnescapeString(strings.TrimSpace(raw))
	if strings.HasPrefix(raw, "/db.php?url=") {
		if decoded, err := url.QueryUnescape(strings.TrimPrefix(raw, "/db.php?url=")); err == nil {
			raw = decoded
		}
	} else if strings.HasPrefix(raw, "/") {
		raw = woggBaseURL + raw
	}
	return coverURL(raw)
}

func (p *vodPlugin) woggHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	sections := make([]spider.HomeSection, 0, 2)
	body, err := p.htmlGet(ctx, state, woggCatalogURL("1", 1), nil, isCloudflareChallenge)
	if err == nil {
		items, _ := parseWoggCatalog(definition, body)
		if len(items) > 0 {
			sections = append(sections, spider.NewMediaSection(definition.ID+"-latest", definition.Name+" · 最新", spider.HomeSectionTypeMediaList, items))
		}
	} else {
		return spider.HomeResult{}, err
	}
	if categories := definition.spiderCategories(); len(categories) > 0 {
		sections = append(sections, spider.NewCategorySection(definition.ID+"-categories", definition.Name+" · 分类", categories))
	}
	if len(sections) == 0 {
		sections = append(sections, spider.NewMediaSection(definition.ID+"-latest", definition.Name+" · 最新", spider.HomeSectionTypeMediaList, []spider.MediaItem{}))
	}
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) woggCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if !definitionHasCategory(definition, categoryID) {
		return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
	}
	body, err := p.htmlGet(ctx, state, woggCatalogURL(categoryID, page), nil, isCloudflareChallenge)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items, total := parseWoggCatalog(definition, body)
	if total > 0 {
		return finishPage(items, total, page, int64(page*woggCatalogPageSize) < total), nil
	}
	hasMore := len(items) >= woggCatalogPageSize
	items = nonNilItems(items)
	return spider.PageResult[spider.MediaItem]{Items: items, HasMore: hasMore, NextCursor: nextPageCursor(page, hasMore)}, nil
}

func parseWoggCatalog(definition sourceDefinition, body []byte) ([]spider.MediaItem, int64) {
	chunks := strings.Split(string(body), `<div class="module-item">`)
	items := make([]spider.MediaItem, 0, len(chunks))
	seen := make(map[string]bool)
	for _, chunk := range chunks[1:] {
		link := woggDetailLinkPattern.FindStringSubmatch(chunk)
		if link == nil || seen[link[1]] {
			continue
		}
		title := cleanText(link[2])
		if title == "" {
			continue
		}
		seen[link[1]] = true
		item := spider.MediaItem{
			ExternalID: woggExternalID(definition, link[1]),
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
		}
		if image := woggCoverPattern.FindStringSubmatch(chunk); image != nil {
			item.CoverURL = woggImage(image[1])
		}
		if text := woggItemTextPattern.FindStringSubmatch(chunk); text != nil {
			item.Subtitle = truncate(cleanText(text[1]), 256)
		}
		if summary := woggItemSummaryPattern.FindStringSubmatch(chunk); summary != nil {
			item.Summary = truncate(cleanText(summary[1]), 16384)
		}
		if caption := woggCaptionPattern.FindStringSubmatch(chunk); caption != nil {
			spans := woggCaptionSpanPattern.FindAllStringSubmatch(caption[1], -1)
			if len(spans) > 0 {
				if year, err := strconv.Atoi(strings.TrimSpace(spans[0][1])); err == nil && year >= 1900 && year <= 2999 {
					item.Year = &year
				}
			}
			if len(spans) > 2 {
				item.Area = []string{truncate(cleanText(spans[2][1]), 64)}
			}
		}
		genres := make([]string, 0, 1)
		if class := woggVideoClassPattern.FindStringSubmatch(chunk); class != nil {
			genres = append(genres, class[1])
		}
		item.Genres = cleanGenres(genres...)
		items = append(items, item)
	}
	total := int64(0)
	if matched := woggTotalPattern.FindStringSubmatch(string(body)); matched != nil {
		if parsed, err := strconv.ParseInt(matched[1], 10, 64); err == nil {
			total = parsed
		}
	}
	return items, total
}

func (p *vodPlugin) woggSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	query := url.Values{"wd": {keyword}, "page": {strconv.Itoa(page)}}
	target := woggBaseURL + "/vodsearch/-------------.html?" + query.Encode()
	body, err := p.htmlGet(ctx, state, target, nil, isCloudflareChallenge)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items, total := parseWoggSearch(definition, body)
	if total > 0 {
		return finishPage(items, total, page, int64(page*woggSearchPageSize) < total), nil
	}
	hasMore := len(items) >= woggSearchPageSize
	return spider.PageResult[spider.MediaItem]{
		Items:      nonNilItems(items),
		HasMore:    hasMore,
		NextCursor: nextPageCursor(page, hasMore),
	}, nil
}

func parseWoggSearch(definition sourceDefinition, body []byte) ([]spider.MediaItem, int64) {
	chunks := strings.Split(string(body), `<div class="module-search-item">`)
	items := make([]spider.MediaItem, 0, len(chunks))
	seen := make(map[string]bool)
	for _, chunk := range chunks[1:] {
		link := woggDetailLinkPattern.FindStringSubmatch(chunk)
		if link == nil || seen[link[1]] {
			continue
		}
		title := cleanText(link[2])
		if title == "" {
			continue
		}
		seen[link[1]] = true
		item := spider.MediaItem{
			ExternalID: woggExternalID(definition, link[1]),
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
		}
		if serial := woggSerialPattern.FindStringSubmatch(chunk); serial != nil {
			item.Subtitle = truncate(cleanText(serial[1]), 256)
		}
		if image := woggCoverPattern.FindStringSubmatch(chunk); image != nil {
			item.CoverURL = woggImage(image[1])
		}
		if summary := woggSearchSummary.FindStringSubmatch(chunk); summary != nil {
			item.Summary = truncate(cleanText(summary[1]), 16384)
		}
		genres := make([]string, 0, 1)
		if tag := woggTagLinkPattern.FindStringSubmatch(chunk); tag != nil {
			genres = append(genres, tag[1])
		}
		item.Genres = cleanGenres(genres...)
		items = append(items, item)
	}
	total := int64(0)
	if matched := woggTotalPattern.FindStringSubmatch(string(body)); matched != nil {
		if parsed, err := strconv.ParseInt(matched[1], 10, 64); err == nil {
			total = parsed
		}
	}
	return items, total
}

func (p *vodPlugin) woggDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	id, err := parseWoggID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	body, err := p.htmlGet(ctx, state, woggBaseURL+"/voddetail/"+id+".html", nil, isCloudflareChallenge)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	detail, groups := parseWoggDetail(definition, body, externalID)
	detail.EpisodeGroups = netdiskResolveGroups(ctx, groups, "", state.timeoutMs)
	if detail.EpisodeGroups == nil {
		detail.EpisodeGroups = []spider.EpisodeGroup{}
	}
	return detail, nil
}

func parseWoggDetail(definition sourceDefinition, body []byte, externalID string) (spider.MediaDetail, []netdiskGroup) {
	page := string(body)
	title := "Wogg"
	if matched := woggDetailTitlePattern.FindStringSubmatch(page); matched != nil {
		if cleaned := cleanText(matched[1]); cleaned != "" {
			title = cleaned
		}
	}
	cover := ""
	if matched := woggCoverPattern.FindStringSubmatch(page); matched != nil {
		cover = woggImage(matched[1])
	}
	summary := ""
	if matched := woggDetailSummary.FindStringSubmatch(page); matched != nil {
		summary = cleanText(matched[1])
	}
	genres := make([]string, 0, 1)
	if tag := woggTagLinkPattern.FindStringSubmatch(page); tag != nil {
		genres = append(genres, tag[1])
	}
	genreList := cleanGenres(genres...)
	groups := make([]netdiskGroup, 0, 4)
	seen := make(map[string]bool)
	for _, matched := range woggSharePattern.FindAllStringSubmatch(page, -1) {
		link := html.UnescapeString(strings.TrimSpace(matched[1]))
		provider, ok := netdiskProviderFromURL(link)
		if !ok || !shareCapableProvider(provider) || !validShareLink(link) {
			continue
		}
		key := provider + "|" + link
		if seen[key] {
			continue
		}
		seen[key] = true
		groups = append(groups, netdiskGroup{
			Title: title,
			Cover: cover,
			Link: netdiskLink{
				Provider: provider,
				URL:      link,
				Password: sharePassword(link),
			},
		})
	}
	description := firstNonEmpty(summary, fmt.Sprintf("%s 网盘资源，登录对应网盘后可播放。", definition.Name))
	return spider.MediaDetail{
		Media: spider.MediaItem{
			ExternalID: externalID,
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
			CoverURL:   cover,
			Summary:    truncate(summary, 16384),
			Genres:     genreList,
		},
		Description: truncate(description, 16384),
		Genres:      genreList,
	}, groups
}
