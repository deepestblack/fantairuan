package main

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	nuomiUserAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 16_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/16.0 Mobile/15E148 Safari/604.1"
	nuomiPageSize  = 30
)

var (
	nuomiSectionPattern      = regexp.MustCompile(`(?s)<section class="mod">(.*?)</section>`)
	nuomiSectionTitlePattern = regexp.MustCompile(`(?s)<div class="item-title">(.*?)</div>`)
	nuomiCardPattern         = regexp.MustCompile(`(?s)<li>\s*<a href="/vod-detail-id-(\d+)\.html"([^>]*)>(.*?)</a>\s*</li>`)
	nuomiImgPattern          = regexp.MustCompile(`(?s)<img\b[^>]*>`)
	nuomiTitleTextPattern    = regexp.MustCompile(`(?s)<span class="sTit">(.*?)</span>`)
	nuomiRemarksPattern      = regexp.MustCompile(`(?s)<span class="sBottom">\s*<span>([^<]*)`)
	nuomiDetailTitlePattern  = regexp.MustCompile(`(?s)<h1 class="title">\s*<a[^>]*title="([^"]*)"`)
	nuomiDetailTitleText     = regexp.MustCompile(`(?s)<h1 class="title">\s*<a[^>]*>([^<]*)</a>`)
	nuomiDetailCoverPattern  = regexp.MustCompile(`(?s)<section class="page-hd">.*?</section>`)
	nuomiInfoPattern         = regexp.MustCompile(`(?s)<div class="desc_item">(.*?)</div>`)
	nuomiDescPattern         = regexp.MustCompile(`(?s)<article class="detail-con">.*?<p>(.*?)</p>`)
	nuomiYearPattern         = regexp.MustCompile(`(19\d{2}|20\d{2}|21\d{2})`)
	nuomiPlayLinkPattern     = regexp.MustCompile(`(?s)<a href="/vod-play-id-(\d+)-src-(\d+)-num-(\d+)\.html"[^>]*>(.*?)</a>`)
	nuomiMacURLPattern       = regexp.MustCompile(`(?s)mac_url\s*=\s*'([^']*)';`)
)

func nuomiHeaders(state sourceState) map[string]string {
	headers := map[string]string{
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "zh-CN,zh;q=0.9",
		"User-Agent":      firstNonEmpty(state.userAgent, nuomiUserAgent),
	}
	if cookie := strings.TrimSpace(state.cookie); cookie != "" {
		headers["Cookie"] = cookie
	}
	return headers
}

func (p *vodPlugin) nuomiGet(ctx context.Context, state sourceState, target string) ([]byte, error) {
	response, err := rawHTTPRequest(ctx, "GET", target, nuomiHeaders(state), nil, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, upstreamStatusError(response.Status, response.Headers)
	}
	return response.Body, nil
}

func nuomiItems(definition sourceDefinition, base string, body []byte) []spider.MediaItem {
	items := make([]spider.MediaItem, 0)
	seen := make(map[string]bool)
	for _, match := range nuomiCardPattern.FindAllSubmatch(body, -1) {
		id := string(match[1])
		externalID := definition.ID + ":" + id
		if seen[externalID] {
			continue
		}
		content := string(match[3])
		title := cleanText(attrValue(" "+string(match[2]), "title"))
		if title == "" {
			if titleMatch := nuomiTitleTextPattern.FindSubmatch([]byte(content)); len(titleMatch) == 2 {
				title = cleanText(string(titleMatch[1]))
			}
		}
		if title == "" {
			continue
		}
		image := ""
		if img := nuomiImgPattern.Find([]byte(content)); len(img) > 0 {
			tag := string(img)
			image = firstNonEmpty(attrValue(tag, "src"), attrValue(tag, "data-src"))
		}
		remarks := ""
		if remarkMatch := nuomiRemarksPattern.FindSubmatch([]byte(content)); len(remarkMatch) == 2 {
			remarks = cleanText(string(remarkMatch[1]))
		}
		seen[externalID] = true
		items = append(items, spider.MediaItem{
			ExternalID: truncate(externalID, 256),
			Title:      truncate(title, 512),
			Subtitle:   truncate(remarks, 256),
			Kind:       spider.MediaKindOther,
			CoverURL:   coverURL(absoluteURL(base, image)),
		})
	}
	return items
}

func (p *vodPlugin) nuomiHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	body, err := p.nuomiGet(ctx, state, definition.BaseURL)
	if err != nil {
		return spider.HomeResult{}, err
	}
	sections := make([]spider.HomeSection, 0, 5)
	for index, match := range nuomiSectionPattern.FindAllSubmatch(body, -1) {
		segment := match[1]
		items := nuomiItems(definition, definition.BaseURL, segment)
		if len(items) == 0 {
			continue
		}
		name := "首页推荐"
		if titleMatch := nuomiSectionTitlePattern.FindSubmatch(segment); len(titleMatch) == 2 {
			if value := cleanText(string(titleMatch[1])); value != "" {
				name = value
			}
		}
		sections = append(sections, spider.NewMediaSection(
			fmt.Sprintf("%s-home-%d", definition.ID, index),
			definition.Name+" · "+name,
			spider.HomeSectionTypeMediaList,
			items,
		))
	}
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) nuomiCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	target := fmt.Sprintf("%sindex.php?m=vod-list-id-%s-pg-%d-order--by-time-class-0-year-0-letter--area--lang-.html", definition.BaseURL, categoryID, page)
	body, err := p.nuomiGet(ctx, state, target)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items := nuomiItems(definition, definition.BaseURL, body)
	return finishPage(items, -1, page, len(items) >= nuomiPageSize), nil
}

func nuomiMediaID(definition sourceDefinition, externalID string) (string, error) {
	prefix := definition.ID + ":"
	if !strings.HasPrefix(externalID, prefix) {
		return "", business("INVALID_ARGUMENT", "资源不属于当前源", false, nil)
	}
	id := strings.TrimPrefix(externalID, prefix)
	if !digitsOnly(id) {
		return "", business("INVALID_ARGUMENT", "无效的资源标识", false, nil)
	}
	return id, nil
}

func nuomiInfoValue(row, label string) string {
	text := cleanText(row)
	if !strings.HasPrefix(text, label) {
		return ""
	}
	text = strings.TrimPrefix(text, label)
	return strings.TrimLeft(text, "\u00a0 \t:：")
}

func nuomiPeople(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == '，' || r == '/' || r == ' ' || r == '\u00a0' || r == '\t'
	})
	result := make([]string, 0, len(fields))
	for _, field := range fields {
		if name := cleanText(field); name != "" {
			result = append(result, truncate(name, 128))
		}
	}
	return result
}

func nuomiDescriptionText(value string) string {
	text := strings.TrimLeft(cleanText(value), " \t\r\n\u00a0")
	if strings.HasPrefix(text, "简") {
		rest := strings.TrimLeft(strings.TrimPrefix(text, "简"), " \t\r\n\u00a0")
		if strings.HasPrefix(rest, "介") {
			return strings.TrimLeft(strings.TrimPrefix(rest, "介"), " \t\r\n\u00a0:：")
		}
	}
	return text
}

type nuomiEpisodeLink struct {
	src  int
	num  int
	name string
}

func nuomiEpisodeGroups(definition sourceDefinition, mediaID string, body []byte) []spider.EpisodeGroup {
	bySrc := make(map[int]map[int]nuomiEpisodeLink)
	for _, match := range nuomiPlayLinkPattern.FindAllSubmatch(body, -1) {
		if string(match[1]) != mediaID {
			continue
		}
		src, srcErr := strconv.Atoi(string(match[2]))
		num, numErr := strconv.Atoi(string(match[3]))
		name := cleanText(string(match[4]))
		if srcErr != nil || numErr != nil || src < 1 || num < 1 || name == "" {
			continue
		}
		entries := bySrc[src]
		if entries == nil {
			entries = make(map[int]nuomiEpisodeLink)
			bySrc[src] = entries
		}
		if _, exists := entries[num]; !exists {
			entries[num] = nuomiEpisodeLink{src: src, num: num, name: name}
		}
	}
	srcs := make([]int, 0, len(bySrc))
	for src := range bySrc {
		srcs = append(srcs, src)
	}
	sort.Ints(srcs)
	groups := make([]spider.EpisodeGroup, 0, len(srcs))
	for _, src := range srcs {
		entries := bySrc[src]
		nums := make([]int, 0, len(entries))
		for num := range entries {
			nums = append(nums, num)
		}
		sort.Ints(nums)
		episodes := make([]spider.Episode, 0, len(nums))
		for index, num := range nums {
			link := entries[num]
			externalID := fmt.Sprintf("%s:%s:%d:%d", definition.ID, mediaID, src, num)
			episodes = append(episodes, spider.Episode{
				ExternalID: truncate(externalID, 256),
				Index:      index + 1,
				Name:       truncate(link.name, 512),
				Resource: spider.ResourceRef{
					ID:         truncate(fmt.Sprintf("nuomi-%s-%d-%d", mediaID, src, num), 256),
					Kind:       "spider_play_id",
					ExternalID: truncate(externalID, 256),
				},
			})
		}
		groups = append(groups, spider.EpisodeGroup{
			ExternalID: truncate(fmt.Sprintf("%s:%s:%d", definition.ID, mediaID, src), 256),
			Name:       fmt.Sprintf("线路%d", src),
			Episodes:   episodes,
		})
	}
	return groups
}

func nuomiDetailFromBody(definition sourceDefinition, mediaID string, body []byte) (spider.MediaDetail, error) {
	page := string(body)
	title := ""
	if match := nuomiDetailTitlePattern.FindStringSubmatch(page); len(match) == 2 {
		title = cleanText(match[1])
	}
	if title == "" {
		if match := nuomiDetailTitleText.FindStringSubmatch(page); len(match) == 2 {
			title = cleanText(match[1])
		}
	}
	if title == "" {
		return spider.MediaDetail{}, business("NOT_FOUND", "上游没有该媒体", false, nil)
	}
	cover := ""
	if section := nuomiDetailCoverPattern.FindString(page); section != "" {
		if img := nuomiImgPattern.FindString(section); img != "" {
			cover = firstNonEmpty(attrValue(img, "src"), attrValue(img, "data-src"))
		}
	}
	detail := spider.MediaDetail{
		Media: spider.MediaItem{
			ExternalID: truncate(definition.ID+":"+mediaID, 256),
			Title:      truncate(title, 512),
			Kind:       spider.MediaKindOther,
			CoverURL:   coverURL(absoluteURL(definition.BaseURL, cover)),
		},
		EpisodeGroups: []spider.EpisodeGroup{},
	}
	for _, match := range nuomiInfoPattern.FindAllStringSubmatch(page, -1) {
		row := match[1]
		if status := nuomiInfoValue(row, "状态"); status != "" {
			detail.Media.Subtitle = truncate(status, 256)
			continue
		}
		if value := nuomiInfoValue(row, "主演"); value != "" {
			for _, name := range nuomiPeople(value) {
				detail.Credits = append(detail.Credits, spider.Credit{Name: name, Role: "演员"})
			}
			continue
		}
		if value := nuomiInfoValue(row, "导演"); value != "" {
			for _, name := range nuomiPeople(value) {
				detail.Credits = append(detail.Credits, spider.Credit{Name: name, Role: "导演"})
			}
			continue
		}
		if value := nuomiInfoValue(row, "年代"); value != "" {
			if yearMatch := nuomiYearPattern.FindString(value); yearMatch != "" {
				if year, err := strconv.Atoi(yearMatch); err == nil {
					detail.Media.Year = &year
				}
			}
		}
	}
	if match := nuomiDescPattern.FindStringSubmatch(page); len(match) == 2 {
		description := nuomiDescriptionText(match[1])
		detail.Description = truncate(description, 16384)
		detail.Media.Summary = truncate(description, 16384)
	}
	detail.EpisodeGroups = nuomiEpisodeGroups(definition, mediaID, body)
	return detail, nil
}

func (p *vodPlugin) nuomiDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	mediaID, err := nuomiMediaID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	body, err := p.nuomiGet(ctx, state, fmt.Sprintf("%svod-detail-id-%s.html", definition.BaseURL, mediaID))
	if err != nil {
		return spider.MediaDetail{}, err
	}
	return nuomiDetailFromBody(definition, mediaID, body)
}

func (p *vodPlugin) nuomiPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	detail, err := p.nuomiDetail(ctx, state, definition, mediaExternalID)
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

func nuomiPlayURL(body []byte, src, num int) (string, error) {
	match := nuomiMacURLPattern.FindSubmatch(body)
	if len(match) != 2 {
		return "", business("FILE_NOT_PLAYABLE", "该播放页没有返回视频地址", false, nil)
	}
	groups := strings.Split(string(match[1]), "$$$")
	if src < 1 || src > len(groups) {
		return "", business("NOT_FOUND", "线路不存在", false, nil)
	}
	entries := strings.Split(groups[src-1], "#")
	if num < 1 || num > len(entries) {
		return "", business("NOT_FOUND", "剧集不存在", false, nil)
	}
	entry := strings.TrimSpace(entries[num-1])
	separator := strings.Index(entry, "$")
	if separator < 0 || separator+1 >= len(entry) {
		return "", business("FILE_NOT_PLAYABLE", "该剧集没有可播放的视频地址", false, nil)
	}
	streamURL := strings.TrimSpace(strings.ReplaceAll(entry[separator+1:], "&amp;", "&"))
	if streamURL == "" {
		return "", business("FILE_NOT_PLAYABLE", "该剧集没有可播放的视频地址", false, nil)
	}
	return streamURL, nil
}

func (p *vodPlugin) nuomiResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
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
	mediaID, srcText, numText := parts[0], parts[1], parts[2]
	src, srcErr := strconv.Atoi(srcText)
	num, numErr := strconv.Atoi(numText)
	if !digitsOnly(mediaID) || srcErr != nil || numErr != nil || src < 1 || num < 1 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	target := fmt.Sprintf("%svod-play-id-%s-src-%d-num-%d.html", definition.BaseURL, mediaID, src, num)
	body, err := p.nuomiGet(ctx, state, target)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	streamURL, err := nuomiPlayURL(body, src, num)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	protocolName, container, mimeType, ok := directMediaType(streamURL)
	if !ok {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "不支持的视频格式", false, nil)
	}
	return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
		ID:        truncate(firstNonEmpty(ref.ID, "nuomi-candidate"), 256),
		Protocol:  protocolName,
		Delivery:  "direct",
		URL:       streamURL,
		Headers:   map[string]string{"User-Agent": firstNonEmpty(state.userAgent, nuomiUserAgent), "Referer": definition.BaseURL},
		MIMEType:  mimeType,
		Container: container,
	}}), nil
}
