package spider

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"unicode"
)

var (
	proxyRangePattern  = regexp.MustCompile(`^bytes=\d*-\d*(,\s*\d*-\d*)*$`)
	extensionIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]*$`)
	proxySchemePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	headerNamePattern  = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]{1,128}$")
)

// acquireRequestSlot 执行 Host 声明的 MaxConcurrentRequests；排队到请求
// deadline 仍未获得槽位时返回 TIMEOUT，而不是无限堆积 goroutine。

func ensureNonNilSlice(result any) any {
	value := reflect.ValueOf(result)
	if !value.IsValid() || value.Kind() != reflect.Slice || !value.IsNil() {
		return result
	}
	if value.Type().Elem().Kind() == reflect.Uint8 {
		return result
	}
	return reflect.MakeSlice(value.Type(), 0, 0).Interface()
}

func (c *pluginRuntime) callVOD(ctx context.Context, method string, rawInput json.RawMessage, rc RequestContext) (result any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			_, _ = fmt.Fprintf(c.log, "plugin panic: %v (method %s)\n", recovered, method)
			result = nil
			err = &BusinessError{DomainCode: "INTERNAL_ERROR", Message: "plugin internal error"}
		}
	}()

	switch method {
	case "vod.source.configure":
		var input SourceConfigureInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid source configure input")
		}
		if err = validateSourceConfigure(input); err != nil {
			return nil, err
		}
		return c.spider.SourceConfigure(ctx, requestToTyped(method, rc, input))
	case "vod.source.release":
		var input SourceReleaseInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid source release input")
		}
		return c.spider.SourceRelease(ctx, requestToTyped(method, rc, input))
	case "vod.home.get":
		var input HomeGetInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid home input")
		}
		return c.spider.HomeGet(ctx, requestToTyped(method, rc, input))
	case "vod.catalog.get_categories":
		var input CatalogGetCategoriesInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid categories input")
		}
		return c.spider.CatalogGetCategories(ctx, requestToTyped(method, rc, input))
	case "vod.catalog.get_content":
		var input CatalogGetContentInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid content input")
		}
		if err = validateCatalogGetContent(input); err != nil {
			return nil, err
		}
		return c.spider.CatalogGetContent(ctx, requestToTyped(method, rc, input))
	case "vod.catalog.get_filters":
		var input CatalogGetFiltersInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid filters input")
		}
		if err = requireID("category_external_id", input.CategoryExternalID); err != nil {
			return nil, err
		}
		return c.spider.CatalogGetFilters(ctx, requestToTyped(method, rc, input))
	case "vod.catalog.get_cache_policy":
		provider, ok := c.spider.(CachePolicyProvider)
		if !ok {
			return nil, &BusinessError{DomainCode: "UNSUPPORTED_CAPABILITY", Message: "cache_policy is not supported"}
		}
		var input CatalogGetCachePolicyInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid cache policy input")
		}
		if err = requireID("category_external_id", input.CategoryExternalID); err != nil {
			return nil, err
		}
		if err = validateFilters(input.Filters); err != nil {
			return nil, err
		}
		if err = validateSort(input.Sort); err != nil {
			return nil, err
		}
		return provider.CatalogGetCachePolicy(ctx, requestToTyped(method, rc, input))
	case "vod.search":
		var input SearchInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid search input")
		}
		if err = validateSearch(input); err != nil {
			return nil, err
		}
		return c.spider.Search(ctx, requestToTyped(method, rc, input))
	case "vod.media.get_detail":
		var input MediaGetDetailInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid detail input")
		}
		if err = requireID("external_id", input.ExternalID); err != nil {
			return nil, err
		}
		return c.spider.MediaGetDetail(ctx, requestToTyped(method, rc, input))
	case "vod.playback.get_sources":
		var input PlaybackGetSourcesInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid playback sources input")
		}
		if err = requireID("media_external_id", input.MediaExternalID); err != nil {
			return nil, err
		}
		if err = requireID("episode_group_external_id", input.EpisodeGroupExternalID); err != nil {
			return nil, err
		}
		return c.spider.PlaybackGetSources(ctx, requestToTyped(method, rc, input))
	case "vod.playback.resolve":
		var input PlaybackResolveInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid resolve input")
		}
		if err = validateResourceRef(input.ResourceRef); err != nil {
			return nil, err
		}
		resolveResult, resolveErr := c.spider.PlaybackResolve(ctx, requestToTyped(method, rc, input))
		if resolveErr != nil {
			return nil, resolveErr
		}
		if unionErr := resolveResult.ValidateUnion(); unionErr != nil {
			return nil, &BusinessError{DomainCode: "INTERNAL_ERROR", Message: "invalid resolve result", Err: unionErr}
		}
		return resolveResult, nil
	case "vod.proxy.handle":
		var input ProxyHandleInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid proxy input")
		}
		if err = validateProxyHandle(input); err != nil {
			return nil, err
		}
		return c.spider.ProxyHandle(ctx, requestToTyped(method, rc, input))
	case "vod.extension.invoke":
		var input ExtensionInvokeInput
		if err = decodeInput(rawInput, &input); err != nil {
			return nil, invalidParams("invalid extension input")
		}
		if err = validateExtensionInvoke(input); err != nil {
			return nil, err
		}
		return c.spider.ExtensionInvoke(ctx, requestToTyped(method, rc, input))
	default:
		return nil, &ProtocolError{Code: methodErrorCode, Message: fmt.Sprintf("method not found: %s", method)}
	}
}

func validateSourceConfigure(input SourceConfigureInput) error {
	if input.SourceDefinitionID == "" || len(input.SourceDefinitionID) > 64 {
		return invalidParams("source_definition_id is required")
	}
	if input.Config == nil {
		return invalidParams("config is required")
	}
	if input.ConfigRevision < 0 {
		return invalidParams("config_revision must be non-negative")
	}
	return nil
}

func validateCatalogGetContent(input CatalogGetContentInput) error {
	if err := requireID("category_external_id", input.CategoryExternalID); err != nil {
		return err
	}
	if err := validatePageRequest(input.PageRequest); err != nil {
		return err
	}
	if err := validateFilters(input.Filters); err != nil {
		return err
	}
	return validateSort(input.Sort)
}

func validateSearch(input SearchInput) error {
	if input.Keyword == "" || len(input.Keyword) > 256 {
		return invalidParams("keyword is required")
	}
	if err := validatePageRequest(input.PageRequest); err != nil {
		return err
	}
	return validateFilters(input.Filters)
}

func validatePageRequest(page PageRequest) error {
	if page.Limit != 0 && (page.Limit < 1 || page.Limit > 100) {
		return invalidParams("page_request.limit must be between 1 and 100")
	}
	return nil
}

func validateFilters(filters []FilterValue) error {
	if len(filters) > 64 {
		return invalidParams("filters must contain at most 64 entries")
	}
	for _, filter := range filters {
		if len(filter.Key) == 0 || len(filter.Key) > 64 {
			return invalidParams("filter key must be 1-64 bytes")
		}
		if filter.Value == nil {
			return invalidParams("filter value is required")
		}
	}
	return nil
}

func validateSort(sort []SortOption) error {
	if len(sort) > 8 {
		return invalidParams("sort must contain at most 8 entries")
	}
	for _, option := range sort {
		if len(option.Key) == 0 || len(option.Key) > 64 {
			return invalidParams("sort key must be 1-64 bytes")
		}
		if option.Direction != "asc" && option.Direction != "desc" {
			return invalidParams("sort direction must be asc or desc")
		}
	}
	return nil
}

func validateResourceRef(ref ResourceRef) error {
	if err := requireID("resource_ref.id", ref.ID); err != nil {
		return err
	}
	switch ref.Kind {
	case "spider_play_id":
		if err := requireID("resource_ref.external_id", ref.ExternalID); err != nil {
			return err
		}
		if ref.Provider != "" || ref.ParentID != "" || ref.URI != "" || ref.ParserURI != "" ||
			ref.CloudResourceID != "" || ref.AccountHandle != "" {
			return invalidParams("resource_ref contains fields not allowed for spider_play_id")
		}
	case "external_url":
		if !strings.HasPrefix(ref.URI, "https://") && !strings.HasPrefix(ref.URI, "http://") {
			return invalidParams("resource_ref.uri must be an http(s) URI")
		}
		if ref.Provider != "" || ref.ExternalID != "" || ref.ParentID != "" || ref.ParserURI != "" ||
			ref.CloudResourceID != "" || ref.AccountHandle != "" || len(ref.Metadata) > 0 {
			return invalidParams("resource_ref contains fields not allowed for external_url")
		}
	case "sniff_page":
		if !strings.HasPrefix(ref.URI, "https://") && !strings.HasPrefix(ref.URI, "http://") {
			return invalidParams("resource_ref.uri must be an http(s) URI")
		}
		if ref.Provider != "" || ref.ExternalID != "" || ref.ParentID != "" ||
			ref.CloudResourceID != "" || ref.AccountHandle != "" || len(ref.Metadata) > 0 {
			return invalidParams("resource_ref contains fields not allowed for sniff_page")
		}
		if ref.ParserURI != "" && !strings.HasPrefix(ref.ParserURI, "https://") && !strings.HasPrefix(ref.ParserURI, "http://") {
			return invalidParams("resource_ref.parser_uri must be an http(s) URI")
		}
	case "cloud_share":
		if err := requireID("resource_ref.provider", ref.Provider); err != nil {
			return err
		}
		if err := requireID("resource_ref.cloud_resource_id", ref.CloudResourceID); err != nil {
			return err
		}
		if ref.ExternalID != "" || ref.URI != "" || ref.ParserURI != "" ||
			ref.AccountHandle != "" || len(ref.Metadata) > 0 {
			return invalidParams("resource_ref contains fields not allowed for cloud_share")
		}
	case "cloud_file":
		if err := requireID("resource_ref.provider", ref.Provider); err != nil {
			return err
		}
		if err := requireID("resource_ref.external_id", ref.ExternalID); err != nil {
			return err
		}
		if (ref.CloudResourceID == "") == (ref.AccountHandle == "") {
			return invalidParams("cloud_file requires exactly one of cloud_resource_id or account_handle")
		}
		if ref.ParentID != "" || ref.URI != "" || ref.ParserURI != "" || len(ref.Metadata) > 0 {
			return invalidParams("resource_ref contains fields not allowed for cloud_file")
		}
	default:
		return invalidParams("resource_ref.kind is invalid")
	}
	return nil
}

func validateProxyHandle(input ProxyHandleInput) error {
	if len(input.ProxyPath) == 0 || len(input.ProxyPath) > 2048 || !validProxyPath(input.ProxyPath) {
		return invalidParams("proxy_path is invalid")
	}
	if input.Method != "GET" && input.Method != "HEAD" {
		return invalidParams("method must be GET or HEAD")
	}
	if len(input.Range) == 0 || len(input.Range) > 256 || !proxyRangePattern.MatchString(input.Range) {
		return invalidParams("range is invalid")
	}
	if len(input.Headers) > 64 {
		return invalidParams("headers must contain at most 64 entries")
	}
	for name, value := range input.Headers {
		if !headerNamePattern.MatchString(name) || len(value) > 8192 {
			return invalidParams("headers contain an invalid entry")
		}
	}
	return nil
}

func validProxyPath(path string) bool {
	if strings.HasPrefix(path, "//") || proxySchemePattern.MatchString(path) {
		return false
	}
	for _, r := range path {
		if unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func validateExtensionInvoke(input ExtensionInvokeInput) error {
	if len(input.ExtensionID) == 0 || len(input.ExtensionID) > 128 || !extensionIDPattern.MatchString(input.ExtensionID) {
		return invalidParams("extension_id is invalid")
	}
	if !isJSONObject(input.Input) {
		return invalidParams("extension input must be a JSON object")
	}
	return nil
}

func requireID(field, value string) error {
	if value == "" || len(value) > 256 {
		return invalidParams(field + " must be 1-256 bytes")
	}
	return nil
}
