package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

type netdiskLink struct {
	Provider string
	URL      string
	Password string
}

type netdiskGroup struct {
	Title string
	Cover string
	Link  netdiskLink
}

func netdiskProvider(raw string) (string, bool) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "QUARK", "夸克":
		return "quark", true
	case "BDY", "BAIDU", "百度":
		return "baidu", true
	case "ALIYUN", "ALI", "ALIPAN", "阿里":
		return "ali", true
	case "UC":
		return "uc", true
	case "123", "123PAN", "PAN123", "123云盘":
		return "123", true
	case "115", "115PAN":
		return "115", true
	case "XUNLEI", "迅雷":
		return "xunlei", true
	default:
		return "", false
	}
}

func netdiskProviderFromURL(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case strings.HasSuffix(host, "pan.quark.cn"):
		return "quark", true
	case strings.HasSuffix(host, "pan.baidu.com"):
		return "baidu", true
	case strings.HasSuffix(host, "alipan.com"), strings.HasSuffix(host, "aliyundrive.com"):
		return "ali", true
	case strings.HasSuffix(host, "drive.uc.cn"):
		return "uc", true
	case strings.HasSuffix(host, "123pan.com"), strings.HasSuffix(host, "123pan.cn"), strings.HasSuffix(host, "123684.com"), strings.HasSuffix(host, "123865.com"):
		return "123", true
	case strings.HasSuffix(host, "115.com"):
		return "115", true
	case strings.HasSuffix(host, "pan.xunlei.com"):
		return "xunlei", true
	default:
		return "", false
	}
}

func shareCapableProvider(provider string) bool {
	switch provider {
	case "quark", "uc", "ali", "baidu", "123", "115":
		return true
	default:
		return false
	}
}

func netdiskProviderLabel(provider string) string {
	switch provider {
	case "quark":
		return "夸克"
	case "uc":
		return "UC"
	case "ali":
		return "阿里"
	case "baidu":
		return "百度"
	case "123":
		return "123"
	case "115":
		return "115"
	case "xunlei":
		return "迅雷"
	default:
		return provider
	}
}

func validShareLink(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func sharePassword(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	for _, key := range []string{"pwd", "password"} {
		if value := strings.TrimSpace(parsed.Query().Get(key)); value != "" {
			return value
		}
	}
	return ""
}

func netdiskID(definition sourceDefinition, group netdiskGroup) string {
	for _, limit := range []int{60, 24, 8} {
		title := truncate(cleanText(group.Title), limit)
		raw := strings.Join([]string{group.Link.Provider, group.Link.URL, group.Link.Password, title}, "\n")
		encoded := definition.ID + ":" + base64.RawURLEncoding.EncodeToString([]byte(raw))
		if len(encoded) <= 256 {
			return encoded
		}
	}
	return ""
}

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:6])
}

func parseNetdiskID(definition sourceDefinition, raw string) (netdiskGroup, error) {
	prefix := definition.ID + ":"
	if !strings.HasPrefix(raw, prefix) {
		return netdiskGroup{}, business("INVALID_ARGUMENT", "media does not belong to this source", false, nil)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, prefix))
	if err != nil {
		return netdiskGroup{}, business("INVALID_ARGUMENT", "invalid netdisk media id", false, err)
	}
	parts := strings.SplitN(string(decoded), "\n", 4)
	if len(parts) != 4 {
		return netdiskGroup{}, business("INVALID_ARGUMENT", "invalid netdisk media id", false, nil)
	}
	provider, ok := netdiskProvider(parts[0])
	if !ok || !shareCapableProvider(provider) || !validShareLink(parts[1]) {
		return netdiskGroup{}, business("INVALID_ARGUMENT", "unsupported netdisk provider", false, nil)
	}
	return netdiskGroup{
		Title: parts[3],
		Link: netdiskLink{
			Provider: provider,
			URL:      parts[1],
			Password: parts[2],
		},
	}, nil
}

func netdiskItems(definition sourceDefinition, groups []netdiskGroup) []spider.MediaItem {
	items := make([]spider.MediaItem, 0, len(groups))
	for _, group := range groups {
		externalID := netdiskID(definition, group)
		if externalID == "" || len(externalID) > 256 {
			continue
		}
		title := truncate(cleanText(group.Title), 512)
		if title == "" {
			continue
		}
		label := netdiskProviderLabel(group.Link.Provider)
		items = append(items, spider.MediaItem{
			ExternalID: externalID,
			Title:      title,
			Subtitle:   truncate(label+" · "+definition.Name, 256),
			Kind:       spider.MediaKindOther,
			CoverURL:   imageURL(group.Cover),
			Summary:    truncate(cleanText(group.Title)+" · "+label, 16384),
			Genres:     cleanGenres(label, "网盘搜索"),
		})
	}
	return items
}

func (p *vodPlugin) netdiskDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	group, err := parseNetdiskID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	items := netdiskItems(definition, []netdiskGroup{group})
	if len(items) == 0 {
		return spider.MediaDetail{}, business("NOT_FOUND", "网盘资源无效", false, nil)
	}
	groups := netdiskResolveGroups(ctx, []netdiskGroup{group}, "", state.timeoutMs)
	if groups == nil {
		groups = []spider.EpisodeGroup{}
	}
	return spider.MediaDetail{
		Media:         items[0],
		Description:   truncate("网盘搜索资源，登录对应网盘后可播放。", 16384),
		Genres:        items[0].Genres,
		EpisodeGroups: groups,
	}, nil
}

func netdiskCloudDrive(ctx context.Context, capability, operation, accountHandle string, input map[string]any) (map[string]any, error) {
	output, err := spider.CloudDriveFromContext(ctx, spider.CapabilityRequest{
		Capability:    capability,
		Operation:     operation,
		AccountHandle: accountHandle,
		Input:         input,
	})
	if err != nil {
		return nil, mapCapabilityError(err)
	}
	return output, nil
}

func netdiskAccountHandle(ctx context.Context, provider string) (string, error) {
	output, err := netdiskCloudDrive(ctx, "cloud_drive.accounts.list", "list_authorized", "", map[string]any{"provider": provider})
	if err != nil {
		return "", err
	}
	accounts, _ := output["accounts"].([]any)
	authorized, unknown, expired := "", "", ""
	for _, raw := range accounts {
		account, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		handle, _ := account["account_handle"].(string)
		if strings.TrimSpace(handle) == "" {
			continue
		}
		status, _ := account["status"].(string)
		switch status {
		case "authorized":
			if authorized == "" {
				authorized = handle
			}
		case "":
			if unknown == "" {
				unknown = handle
			}
		case "expired", "reauth_required":
			if expired == "" {
				expired = handle
			}
		}
	}
	for _, handle := range []string{authorized, unknown, expired} {
		if handle != "" {
			return handle, nil
		}
	}
	return "", business("AUTHENTICATION_REQUIRED", "请先在设置-网盘中登录"+netdiskProviderLabel(provider), false, nil)
}

type netdiskFile struct {
	FileID string
	Name   string
	Size   *int64
}

func netdiskEpisodeGroups(ctx context.Context, group netdiskGroup, name string, timeoutMs int) ([]spider.EpisodeGroup, error) {
	handle, err := netdiskAccountHandle(ctx, group.Link.Provider)
	if err != nil {
		var businessErr *spider.BusinessError
		if !errors.As(err, &businessErr) || businessErr.DomainCode != "AUTHENTICATION_REQUIRED" {
			return nil, err
		}
		handle = ""
	}
	input := map[string]any{"share_url": group.Link.URL}
	if strings.TrimSpace(group.Link.Password) != "" {
		input["password"] = group.Link.Password
	}
	registered, err := netdiskCloudDrive(ctx, "cloud_drive.share.read", "register_share", handle, input)
	if err != nil {
		return nil, err
	}
	cloudResourceID, _ := registered["cloud_resource_id"].(string)
	if strings.TrimSpace(cloudResourceID) == "" {
		return nil, business("PROVIDER_UNAVAILABLE", "网盘未返回分享标识", true, nil)
	}
	files, err := netdiskFiles(ctx, handle, cloudResourceID, timeoutMs)
	if err != nil {
		return nil, err
	}
	episodes := make([]spider.Episode, 0, len(files))
	for index, file := range files {
		resource := spider.ResourceRef{
			ID:         truncate("netdisk-"+group.Link.Provider+"-"+file.FileID, 256),
			Kind:       "cloud_file",
			Provider:   group.Link.Provider,
			ExternalID: truncate(file.FileID, 256),
		}
		if strings.TrimSpace(handle) != "" {
			resource.AccountHandle = handle
		} else {
			resource.CloudResourceID = cloudResourceID
		}
		episodes = append(episodes, spider.Episode{
			ExternalID: truncate(file.FileID, 256),
			Index:      index + 1,
			Name:       truncate(cleanText(strings.TrimSuffix(file.Name, path.Ext(file.Name))), 512),
			Size:       file.Size,
			Resource:   resource,
		})
	}
	if strings.TrimSpace(name) == "" {
		name = netdiskProviderLabel(group.Link.Provider)
	}
	return []spider.EpisodeGroup{{
		ExternalID: truncate(netdiskShareID(group), 256),
		Name:       truncate(cleanText(name), 128),
		Episodes:   episodes,
	}}, nil
}

func netdiskShareID(group netdiskGroup) string {
	return "netdisk-" + group.Link.Provider + "-" + shortHash(group.Link.Provider+"\x00"+group.Link.URL)
}

func netdiskPlaceholder(group netdiskGroup, err error) spider.EpisodeGroup {
	status := "offline"
	var businessErr *spider.BusinessError
	if errors.As(err, &businessErr) {
		switch businessErr.DomainCode {
		case "AUTHENTICATION_REQUIRED":
			status = "auth"
		case "TIMEOUT":
			status = "timeout"
		default:
			status = "gone"
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		status = "timeout"
	}
	return spider.EpisodeGroup{
		ExternalID: truncate(netdiskShareID(group)+":"+status, 256),
		Name:       truncate(netdiskProviderLabel(group.Link.Provider)+" · 暂不可用", 128),
		Lazy:       true,
		Episodes:   []spider.Episode{},
	}
}

func netdiskResolveGroups(ctx context.Context, groups []netdiskGroup, name string, timeoutMs int) []spider.EpisodeGroup {
	// shortcut: 单个详情页最多解析 20 条网盘分享；更多线路需改用异步懒加载。
	if len(groups) > 20 {
		groups = groups[:20]
	}
	budget := 15 * time.Second
	if timeoutMs > 0 && time.Duration(timeoutMs)*time.Millisecond < budget {
		budget = time.Duration(timeoutMs) * time.Millisecond
	}
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline) - callReturnMargin; remaining < budget {
			budget = remaining
		}
	}
	if budget < time.Millisecond {
		budget = time.Millisecond
	}
	budgetCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	result := make([]spider.EpisodeGroup, 0, len(groups))
	providerTotals := make(map[string]int, len(groups))
	for _, group := range groups {
		providerTotals[group.Link.Provider]++
	}
	providerSeen := make(map[string]int, len(groups))
	for index, group := range groups {
		lineName := name
		label := netdiskProviderLabel(group.Link.Provider)
		providerSeen[group.Link.Provider]++
		if name == "" {
			if providerTotals[group.Link.Provider] > 1 {
				lineName = fmt.Sprintf("%s %d", label, providerSeen[group.Link.Provider])
			} else {
				lineName = label
			}
		} else if len(groups) > 1 {
			lineName = fmt.Sprintf("%s %d", name, index+1)
		}
		lineCtx := budgetCtx
		lineCancel := func() {}
		if deadline, ok := budgetCtx.Deadline(); ok {
			remaining := len(groups) - index
			if remaining < 1 {
				remaining = 1
			}
			lineCtx, lineCancel = context.WithTimeout(budgetCtx, max(time.Until(deadline)/time.Duration(remaining), time.Millisecond))
		}
		resolved, err := netdiskEpisodeGroups(lineCtx, group, lineName, timeoutMs)
		lineCancel()
		if err != nil {
			result = append(result, netdiskPlaceholder(group, err))
			continue
		}
		result = append(result, resolved...)
	}
	return result
}

func netdiskFiles(ctx context.Context, accountHandle, cloudResourceID string, timeoutMs int) ([]netdiskFile, error) {
	type folder struct {
		id     string
		depth  int
		prefix string
	}
	queue := []folder{{}}
	videos := make([]netdiskFile, 0, 64)
	seenFiles := 0
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		cursor := ""
		for page := 0; page < 50; page++ {
			pageRequest := map[string]any{"limit": 100}
			if cursor != "" {
				pageRequest["cursor"] = cursor
			}
			input := map[string]any{
				"cloud_resource_id": cloudResourceID,
				"page_request":      pageRequest,
			}
			if current.id != "" {
				input["parent_file_id"] = current.id
			}
			output, err := netdiskCloudDrive(ctx, "cloud_drive.share.read", "list_files", accountHandle, input)
			if err != nil {
				return nil, err
			}
			items, _ := output["items"].([]any)
			for _, raw := range items {
				file, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				seenFiles++
				if seenFiles > 2000 {
					return nil, business("RESOURCE_LIMIT_EXCEEDED", "网盘文件过多，无法定位媒体文件", false, nil)
				}
				fileID, _ := file["file_id"].(string)
				fileName, _ := file["name"].(string)
				if current.prefix != "" {
					fileName = current.prefix + "/" + fileName
				}
				isDir, _ := file["is_directory"].(bool)
				if isDir {
					if current.depth < 4 && fileID != "" {
						queue = append(queue, folder{id: fileID, depth: current.depth + 1, prefix: fileName})
					}
					continue
				}
				mimeType, _ := file["mime_type"].(string)
				if fileID != "" && playableFile(fileName, mimeType) {
					var size *int64
					if parsed, ok := numberFromAny(file["size"]); ok && parsed > 0 {
						size = &parsed
					}
					videos = append(videos, netdiskFile{FileID: fileID, Name: fileName, Size: size})
				}
			}
			cursor, _ = output["next_cursor"].(string)
			hasMore, _ := output["has_more"].(bool)
			if !hasMore || strings.TrimSpace(cursor) == "" {
				break
			}
		}
	}
	sort.SliceStable(videos, func(i, j int) bool { return videos[i].Name < videos[j].Name })
	if len(videos) == 0 {
		return nil, business("FILE_NOT_PLAYABLE", "网盘中没有可播放的音视频文件", false, nil)
	}
	return videos, nil
}

func playableFile(name, mimeType string) bool {
	lowerMime := strings.ToLower(mimeType)
	if strings.HasPrefix(lowerMime, "video/") || strings.HasPrefix(lowerMime, "audio/") {
		return true
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".mp4", ".mkv", ".mov", ".avi", ".flv", ".webm", ".ts", ".m3u8",
		".flac", ".mp3", ".m4a", ".aac", ".wav", ".ogg", ".opus", ".ape", ".alac", ".aiff", ".wma":
		return true
	default:
		return false
	}
}

type jpanResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Total        int64                 `json:"total"`
		MergedByType map[string][]jpanLink `json:"merged_by_type"`
	} `json:"data"`
}

type jpanLink struct {
	URL      string   `json:"url"`
	Password string   `json:"password"`
	Note     string   `json:"note"`
	Images   []string `json:"images"`
}

func (p *vodPlugin) jpanSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	query := url.Values{"kw": {keyword}, "page": {fmt.Sprintf("%d", page)}}
	target := jpanBaseURL + "/api/search?" + query.Encode()
	headers := map[string]string{
		"User-Agent":      browserUA(state),
		"Referer":         jpanBaseURL + "/",
		"Accept":          "application/json, text/plain, */*",
		"Accept-Encoding": "identity",
	}
	// 该聚合接口会随机超时、返回空列表或 403 限流，重试比让用户重新搜索更可靠。
	var response jpanResponse
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return spider.PageResult[spider.MediaItem]{}, mapCapabilityError(ctx.Err())
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		body, err := httpGet(ctx, target, headers, state.timeoutMs)
		if err != nil {
			var businessErr *spider.BusinessError
			if errors.As(err, &businessErr) && businessErr.DomainCode == "AUTHENTICATION_REQUIRED" {
				lastErr = business("RATE_LIMITED", "上游站点限流，请稍后重试", true, err)
				continue
			}
			lastErr = err
			continue
		}
		var parsed jpanResponse
		if err := json.Unmarshal(trimJSONPrefix(body), &parsed); err != nil {
			return spider.PageResult[spider.MediaItem]{}, business("PARSE_ERROR", "易搜返回的 JSON 无法解析", false, err)
		}
		if parsed.Code != 0 {
			return spider.PageResult[spider.MediaItem]{}, business("PROVIDER_UNAVAILABLE", firstNonEmpty(parsed.Message, "易搜拒绝了请求"), false, nil)
		}
		response, lastErr = parsed, nil
		if jpanLinkCount(parsed) > 0 {
			break
		}
	}
	if lastErr != nil {
		return spider.PageResult[spider.MediaItem]{}, lastErr
	}
	order := []string{"quark", "uc", "aliyun", "baidu", "123", "115"}
	groups := make([]netdiskGroup, 0, 16)
	seen := make(map[string]bool)
	for _, key := range order {
		for _, link := range response.Data.MergedByType[key] {
			provider, ok := netdiskProvider(key)
			if !ok || !shareCapableProvider(provider) || !validShareLink(link.URL) {
				continue
			}
			key := provider + "|" + strings.TrimSpace(link.URL)
			if seen[key] {
				continue
			}
			seen[key] = true
			title := firstNonEmpty(cleanText(link.Note), keyword)
			cover := ""
			if len(link.Images) > 0 {
				cover = imageURL(link.Images[0])
			}
			groups = append(groups, netdiskGroup{
				Title: title,
				Cover: cover,
				Link: netdiskLink{
					Provider: provider,
					URL:      strings.TrimSpace(link.URL),
					Password: strings.TrimSpace(link.Password),
				},
			})
			if len(groups) >= 100 {
				break
			}
		}
	}
	items := netdiskItems(definition, groups)
	hasMore := len(items) > 0 && int64(page*len(items)) < response.Data.Total
	return finishPage(items, response.Data.Total, page, hasMore), nil
}

func jpanLinkCount(response jpanResponse) int {
	total := 0
	for key, links := range response.Data.MergedByType {
		provider, ok := netdiskProvider(key)
		if !ok || !shareCapableProvider(provider) {
			continue
		}
		for _, link := range links {
			if validShareLink(link.URL) {
				total++
			}
		}
	}
	return total
}

type melostResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		Total   int64        `json:"total"`
		PerSize int          `json:"per_size"`
		List    []melostItem `json:"list"`
	} `json:"data"`
}

type melostItem struct {
	DiskID   string     `json:"disk_id"`
	DiskName string     `json:"disk_name"`
	DiskPass string     `json:"disk_pass"`
	DiskType string     `json:"disk_type"`
	Link     string     `json:"link"`
	DocID    string     `json:"doc_id"`
	Files    string     `json:"files"`
	Size     flexNumber `json:"size"`
}

func (p *vodPlugin) melostSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	groups := make([]netdiskGroup, 0, 30)
	seen := make(map[string]bool)
	var total int64
	hasMore := false
	var firstErr error
	diskTypes := []string{"QUARK", "BDY"}
	for _, diskType := range diskTypes {
		response, err := p.melostDiskRequest(ctx, state, keyword, page, diskType)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if response.Code != 200 {
			if firstErr == nil {
				firstErr = business("PROVIDER_UNAVAILABLE", firstNonEmpty(response.Msg, "盘她/盘他拒绝了请求"), false, nil)
			}
			continue
		}
		total += response.Data.Total
		perSize := response.Data.PerSize
		if perSize <= 0 {
			perSize = 15
		}
		if int64(page*perSize) < response.Data.Total {
			hasMore = true
		}
		for _, item := range response.Data.List {
			provider, ok := netdiskProvider(item.DiskType)
			if !ok || !shareCapableProvider(provider) || !validShareLink(item.Link) {
				continue
			}
			title := cleanText(item.DiskName)
			if title == "" {
				continue
			}
			key := provider + "|" + strings.TrimSpace(item.Link)
			if seen[key] {
				continue
			}
			seen[key] = true
			groups = append(groups, netdiskGroup{
				Title: title,
				Link: netdiskLink{
					Provider: provider,
					URL:      strings.TrimSpace(item.Link),
					Password: strings.TrimSpace(item.DiskPass),
				},
			})
		}
	}
	if len(groups) == 0 && firstErr != nil {
		return spider.PageResult[spider.MediaItem]{}, firstErr
	}
	items := netdiskItems(definition, groups)
	return finishPage(items, total, page, hasMore), nil
}

func (p *vodPlugin) melostDiskRequest(ctx context.Context, state sourceState, keyword string, page int, diskType string) (melostResponse, error) {
	payload, err := json.Marshal(map[string]any{
		"page":         page,
		"q":            keyword,
		"user":         "",
		"exact":        true,
		"distinct":     true,
		"format":       []string{".mp4", ".mkv", ".flv", ".rmvb", ".wmv", ".mov", ".m3u8", ".avi", ".mpg", ".mpeg"},
		"share_time":   "",
		"order":        "create_desc",
		"size":         15,
		"type":         diskType,
		"exclude_user": []string{},
		"adv_params": map[string]string{
			"wechat_pwd": "",
			"platform":   "pc",
		},
	})
	if err != nil {
		return melostResponse{}, err
	}
	body, err := httpPost(ctx, melostBaseURL+"/v1/search/disk", map[string]string{
		"Content-Type": "application/json; charset=utf-8",
		"Origin":       melostBaseURL,
		"Referer":      melostBaseURL + "/film/" + url.PathEscape(keyword),
		"User-Agent":   browserUA(state),
	}, payload, state.timeoutMs)
	if err != nil {
		return melostResponse{}, err
	}
	var response melostResponse
	if err := json.Unmarshal(trimJSONPrefix(body), &response); err != nil {
		return melostResponse{}, business("PARSE_ERROR", "盘她/盘他返回的 JSON 无法解析", false, err)
	}
	return response, nil
}
