package abi

import (
	"context"
	"encoding/json"

	"github.com/deepestblack/fantairuan/generated/go/protocol"
	"github.com/deepestblack/fantairuan/sdk/spider"
)

// UnsupportedVODPlugin satisfies the ABI registry's VOD requirement for
// Live-only or tooling embeds: the module carries one provider, and the VOD half
// is explicitly unsupported.
type UnsupportedVODPlugin struct{}

func (UnsupportedVODPlugin) Describe(context.Context) (protocol.PluginDescriptor, error) {
	return protocol.PluginDescriptor{}, nil
}

func (UnsupportedVODPlugin) SourceConfigure(context.Context, spider.Request[spider.SourceConfigureInput]) (spider.SourceInfo, error) {
	return spider.SourceInfo{}, unsupportedVOD()
}

func (UnsupportedVODPlugin) SourceRelease(context.Context, spider.Request[spider.SourceReleaseInput]) (spider.SourceReleaseResult, error) {
	return spider.SourceReleaseResult{}, unsupportedVOD()
}

func (UnsupportedVODPlugin) HomeGet(context.Context, spider.Request[spider.HomeGetInput]) (spider.HomeResult, error) {
	return spider.HomeResult{}, unsupportedVOD()
}

func (UnsupportedVODPlugin) CatalogGetCategories(context.Context, spider.Request[spider.CatalogGetCategoriesInput]) ([]spider.Category, error) {
	return nil, unsupportedVOD()
}

func (UnsupportedVODPlugin) CatalogGetContent(context.Context, spider.Request[spider.CatalogGetContentInput]) (spider.PageResult[spider.MediaItem], error) {
	return spider.PageResult[spider.MediaItem]{}, unsupportedVOD()
}

func (UnsupportedVODPlugin) CatalogGetFilters(context.Context, spider.Request[spider.CatalogGetFiltersInput]) ([]spider.FilterSchema, error) {
	return nil, unsupportedVOD()
}

func (UnsupportedVODPlugin) Search(context.Context, spider.Request[spider.SearchInput]) (spider.PageResult[spider.MediaItem], error) {
	return spider.PageResult[spider.MediaItem]{}, unsupportedVOD()
}

func (UnsupportedVODPlugin) MediaGetDetail(context.Context, spider.Request[spider.MediaGetDetailInput]) (spider.MediaDetail, error) {
	return spider.MediaDetail{}, unsupportedVOD()
}

func (UnsupportedVODPlugin) PlaybackGetSources(context.Context, spider.Request[spider.PlaybackGetSourcesInput]) (spider.EpisodeGroup, error) {
	return spider.EpisodeGroup{}, unsupportedVOD()
}

func (UnsupportedVODPlugin) PlaybackResolve(context.Context, spider.Request[spider.PlaybackResolveInput]) (spider.ResolveResult, error) {
	return spider.ResolveResult{}, unsupportedVOD()
}

func (UnsupportedVODPlugin) ProxyHandle(context.Context, spider.Request[spider.ProxyHandleInput]) (spider.ProxyResponse, error) {
	return spider.ProxyResponse{}, unsupportedVOD()
}

func (UnsupportedVODPlugin) ExtensionInvoke(context.Context, spider.Request[spider.ExtensionInvokeInput]) (json.RawMessage, error) {
	return nil, unsupportedVOD()
}

func unsupportedVOD() error {
	return &spider.BusinessError{DomainCode: "UNSUPPORTED_CAPABILITY", Message: "live-only conformance plugin"}
}
