package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/deepestblack/fantairuan/generated/go/livedomain"
	"github.com/deepestblack/fantairuan/generated/go/protocol"
	"github.com/deepestblack/fantairuan/generated/go/voddomain"
	"github.com/deepestblack/fantairuan/sdk/liveprovider"
	sdkplugin "github.com/deepestblack/fantairuan/sdk/plugin"
	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	pluginID               = "com.tvmax.fantairuan"
	pluginVersion          = "0.2.0"
	liveSourceDefinitionID = "fantairuan-live"
	defaultLiveConfigURL   = "https://www.xn--sss604efuw.cc/tv"
	tvboxUserAgent         = "okhttp/3.12.13"
	defaultTimeoutMs       = 15000
	maxTimeoutMs           = 60000
	maxBodyBytes           = 4 << 20
	callReturnMargin       = 1200 * time.Millisecond
	cacheTTL               = 10 * time.Minute
	browserUserAgent       = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	htmlTagPattern = regexp.MustCompile(`<[^>]*>`)
	spacePattern   = regexp.MustCompile(`\s+`)
	zeroWidth      = strings.NewReplacer("\uFEFF", "", "\u200B", "", "\u200C", "", "\u200D", "", "\u2060", "")
)

type sourceState struct {
	siteKey   string
	userAgent string
	timeoutMs int
	cookie    string
}

type vodPlugin struct {
	mu           sync.RWMutex
	state        map[string]sourceState
	biliBuvid3   string
	biliBuvid4   string
	jpysDeviceID string
	huashuKeyVal string
	huashuKeyAt  time.Time
	libvio       *libvioState
	fengyun      *fengyunState
	guazi        *guaziState

	live map[string]liveState

	tvboxMu sync.Mutex
	tvboxes map[string]tvboxCache

	catalogMu    sync.Mutex
	catalogs     map[string]liveCatalogCache
	catalogGroup singleflight.Group
}

type livePlugin struct {
	*vodPlugin
	liveprovider.Unimplemented
}

func newVodPlugin() *vodPlugin {
	return &vodPlugin{
		state:    make(map[string]sourceState),
		live:     make(map[string]liveState),
		tvboxes:  make(map[string]tvboxCache),
		catalogs: make(map[string]liveCatalogCache),
	}
}

func init() {
	plugin := newVodPlugin()
	if err := spider.Register(plugin, pluginMetadata()); err != nil {
		panic(err)
	}
	if err := spider.RegisterLive(&livePlugin{vodPlugin: plugin}); err != nil {
		panic(err)
	}
}

func main() {}

func pluginMetadata() spider.Metadata {
	return spider.Metadata{
		PluginID:       pluginID,
		Name:           "饭太软",
		Version:        pluginVersion,
		RuntimeVersion: runtime.Version(),
		Descriptor:     pluginDescriptor(),
	}
}

func pluginDescriptor() protocol.PluginDescriptor {
	definitions := make([]protocol.VodSourceDefinition, 0, len(vodSourceDefinitions))
	for _, site := range vodSourceDefinitions {
		description := site.Description
		if description == "" {
			description = site.Name + " · 饭太软独立源"
		}
		capabilities := make([]voddomain.VodCapabilityId, 0, len(site.Capabilities))
		for _, capability := range site.Capabilities {
			capabilities = append(capabilities, voddomain.VodCapabilityId(capability))
		}
		definitions = append(definitions, protocol.VodSourceDefinition{
			Id:           site.ID,
			Name:         site.Name,
			Description:  &description,
			ConfigSchema: protocol.VodSourceDefinitionConfigSchema(configSchema()),
			Capabilities: capabilities,
			Search:       voddomain.SearchDeclaration{Supported: site.hasCapability("search")},
		})
	}
	description := "饭太软 TVBox 配置中的 M3U 直播源"
	return protocol.PluginDescriptor{
		PluginConfigSchema: protocol.PluginDescriptorPluginConfigSchema{"type": "object"},
		Vod: &protocol.PluginDescriptorVod{
			SourceDefinitions: definitions,
		},
		Live: &protocol.PluginDescriptorLive{
			SourceDefinitions: []protocol.LiveSourceDefinition{{
				Id:           liveSourceDefinitionID,
				Name:         "饭太软直播",
				Description:  &description,
				ConfigSchema: protocol.LiveSourceDefinitionConfigSchema(liveConfigSchema()),
				Capabilities: []livedomain.LiveCapabilityId{
					livedomain.LiveCapabilityIdLiveCatalog,
					livedomain.LiveCapabilityIdLiveResolve,
				},
				InputFormats: []string{"m3u"},
			}},
		},
	}
}

func configSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"timeout_ms": map[string]any{
				"type":        "integer",
				"minimum":     float64(1000),
				"maximum":     float64(maxTimeoutMs),
				"default":     float64(defaultTimeoutMs),
				"description": "单个上游站点请求超时（毫秒）",
			},
			"user_agent": map[string]any{
				"type":      "string",
				"maxLength": float64(512),
			},
			"cookie": map[string]any{
				"type":        "string",
				"maxLength":   float64(8192),
				"secret":      true,
				"title":       "Cookie",
				"description": "需要登录或人机验证的源使用，例如 Bilibili 登录 Cookie、Cloudflare cf_clearance。",
			},
		},
	}
}

func liveConfigSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"config_url": map[string]any{
				"type":        "string",
				"format":      "uri",
				"default":     defaultLiveConfigURL,
				"description": "饭太软 TVBox 配置地址，用于读取 lives 直播列表",
			},
			"user_agent": map[string]any{"type": "string", "maxLength": float64(512)},
			"timeout_ms": map[string]any{
				"type":    "integer",
				"minimum": float64(1000),
				"maximum": float64(maxTimeoutMs),
				"default": float64(defaultTimeoutMs),
			},
		},
	}
}

func (p *vodPlugin) SourceConfigure(ctx context.Context, req spider.Request[spider.SourceConfigureInput]) (spider.SourceInfo, error) {
	definition, ok := sourceDefinitionByID(req.Params.Input.SourceDefinitionID)
	if !ok {
		return spider.SourceInfo{}, business("INVALID_ARGUMENT", "unsupported source definition", false, nil)
	}
	sourceID := strings.TrimSpace(req.Params.Context.SourceID)
	if sourceID == "" {
		return spider.SourceInfo{}, business("INVALID_ARGUMENT", "source scope is required", false, nil)
	}
	filtered := make(map[string]any, len(req.Params.Input.Config))
	for key, value := range req.Params.Input.Config {
		if strings.EqualFold(key, "cookie") || value == nil {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		filtered[key] = value
	}
	resolved, err := sdkplugin.ResolveConfig(configSchema(), filtered)
	if err != nil {
		return spider.SourceInfo{}, business("INVALID_ARGUMENT", err.Error(), false, err)
	}
	current := sourceState{siteKey: definition.ID, timeoutMs: defaultTimeoutMs}
	value, ok := numberFromAny(resolved["timeout_ms"])
	if !ok {
		value = defaultTimeoutMs
	}
	if _, explicit := filtered["timeout_ms"]; !explicit && int64(definition.MinTimeoutMs) > value {
		value = int64(definition.MinTimeoutMs)
	}
	if value < 1000 {
		value = 1000
	}
	if value > maxTimeoutMs {
		value = maxTimeoutMs
	}
	current.timeoutMs = int(value)
	if value, ok := resolved["user_agent"].(string); ok {
		current.userAgent = strings.TrimSpace(value)
	}
	if caps := spider.CapabilitiesFromContext(ctx); caps != nil {
		if secret, err := caps.Secret(ctx, "cookie"); err == nil {
			current.cookie = strings.TrimSpace(secret)
		}
	}
	p.mu.Lock()
	p.state[sourceID] = current
	p.mu.Unlock()
	description := definition.Description
	if description == "" {
		description = definition.Name
	}
	return spider.SourceInfo{
		SourceID:           sourceID,
		SourceDefinitionID: definition.ID,
		Name:               definition.Name,
		BaseURL:            definition.BaseURL,
		Description:        description,
		Capabilities:       append([]string(nil), definition.Capabilities...),
		Search:             voddomain.SearchDeclaration{Supported: definition.hasCapability("search")},
		EpisodeLoading:     "eager",
	}, nil
}

func (p *vodPlugin) SourceRelease(_ context.Context, req spider.Request[spider.SourceReleaseInput]) (spider.SourceReleaseResult, error) {
	p.mu.Lock()
	delete(p.state, req.Params.Context.SourceID)
	p.mu.Unlock()
	return spider.SourceReleaseResult{Released: true}, nil
}

func (p *vodPlugin) lookup(sourceID string) (sourceState, sourceDefinition, error) {
	if strings.TrimSpace(sourceID) == "" {
		return sourceState{}, sourceDefinition{}, business("INVALID_ARGUMENT", "source scope is required", false, nil)
	}
	p.mu.RLock()
	current, ok := p.state[sourceID]
	p.mu.RUnlock()
	if !ok {
		return sourceState{}, sourceDefinition{}, business("NOT_FOUND", "source is not initialized", false, nil)
	}
	definition, ok := sourceDefinitionByID(current.siteKey)
	if !ok {
		return sourceState{}, sourceDefinition{}, business("NOT_FOUND", "source definition not found", false, nil)
	}
	return current, definition, nil
}

func requireCapability(definition sourceDefinition, capability string) error {
	if !definition.hasCapability(capability) {
		return business("UNSUPPORTED_CAPABILITY", capability+" is not supported by this source", false, nil)
	}
	return nil
}

func (p *vodPlugin) HomeGet(ctx context.Context, req spider.Request[spider.HomeGetInput]) (spider.HomeResult, error) {
	state, definition, err := p.lookup(req.Params.Context.SourceID)
	if err != nil {
		return spider.HomeResult{}, err
	}
	if err := requireCapability(definition, "home"); err != nil {
		return spider.HomeResult{}, err
	}
	result, err := p.home(ctx, state, definition)
	if err != nil {
		return spider.HomeResult{}, err
	}
	normalizeHomeResult(&result)
	return result, nil
}

func (p *vodPlugin) CatalogGetCategories(ctx context.Context, req spider.Request[spider.CatalogGetCategoriesInput]) ([]spider.Category, error) {
	state, definition, err := p.lookup(req.Params.Context.SourceID)
	if err != nil {
		return nil, err
	}
	if err := requireCapability(definition, "catalog"); err != nil {
		return nil, err
	}
	return p.categories(ctx, state, definition)
}

func (p *vodPlugin) CatalogGetContent(ctx context.Context, req spider.Request[spider.CatalogGetContentInput]) (spider.PageResult[spider.MediaItem], error) {
	state, definition, err := p.lookup(req.Params.Context.SourceID)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	if err := requireCapability(definition, "catalog"); err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	categoryID, err := parseSiteCategoryID(definition.ID, req.Params.Input.CategoryExternalID)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	page := pageNumber(req.Params.Input.PageRequest.Cursor)
	result, err := p.catalogContent(ctx, state, definition, categoryID, page)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	normalizeMediaItems(result.Items)
	return result, nil
}

func (p *vodPlugin) CatalogGetFilters(_ context.Context, _ spider.Request[spider.CatalogGetFiltersInput]) ([]spider.FilterSchema, error) {
	return nil, business("UNSUPPORTED_CAPABILITY", "filters is not supported by this source", false, nil)
}

func (p *vodPlugin) Search(ctx context.Context, req spider.Request[spider.SearchInput]) (spider.PageResult[spider.MediaItem], error) {
	state, definition, err := p.lookup(req.Params.Context.SourceID)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	if err := requireCapability(definition, "search"); err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	keyword := strings.Join(strings.Fields(req.Params.Input.Keyword), " ")
	if keyword == "" {
		return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "keyword is required", false, nil)
	}
	keyword = truncate(keyword, 128)
	page := pageNumber(req.Params.Input.PageRequest.Cursor)
	result, err := p.search(ctx, state, definition, keyword, page)
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	normalizeMediaItems(result.Items)
	return result, nil
}

func (p *vodPlugin) MediaGetDetail(ctx context.Context, req spider.Request[spider.MediaGetDetailInput]) (spider.MediaDetail, error) {
	state, definition, err := p.lookup(req.Params.Context.SourceID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	if err := requireCapability(definition, "detail"); err != nil {
		return spider.MediaDetail{}, err
	}
	externalID := strings.TrimSpace(req.Params.Input.ExternalID)
	if externalID == "" {
		return spider.MediaDetail{}, business("INVALID_ARGUMENT", "external_id is required", false, nil)
	}
	detail, err := p.detail(ctx, state, definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	if detail.EpisodeGroups == nil {
		detail.EpisodeGroups = []spider.EpisodeGroup{}
	}
	normalizeMediaItem(&detail.Media)
	detail.Genres = cleanGenres(detail.Genres...)
	return detail, nil
}

func (p *vodPlugin) PlaybackGetSources(ctx context.Context, req spider.Request[spider.PlaybackGetSourcesInput]) (spider.EpisodeGroup, error) {
	state, definition, err := p.lookup(req.Params.Context.SourceID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	if err := requireCapability(definition, "play_sources"); err != nil {
		return spider.EpisodeGroup{}, err
	}
	return p.playSources(ctx, state, definition, req.Params.Input.MediaExternalID, req.Params.Input.EpisodeGroupExternalID)
}

func (p *vodPlugin) PlaybackResolve(ctx context.Context, req spider.Request[spider.PlaybackResolveInput]) (spider.ResolveResult, error) {
	state, definition, err := p.lookup(req.Params.Context.SourceID)
	if err != nil {
		return spider.ResolveResult{}, err
	}
	if err := requireCapability(definition, "resolve_play"); err != nil {
		return spider.ResolveResult{}, err
	}
	return p.resolve(ctx, state, definition, req.Params.Input.ResourceRef)
}

func (p *vodPlugin) ProxyHandle(context.Context, spider.Request[spider.ProxyHandleInput]) (spider.ProxyResponse, error) {
	return spider.ProxyResponse{}, business("UNSUPPORTED_CAPABILITY", "proxy is not supported", false, nil)
}

func (p *vodPlugin) ExtensionInvoke(context.Context, spider.Request[spider.ExtensionInvokeInput]) (json.RawMessage, error) {
	return nil, business("UNSUPPORTED_CAPABILITY", "extension is not supported", false, nil)
}

func browserUA(state sourceState) string {
	if strings.TrimSpace(state.userAgent) != "" {
		return state.userAgent
	}
	return browserUserAgent
}

func httpGet(ctx context.Context, target string, headers map[string]string, timeoutMs int) ([]byte, error) {
	return httpRequest(ctx, "GET", target, headers, nil, timeoutMs)
}

func httpPost(ctx context.Context, target string, headers map[string]string, body []byte, timeoutMs int) ([]byte, error) {
	return httpRequest(ctx, "POST", target, headers, body, timeoutMs)
}

func httpRequest(ctx context.Context, method, target string, headers map[string]string, body []byte, timeoutMs int) ([]byte, error) {
	response, err := rawHTTPRequest(ctx, method, target, headers, body, timeoutMs)
	if err != nil {
		return nil, err
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, upstreamStatusError(response.Status, response.Headers)
	}
	return response.Body, nil
}

type rawHTTPResponse struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

func rawHTTPRequest(ctx context.Context, method, target string, headers map[string]string, body []byte, timeoutMs int) (rawHTTPResponse, error) {
	caps := spider.CapabilitiesFromContext(ctx)
	if caps == nil {
		return rawHTTPResponse{}, business("INTERNAL_ERROR", "host capabilities are unavailable", false, nil)
	}
	timeout, err := requestTimeout(ctx, timeoutMs)
	if err != nil {
		return rawHTTPResponse{}, err
	}
	requestHeaders := make(map[string]string, len(headers)+1)
	for key, value := range headers {
		if strings.TrimSpace(key) != "" && value != "" {
			requestHeaders[key] = value
		}
	}
	request := spider.HTTPRequest{
		Method:    method,
		URL:       target,
		Headers:   requestHeaders,
		TimeoutMs: int(timeout / time.Millisecond),
	}
	if len(body) > maxBodyBytes {
		return rawHTTPResponse{}, business("RESOURCE_LIMIT_EXCEEDED", "upstream request exceeds 4 MiB", false, nil)
	}
	if len(body) > 0 {
		request.BodyBase64 = base64.StdEncoding.EncodeToString(body)
	}
	if method == "POST" {
		follow := true
		request.FollowRedirects = &follow
	}
	response, err := caps.HTTP(ctx, request)
	if err != nil {
		return rawHTTPResponse{}, mapCapabilityError(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(response.BodyBase64)
	if err != nil {
		return rawHTTPResponse{}, business("PARSE_ERROR", "upstream body is not valid base64", false, err)
	}
	if len(decoded) > maxBodyBytes {
		return rawHTTPResponse{}, business("RESOURCE_LIMIT_EXCEEDED", "upstream response exceeds 4 MiB", false, nil)
	}
	return rawHTTPResponse{Status: response.Status, Headers: response.Headers, Body: decoded}, nil
}

func isCloudflareChallenge(response rawHTTPResponse) bool {
	if strings.EqualFold(headerValue(response.Headers, "Cf-Mitigated"), "challenge") {
		return true
	}
	body := strings.ToLower(string(response.Body))
	return strings.Contains(body, "just a moment...") ||
		strings.Contains(body, "cf-challenge") ||
		strings.Contains(body, "challenge-platform")
}

func isHanjuChallenge(response rawHTTPResponse) bool {
	body := string(response.Body)
	return strings.Contains(body, "请稍候") && strings.Contains(body, "正在验证浏览器")
}

func challengeRequiredError() error {
	return business("CAPTCHA_REQUIRED", "上游站点触发了人机验证，请在数据源 Cookie 中填入浏览器 Cookie 后重试", false, nil)
}

func (p *vodPlugin) htmlGet(ctx context.Context, state sourceState, target string, headers map[string]string, challenge func(rawHTTPResponse) bool) ([]byte, error) {
	base := map[string]string{
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
		"User-Agent":      browserUA(state),
	}
	for key, value := range headers {
		if strings.TrimSpace(key) != "" && value != "" {
			base[key] = value
		}
	}
	response, err := rawHTTPRequest(ctx, "GET", target, base, nil, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	if challenge != nil && challenge(response) {
		if strings.TrimSpace(state.cookie) == "" {
			return nil, challengeRequiredError()
		}
		retryHeaders := make(map[string]string, len(base)+1)
		for key, value := range base {
			retryHeaders[key] = value
		}
		retryHeaders["Cookie"] = state.cookie
		response, err = rawHTTPRequest(ctx, "GET", target, retryHeaders, nil, state.timeoutMs)
		if err != nil {
			return nil, err
		}
		if challenge(response) {
			return nil, challengeRequiredError()
		}
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, upstreamStatusError(response.Status, response.Headers)
	}
	return response.Body, nil
}

func upstreamStatusError(status int, headers map[string]string) error {
	switch {
	case status >= 200 && status < 300:
		return nil
	case strings.EqualFold(headerValue(headers, "Cf-Mitigated"), "challenge"):
		return business("CAPTCHA_REQUIRED", "上游站点触发了人机验证，请在数据源 Cookie 中填入浏览器 Cookie 后重试", false, nil)
	case status == 429:
		return business("RATE_LIMITED", "上游站点限流，请稍后重试", true, nil)
	case status == 401 || status == 403:
		return business("AUTHENTICATION_REQUIRED", "上游站点拒绝访问，请检查 Cookie 配置", false, nil)
	case status == 404 || status == 410:
		return business("NOT_FOUND", "上游资源不存在", false, nil)
	default:
		return business("PROVIDER_UNAVAILABLE", fmt.Sprintf("上游返回状态 %d", status), status >= 500, nil)
	}
}

func requestTimeout(ctx context.Context, timeoutMs int) (time.Duration, error) {
	if timeoutMs <= 0 {
		timeoutMs = defaultTimeoutMs
	}
	timeout := time.Duration(timeoutMs) * time.Millisecond
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline) - callReturnMargin
		if remaining <= 0 {
			return 0, business("TIMEOUT", "调用剩余时间不足", true, context.DeadlineExceeded)
		}
		if remaining < timeout {
			timeout = remaining
		}
	}
	if timeout < time.Millisecond {
		timeout = time.Millisecond
	}
	return timeout, nil
}

func business(code, message string, retryable bool, err error) *spider.BusinessError {
	return &spider.BusinessError{DomainCode: code, Message: message, Retryable: retryable, Err: err}
}

func mapCapabilityError(err error) error {
	var businessErr *spider.BusinessError
	if errors.As(err, &businessErr) {
		return businessErr
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return business("NETWORK_ERROR", "host capability request failed", true, err)
}

func headerValue(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

type flexNumber int64

func (n *flexNumber) UnmarshalJSON(data []byte) error {
	value := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if value == "" || value == "null" {
		*n = 0
		return nil
	}
	if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
		*n = flexNumber(parsed)
		return nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return err
	}
	*n = flexNumber(int64(parsed))
	return nil
}

func numberFromAny(raw any) (int64, bool) {
	switch value := raw.(type) {
	case float64:
		return int64(value), true
	case int:
		return int64(value), true
	case int64:
		return value, true
	case json.Number:
		parsed, err := value.Int64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

// trimJSONPrefix tolerates upstream debug HTML/BOM before the JSON payload.
func trimJSONPrefix(body []byte) []byte {
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	body = bytes.TrimSpace(body)
	if len(body) == 0 || body[0] == '{' || body[0] == '[' {
		return body
	}
	if index := bytes.IndexAny(body, "{["); index >= 0 {
		return bytes.TrimSpace(body[index:])
	}
	return body
}

func pageNumber(cursor string) int {
	if cursor == "" {
		return 1
	}
	page, err := strconv.Atoi(cursor)
	if err != nil || page < 2 || page > 50 {
		return 1
	}
	return page
}

func nextPageCursor(page int, hasMore bool) string {
	if !hasMore || page >= 50 {
		return ""
	}
	return strconv.Itoa(page + 1)
}

func finishPage(items []spider.MediaItem, total int64, page int, hasMore bool) spider.PageResult[spider.MediaItem] {
	if items == nil {
		items = []spider.MediaItem{}
	}
	if page >= 50 {
		hasMore = false
	}
	result := spider.PageResult[spider.MediaItem]{Items: items, HasMore: hasMore}
	if total >= 0 {
		result.Total = &total
	}
	result.NextCursor = nextPageCursor(page, hasMore)
	return result
}

func normalizedMediaKind(kind spider.MediaKind) spider.MediaKind {
	switch kind {
	case spider.MediaKindMovie, spider.MediaKindSeries, spider.MediaKindAnime,
		spider.MediaKindVariety, spider.MediaKindDocumentary, spider.MediaKindOther:
		return kind
	default:
		return kindFromText(string(kind))
	}
}

func normalizeMediaItems(items []spider.MediaItem) {
	for index := range items {
		normalizeMediaItem(&items[index])
	}
}

func normalizeMediaItem(item *spider.MediaItem) {
	item.Kind = normalizedMediaKind(item.Kind)
	if item.Year != nil && (*item.Year < 1800 || *item.Year > 3000) {
		item.Year = nil
	}
	item.Area = cleanGenres(item.Area...)
	item.Genres = cleanGenres(item.Genres...)
}

func normalizeHomeResult(result *spider.HomeResult) {
	for index := range result.Sections {
		normalizeMediaItems(result.Sections[index].MediaItems)
	}
}

func cleanText(value string) string {
	value = html.UnescapeString(htmlTagPattern.ReplaceAllString(value, ""))
	value = zeroWidth.Replace(value)
	return strings.TrimSpace(spacePattern.ReplaceAllString(value, " "))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func truncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func imageURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if strings.HasPrefix(value, "//") {
		value = "https:" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ""
	}
	return parsed.String()
}

func coverURL(value string) string {
	value = strings.TrimSpace(value)
	lower := strings.ToLower(value)
	cut := len(value)
	for _, marker := range []string{"@referer=", "@user-agent="} {
		if index := strings.LastIndex(lower, marker); index >= 0 && index < cut {
			cut = index
		}
	}
	return imageURL(value[:cut])
}

func nonNilItems(items []spider.MediaItem) []spider.MediaItem {
	if items == nil {
		return []spider.MediaItem{}
	}
	return items
}

func absoluteURL(base, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" {
		return parsed.String()
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return ""
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	resolved := baseURL.ResolveReference(ref)
	if resolved.Scheme != "http" && resolved.Scheme != "https" {
		return ""
	}
	return resolved.String()
}

func directMediaType(raw string) (protocolName, container, mimeType string, ok bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", "", "", false
	}
	lowerPath := strings.ToLower(parsed.Path)
	switch {
	case strings.HasSuffix(lowerPath, ".m3u8"):
		return "hls", "m3u8", "application/vnd.apple.mpegurl", true
	case strings.HasSuffix(lowerPath, ".mp4"):
		return "progressive", "mp4", "video/mp4", true
	case strings.HasSuffix(lowerPath, ".flv"):
		return "progressive", "flv", "video/x-flv", true
	case strings.HasSuffix(lowerPath, ".mkv"):
		return "progressive", "mkv", "video/x-matroska", true
	default:
		return "", "", "", false
	}
}

func parseSiteCategoryID(siteID, raw string) (string, error) {
	prefix := siteID + ":"
	if !strings.HasPrefix(raw, prefix) {
		return "", business("INVALID_ARGUMENT", "category does not belong to this source", false, nil)
	}
	categoryID := strings.TrimPrefix(raw, prefix)
	if categoryID == "" {
		return "", business("INVALID_ARGUMENT", "category id is required", false, nil)
	}
	return categoryID, nil
}

var _ spider.Spider = (*vodPlugin)(nil)

func (p *vodPlugin) htmlPost(ctx context.Context, state sourceState, target string, headers map[string]string, body []byte, challenge func(rawHTTPResponse) bool) ([]byte, error) {
	base := map[string]string{
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
		"Content-Type":    "application/x-www-form-urlencoded",
		"User-Agent":      browserUA(state),
	}
	for key, value := range headers {
		if strings.TrimSpace(key) != "" && value != "" {
			base[key] = value
		}
	}
	response, err := rawHTTPRequest(ctx, "POST", target, base, body, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	if challenge != nil && challenge(response) {
		if strings.TrimSpace(state.cookie) == "" {
			return nil, challengeRequiredError()
		}
		retryHeaders := make(map[string]string, len(base)+1)
		for key, value := range base {
			retryHeaders[key] = value
		}
		retryHeaders["Cookie"] = state.cookie
		response, err = rawHTTPRequest(ctx, "POST", target, retryHeaders, body, state.timeoutMs)
		if err != nil {
			return nil, err
		}
		if challenge(response) {
			return nil, challengeRequiredError()
		}
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, upstreamStatusError(response.Status, response.Headers)
	}
	return response.Body, nil
}
