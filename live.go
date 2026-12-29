package main

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/deepestblack/fantairuan/generated/go/common"
	"github.com/deepestblack/fantairuan/generated/go/livedomain"
	"github.com/deepestblack/fantairuan/generated/go/liveproviderprotocol"
	"github.com/deepestblack/fantairuan/sdk/liveprovider"
	sdkplugin "github.com/deepestblack/fantairuan/sdk/plugin"
)

var m3uAttributePattern = regexp.MustCompile(`([A-Za-z0-9_-]+)="([^"]*)"`)

const (
	liveCatalogBudget   = 12 * time.Second
	liveCatalogRetry    = 30 * time.Second
	livePlaylistTimeout = 3 * time.Second
	livePlaylistCutoff  = 6 * time.Second
)

type liveState struct {
	configURL string
	userAgent string
	timeoutMs int
}

type liveCatalogCache struct {
	catalog   *liveCatalog
	err       error
	expiresAt time.Time
}

type liveCatalog struct {
	Groups   []livedomain.LiveGroup
	Channels []liveChannel
}

type liveChannel struct {
	ExternalID      string
	GroupExternalID string
	Name            string
	LogoURL         string
	Number          *int
	URL             string
	Protocol        livedomain.LiveStreamProtocol
	UserAgent       string
	Referer         string
}

type m3uEntry struct {
	Name      string
	Group     string
	Logo      string
	Number    *int
	URL       string
	UserAgent string
	Referer   string
}

type livePlaylist struct {
	source    tvboxLive
	url       string
	userAgent string
	timeoutMs int
}

type livePlaylistResult struct {
	entries []m3uEntry
	err     error
}

func parseLiveConfig(config map[string]any) (liveState, error) {
	filtered := make(map[string]any, len(config))
	for key, value := range config {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		filtered[key] = value
	}
	resolved, err := sdkplugin.ResolveConfig(liveConfigSchema(), filtered)
	if err != nil {
		return liveState{}, business("INVALID_ARGUMENT", err.Error(), false, err)
	}
	rawURL, _ := resolved["config_url"].(string)
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return liveState{}, business("INVALID_ARGUMENT", "config_url must be an http(s) URL", false, err)
	}
	timeout, ok := numberFromAny(resolved["timeout_ms"])
	if !ok || timeout < 1000 || timeout > maxTimeoutMs {
		return liveState{}, business("INVALID_ARGUMENT", "timeout_ms is invalid", false, nil)
	}
	userAgent, _ := resolved["user_agent"].(string)
	return liveState{configURL: parsed.String(), userAgent: strings.TrimSpace(userAgent), timeoutMs: int(timeout)}, nil
}

func (p *vodPlugin) loadTVBox(ctx context.Context, configURL string, timeoutMs int) (*tvboxConfig, error) {
	p.tvboxMu.Lock()
	cached, ok := p.tvboxes[configURL]
	p.tvboxMu.Unlock()
	if ok && cached.config != nil && time.Now().Before(cached.expiresAt) {
		return cached.config, nil
	}
	body, err := httpGet(ctx, configURL, map[string]string{
		"Accept":     "*/*",
		"User-Agent": tvboxUserAgent,
	}, timeoutMs)
	if err != nil {
		return nil, err
	}
	config, err := decodeTVBox(body)
	if err != nil {
		return nil, err
	}
	p.tvboxMu.Lock()
	p.tvboxes[configURL] = tvboxCache{config: config, expiresAt: time.Now().Add(cacheTTL)}
	p.tvboxMu.Unlock()
	return config, nil
}

func (p *livePlugin) SourceConfigure(_ context.Context, req liveprovider.Request[liveproviderprotocol.SourceConfigureInput]) (livedomain.LiveSourceInfo, error) {
	if req.Input.SourceDefinitionId != liveSourceDefinitionID {
		return livedomain.LiveSourceInfo{}, business("INVALID_ARGUMENT", "unsupported live source definition", false, nil)
	}
	if req.Context.LiveSourceID == "" {
		return livedomain.LiveSourceInfo{}, business("INVALID_ARGUMENT", "live source scope is required", false, nil)
	}
	state, err := parseLiveConfig(map[string]any(req.Input.Config))
	if err != nil {
		return livedomain.LiveSourceInfo{}, err
	}
	p.mu.Lock()
	p.live[req.Context.LiveSourceID] = state
	p.mu.Unlock()
	p.catalogMu.Lock()
	delete(p.catalogs, req.Context.LiveSourceID)
	p.catalogMu.Unlock()
	p.tvboxMu.Lock()
	delete(p.tvboxes, state.configURL)
	p.tvboxMu.Unlock()
	return livedomain.LiveSourceInfo{
		Name:         "饭太软直播",
		Capabilities: []livedomain.LiveCapabilityId{livedomain.LiveCapabilityIdLiveCatalog, livedomain.LiveCapabilityIdLiveResolve},
		InputFormats: []string{"m3u"},
	}, nil
}

func (p *livePlugin) SourceRelease(_ context.Context, req liveprovider.Request[liveproviderprotocol.SourceReleaseInput]) (liveprovider.SourceReleaseResult, error) {
	p.mu.Lock()
	delete(p.live, req.Context.LiveSourceID)
	p.mu.Unlock()
	p.catalogMu.Lock()
	delete(p.catalogs, req.Context.LiveSourceID)
	p.catalogMu.Unlock()
	return liveprovider.SourceReleaseResult{Released: true}, nil
}

func (p *livePlugin) CatalogGetGroups(ctx context.Context, req liveprovider.Request[liveproviderprotocol.GetGroupsInput]) ([]livedomain.LiveGroup, error) {
	catalog, err := p.loadLiveCatalog(ctx, req.Context.LiveSourceID)
	if err != nil {
		return nil, err
	}
	return catalog.Groups, nil
}

func (p *livePlugin) CatalogGetChannels(ctx context.Context, req liveprovider.Request[liveproviderprotocol.GetChannelsInput]) (liveprovider.PageResult[livedomain.LiveChannel], error) {
	catalog, err := p.loadLiveCatalog(ctx, req.Context.LiveSourceID)
	if err != nil {
		return liveprovider.PageResult[livedomain.LiveChannel]{}, err
	}
	start := 0
	if req.Input.PageRequest.Cursor != nil && strings.TrimSpace(*req.Input.PageRequest.Cursor) != "" {
		parsed, parseErr := strconv.Atoi(strings.TrimSpace(*req.Input.PageRequest.Cursor))
		if parseErr != nil || parsed < 0 {
			return liveprovider.PageResult[livedomain.LiveChannel]{}, business("INVALID_ARGUMENT", "live cursor is invalid", false, nil)
		}
		start = parsed
	}
	size := 20
	if req.Input.PageRequest.Limit != nil {
		size = *req.Input.PageRequest.Limit
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	groupID := ""
	if req.Input.GroupExternalId != nil {
		groupID = strings.TrimSpace(string(*req.Input.GroupExternalId))
	}
	keyword := ""
	if req.Input.Keyword != nil {
		keyword = strings.ToLower(strings.TrimSpace(*req.Input.Keyword))
	}
	filtered := make([]liveChannel, 0, len(catalog.Channels))
	groupNames := make(map[string]string, len(catalog.Groups))
	for _, group := range catalog.Groups {
		groupNames[string(group.ExternalId)] = strings.ToLower(group.Name)
	}
	for _, channel := range catalog.Channels {
		if groupID != "" && channel.GroupExternalID != groupID {
			continue
		}
		if keyword != "" && !strings.Contains(strings.ToLower(channel.Name), keyword) && !strings.Contains(groupNames[channel.GroupExternalID], keyword) {
			continue
		}
		filtered = append(filtered, channel)
	}
	total := int64(len(filtered))
	items := make([]livedomain.LiveChannel, 0, size)
	end := start + size
	if end > len(filtered) {
		end = len(filtered)
	}
	for index := start; index < end; index++ {
		items = append(items, liveChannelModel(filtered[index]))
	}
	result := liveprovider.PageResult[livedomain.LiveChannel]{
		Items:   items,
		Total:   &total,
		HasMore: end < len(filtered),
	}
	if result.HasMore {
		cursor := strconv.Itoa(end)
		result.NextCursor = &cursor
	}
	return result, nil
}

func (p *livePlugin) ResolveChannel(ctx context.Context, req liveprovider.Request[liveproviderprotocol.ResolveChannelInput]) (livedomain.ResolveChannelResult, error) {
	catalog, err := p.loadLiveCatalog(ctx, req.Context.LiveSourceID)
	if err != nil {
		return livedomain.ResolveChannelResult{}, err
	}
	channelID := string(req.Input.ChannelExternalId)
	for _, channel := range catalog.Channels {
		if channel.ExternalID != channelID {
			continue
		}
		streamURL := strings.TrimSpace(channel.URL)
		parsed, err := url.Parse(streamURL)
		if err != nil || parsed.Host == "" {
			return livedomain.ResolveChannelResult{}, business("FILE_NOT_PLAYABLE", "live stream URL is invalid", false, err)
		}
		switch strings.ToLower(parsed.Scheme) {
		case "http", "https", "rtsp", "rtsps", "rtmp", "rtmps":
		default:
			return livedomain.ResolveChannelResult{}, business("FILE_NOT_PLAYABLE", "live stream URL is invalid", false, nil)
		}
		mediaURI := common.MediaUri(streamURL)
		headers := common.Headers{}
		if channel.Referer != "" {
			headers["Referer"] = channel.Referer
		}
		stream := livedomain.LiveStream{
			StreamId: common.Id("st-" + stableID(channel.URL)),
			Protocol: channel.Protocol,
			Url:      &mediaURI,
			Headers:  headers,
			Priority: 0,
		}
		if channel.UserAgent != "" {
			userAgent := channel.UserAgent
			stream.UserAgent = &userAgent
		}
		return livedomain.ResolveChannelResult{
			RefreshSupported: false,
			Streams:          []livedomain.LiveStream{stream},
		}, nil
	}
	return livedomain.ResolveChannelResult{}, business("NOT_FOUND", "live channel not found", false, nil)
}

func (p *livePlugin) loadLiveCatalog(ctx context.Context, sourceID string) (*liveCatalog, error) {
	if sourceID == "" {
		return nil, business("INVALID_ARGUMENT", "live source scope is required", false, nil)
	}
	if catalog, err, ok := p.cachedLiveCatalog(sourceID); ok {
		return catalog, err
	}
	pending := p.catalogGroup.DoChan(sourceID, func() (any, error) {
		if catalog, err, ok := p.cachedLiveCatalog(sourceID); ok {
			return catalog, err
		}
		return p.rebuildLiveCatalog(ctx, sourceID)
	})
	var value any
	select {
	case <-ctx.Done():
		return nil, business("TIMEOUT", "live catalog load was canceled", true, ctx.Err())
	case result := <-pending:
		if result.Err != nil {
			return nil, result.Err
		}
		value = result.Val
	}
	catalog, _ := value.(*liveCatalog)
	if catalog == nil {
		return nil, business("INTERNAL_ERROR", "live catalog is empty", false, nil)
	}
	return catalog, nil
}

func (p *livePlugin) cachedLiveCatalog(sourceID string) (*liveCatalog, error, bool) {
	p.catalogMu.Lock()
	entry, ok := p.catalogs[sourceID]
	p.catalogMu.Unlock()
	if !ok || !time.Now().Before(entry.expiresAt) {
		return nil, nil, false
	}
	return entry.catalog, entry.err, true
}

// rebuildLiveCatalog pulls the upstream catalog once per source. Callers share
// the same in-flight load, and a failed refresh reuses the previous snapshot so
// one flaky playlist does not turn every channel click into another full pull.
func (p *livePlugin) rebuildLiveCatalog(ctx context.Context, sourceID string) (*liveCatalog, error) {
	p.mu.RLock()
	state, ok := p.live[sourceID]
	p.mu.RUnlock()
	if !ok {
		return nil, business("NOT_FOUND", "live source is not initialized", false, nil)
	}
	p.catalogMu.Lock()
	previous := p.catalogs[sourceID].catalog
	p.catalogMu.Unlock()
	// Detach from the first caller so a canceled click does not poison every
	// waiter; values (HTTP capability) are preserved.
	catalogCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), liveCatalogBudget+callReturnMargin)
	defer cancel()
	config, err := p.loadTVBox(catalogCtx, state.configURL, state.timeoutMs)
	if err != nil {
		return p.liveCatalogFailed(sourceID, previous, err)
	}
	catalog := &liveCatalog{}
	groupIndex := make(map[string]int)
	seen := make(map[string]bool)
	var lastErr error
	playlists := make([]livePlaylist, 0, len(config.Lives))
	for _, source := range config.Lives {
		if source.Type != 0 || strings.TrimSpace(source.URL) == "" {
			continue
		}
		userAgent := firstNonEmpty(source.UA, state.userAgent, tvboxUserAgent)
		timeoutMs := state.timeoutMs
		if source.Timeout > 0 {
			timeoutMs = source.Timeout * 1000
			if timeoutMs > maxTimeoutMs {
				timeoutMs = maxTimeoutMs
			}
		}
		playlists = append(playlists, livePlaylist{
			source:    source,
			url:       resolveReference(state.configURL, source.URL),
			userAgent: userAgent,
			timeoutMs: timeoutMs,
		})
	}
	sort.SliceStable(playlists, func(i, j int) bool {
		return strings.HasPrefix(playlists[i].url, "https://") && !strings.HasPrefix(playlists[j].url, "https://")
	})
	results := fetchLivePlaylists(catalogCtx, playlists, livePlaylistCutoff, func(ctx context.Context, item livePlaylist, timeoutMs int) ([]m3uEntry, error) {
		if item.timeoutMs > 0 && item.timeoutMs < timeoutMs {
			timeoutMs = item.timeoutMs
		}
		body, err := httpGet(ctx, item.url, map[string]string{
			"Accept":     "*/*",
			"User-Agent": item.userAgent,
		}, timeoutMs)
		if err != nil {
			return nil, err
		}
		return parseM3U(body, item.url, item.userAgent), nil
	})
	for index, result := range results {
		if result.err != nil {
			lastErr = result.err
			continue
		}
		item := playlists[index]
		for _, entry := range result.entries {
			protocol, valid := liveProtocol(entry.URL)
			if !valid {
				continue
			}
			groupName := firstNonEmpty(entry.Group, item.source.Name, "直播")
			groupID := "g-" + stableID(groupName)
			if _, exists := groupIndex[groupID]; !exists {
				groupIndex[groupID] = len(catalog.Groups)
				catalog.Groups = append(catalog.Groups, livedomain.LiveGroup{
					ExternalId: common.Id(groupID),
					Name:       truncate(groupName, 128),
					Order:      len(catalog.Groups) + 1,
				})
			}
			name := firstNonEmpty(entry.Name, entry.URL)
			channelID := "ch-" + stableID(item.source.Name, groupName, name, entry.URL)
			if seen[channelID] {
				continue
			}
			seen[channelID] = true
			catalog.Channels = append(catalog.Channels, liveChannel{
				ExternalID:      channelID,
				GroupExternalID: groupID,
				Name:            truncate(name, 128),
				LogoURL:         absoluteHTTPURL(item.url, entry.Logo),
				Number:          entry.Number,
				URL:             entry.URL,
				Protocol:        protocol,
				UserAgent:       firstNonEmpty(entry.UserAgent, item.userAgent),
				Referer:         entry.Referer,
			})
		}
	}
	if len(catalog.Channels) == 0 {
		if lastErr != nil {
			return p.liveCatalogFailed(sourceID, previous, lastErr)
		}
		return p.liveCatalogFailed(sourceID, previous,
			business("PROVIDER_UNAVAILABLE", "TVBox config has no playable live channels", false, nil))
	}
	p.catalogMu.Lock()
	p.catalogs[sourceID] = liveCatalogCache{catalog: catalog, expiresAt: time.Now().Add(cacheTTL)}
	p.catalogMu.Unlock()
	return catalog, nil
}

func (p *livePlugin) liveCatalogFailed(sourceID string, previous *liveCatalog, err error) (*liveCatalog, error) {
	if errors.Is(err, context.Canceled) {
		return nil, err
	}
	p.catalogMu.Lock()
	defer p.catalogMu.Unlock()
	if previous != nil {
		p.catalogs[sourceID] = liveCatalogCache{catalog: previous, expiresAt: time.Now().Add(liveCatalogRetry)}
		return previous, nil
	}
	p.catalogs[sourceID] = liveCatalogCache{err: err, expiresAt: time.Now().Add(liveCatalogRetry)}
	return nil, err
}

// fetchLivePlaylists walks the list because host HTTP calls block the whole
// wasm instance: goroutines cannot overlap network I/O, only take turns. The
// wall-clock budget therefore bounds the entire phase, and remaining sources
// are skipped instead of pushing the host call past its deadline.
func fetchLivePlaylists(ctx context.Context, playlists []livePlaylist, budget time.Duration, fetch func(context.Context, livePlaylist, int) ([]m3uEntry, error)) []livePlaylistResult {
	results := make([]livePlaylistResult, len(playlists))
	if len(playlists) == 0 {
		return results
	}
	deadline := time.Now().Add(budget)
	for index, item := range playlists {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		timeout := livePlaylistTimeout
		if remaining < timeout {
			timeout = remaining
		}
		entries, err := fetch(ctx, item, int(timeout/time.Millisecond))
		if err == nil && len(entries) == 0 {
			err = business("PROVIDER_UNAVAILABLE", "playlist has no channels", false, nil)
		}
		results[index] = livePlaylistResult{entries: entries, err: err}
	}
	return results
}

func liveChannelModel(channel liveChannel) livedomain.LiveChannel {
	groupID := common.Id(channel.GroupExternalID)
	model := livedomain.LiveChannel{
		ExternalId:      common.Id(channel.ExternalID),
		GroupExternalId: &groupID,
		Name:            channel.Name,
		Number:          channel.Number,
	}
	if channel.LogoURL != "" {
		logo := common.HttpUri(channel.LogoURL)
		model.LogoUrl = &logo
	}
	return model
}

func parseM3U(body []byte, baseURL, defaultUserAgent string) []m3uEntry {
	text := strings.ReplaceAll(strings.TrimPrefix(string(body), "\ufeff"), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	entries := make([]m3uEntry, 0, 64)
	var pending *m3uEntry
	group := ""
	optionUA := ""
	optionReferer := ""
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, "#EXTM3U"):
			continue
		case strings.HasPrefix(line, "#EXTINF:"):
			attributes, title := splitExtinf(line)
			entry := m3uEntry{
				Name:      title,
				Group:     firstNonEmpty(attributes["group-title"], group),
				Logo:      attributes["tvg-logo"],
				UserAgent: firstNonEmpty(attributes["http-user-agent"], optionUA),
				Referer:   firstNonEmpty(attributes["http-referrer"], attributes["http-referer"], optionReferer),
			}
			if number, err := strconv.Atoi(strings.TrimSpace(attributes["tvg-chno"])); err == nil && number > 0 {
				entry.Number = &number
			}
			pending = &entry
		case strings.HasPrefix(line, "#EXTGRP:"):
			group = strings.TrimSpace(strings.TrimPrefix(line, "#EXTGRP:"))
			if pending != nil && pending.Group == "" {
				pending.Group = group
			}
		case strings.HasPrefix(line, "#EXTVLCOPT:"):
			name, value, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, "#EXTVLCOPT:")), "=")
			if !ok {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "http-user-agent":
				optionUA = strings.TrimSpace(value)
			case "http-referrer", "http-referer":
				optionReferer = strings.TrimSpace(value)
			}
		case strings.HasPrefix(line, "#"):
			continue
		default:
			if pending == nil {
				continue
			}
			streamURL, pipeHeaders := splitPipeURL(line)
			pending.URL = resolveReference(baseURL, streamURL)
			pending.UserAgent = firstNonEmpty(pipeHeaders["user-agent"], pending.UserAgent, optionUA, defaultUserAgent)
			pending.Referer = firstNonEmpty(pipeHeaders["referer"], pipeHeaders["referrer"], pending.Referer, optionReferer)
			entries = append(entries, *pending)
			pending = nil
			optionUA = ""
			optionReferer = ""
		}
	}
	return entries
}

func splitExtinf(line string) (map[string]string, string) {
	value := strings.TrimPrefix(line, "#EXTINF:")
	comma := -1
	quoted := false
	for index, char := range value {
		switch char {
		case '"':
			quoted = !quoted
		case ',':
			if !quoted {
				comma = index
			}
		}
		if comma >= 0 {
			break
		}
	}
	attributes := make(map[string]string)
	if comma < 0 {
		title := strings.TrimSpace(value)
		if dash := strings.Index(title, ","); dash >= 0 {
			comma = dash
		} else {
			return attributes, title
		}
	}
	for _, match := range m3uAttributePattern.FindAllStringSubmatch(value[:comma], -1) {
		attributes[strings.ToLower(match[1])] = match[2]
	}
	return attributes, strings.TrimSpace(value[comma+1:])
}

func splitPipeURL(raw string) (string, map[string]string) {
	headers := make(map[string]string)
	urlPart, pipePart, found := strings.Cut(strings.TrimSpace(raw), "|")
	if !found {
		return strings.TrimSpace(raw), headers
	}
	pipePart = strings.ReplaceAll(pipePart, "|", "&")
	for _, pair := range strings.Split(pipePart, "&") {
		name, value, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(name))
		if key != "user-agent" && key != "referer" && key != "referrer" {
			continue
		}
		decoded, err := url.QueryUnescape(strings.TrimSpace(value))
		if err == nil && decoded != "" {
			headers[key] = decoded
		}
	}
	return strings.TrimSpace(urlPart), headers
}

func liveProtocol(raw string) (livedomain.LiveStreamProtocol, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return "", false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "rtmp", "rtmps":
		return livedomain.LiveStreamProtocolRtmp, true
	case "rtsp", "rtsps":
		return livedomain.LiveStreamProtocolRtsp, true
	case "http", "https":
		path := strings.ToLower(parsed.Path)
		switch {
		case strings.HasSuffix(path, ".m3u8"):
			return livedomain.LiveStreamProtocolHls, true
		case strings.HasSuffix(path, ".mpd"):
			return livedomain.LiveStreamProtocolDash, true
		case strings.HasSuffix(path, ".ts"):
			return livedomain.LiveStreamProtocolMpegts, true
		default:
			return livedomain.LiveStreamProtocolOther, true
		}
	default:
		return "", false
	}
}

func absoluteHTTPURL(baseURL, raw string) string {
	resolved := resolveReference(baseURL, raw)
	parsed, err := url.Parse(resolved)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ""
	}
	return resolved
}

func stableID(parts ...string) string {
	hash := fnv.New64a()
	for _, part := range parts {
		_, _ = hash.Write([]byte(part))
		_, _ = hash.Write([]byte{0})
	}
	return fmt.Sprintf("%016x", hash.Sum64())
}

var _ liveprovider.Provider = (*livePlugin)(nil)
