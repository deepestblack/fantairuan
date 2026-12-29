package spider

import (
	"context"
	"encoding/json"

	"github.com/deepestblack/fantairuan/generated/go/voddomain"
)

type fakeSpider struct {
	searchResult  PageResult[MediaItem]
	resolveResult ResolveResult
	resolveSet    bool
	homeFunc      func(context.Context, Request[HomeGetInput]) (HomeResult, error)
	configureFunc func(context.Context, Request[SourceConfigureInput]) (SourceInfo, error)
}

func sampleMediaItem() MediaItem {
	year := 2024
	rating := 8.8
	return MediaItem{
		ExternalID: "1001",
		Title:      "示例作品",
		Kind:       MediaKindSeries,
		Year:       &year,
		CoverURL:   "https://img.example.com/1001.jpg",
		Rating:     &rating,
		Area:       []string{"中国大陆"},
		Genres:     []string{"剧情"},
	}
}

func sampleSourceInfo() SourceInfo {
	return SourceInfo{
		SourceID:           "src-1",
		SourceDefinitionID: "maccms",
		Name:               "示例站",
		BaseURL:            "https://example.com",
		Capabilities:       []string{"search", "detail"},
		Search:             voddomain.SearchDeclaration{Supported: true},
		EpisodeLoading:     "eager",
	}
}

func sampleEpisodeGroup() EpisodeGroup {
	return EpisodeGroup{
		ExternalID: "g1",
		Name:       "线路一",
		Episodes: []Episode{{
			ExternalID: "e1",
			Index:      1,
			Name:       "第1集",
			Resource: ResourceRef{
				ID:   "r1",
				Kind: "external_url",
				URI:  "https://example.com/1.mp4",
			},
		}},
	}
}

func (f *fakeSpider) SourceConfigure(ctx context.Context, req Request[SourceConfigureInput]) (SourceInfo, error) {
	if f.configureFunc != nil {
		return f.configureFunc(ctx, req)
	}
	return sampleSourceInfo(), nil
}

func (f *fakeSpider) SourceRelease(context.Context, Request[SourceReleaseInput]) (SourceReleaseResult, error) {
	return SourceReleaseResult{Released: true}, nil
}

func (f *fakeSpider) HomeGet(ctx context.Context, req Request[HomeGetInput]) (HomeResult, error) {
	if f.homeFunc != nil {
		return f.homeFunc(ctx, req)
	}
	return HomeResult{Sections: []HomeSection{
		NewMediaSection("latest", "最新", HomeSectionTypeMediaList, []MediaItem{sampleMediaItem()}),
	}}, nil
}

func (f *fakeSpider) CatalogGetCategories(context.Context, Request[CatalogGetCategoriesInput]) ([]Category, error) {
	return []Category{{ExternalID: "1", Name: "电影"}}, nil
}

func (f *fakeSpider) CatalogGetContent(context.Context, Request[CatalogGetContentInput]) (PageResult[MediaItem], error) {
	return PageResult[MediaItem]{Items: []MediaItem{sampleMediaItem()}}, nil
}

func (f *fakeSpider) CatalogGetFilters(context.Context, Request[CatalogGetFiltersInput]) ([]FilterSchema, error) {
	return []FilterSchema{{Key: "year", Label: "年份", Type: "select"}}, nil
}

func (f *fakeSpider) Search(context.Context, Request[SearchInput]) (PageResult[MediaItem], error) {
	return f.searchResult, nil
}

func (f *fakeSpider) MediaGetDetail(context.Context, Request[MediaGetDetailInput]) (MediaDetail, error) {
	return MediaDetail{
		Media:         sampleMediaItem(),
		EpisodeGroups: []EpisodeGroup{sampleEpisodeGroup()},
	}, nil
}

func (f *fakeSpider) PlaybackGetSources(context.Context, Request[PlaybackGetSourcesInput]) (EpisodeGroup, error) {
	return sampleEpisodeGroup(), nil
}

func (f *fakeSpider) PlaybackResolve(context.Context, Request[PlaybackResolveInput]) (ResolveResult, error) {
	if !f.resolveSet {
		return NewCandidatesResult([]VODMediaCandidate{{
			ID:       "c1",
			Protocol: "https",
			Delivery: "direct",
			URL:      "https://example.com/1.mp4",
		}}), nil
	}
	return f.resolveResult, nil
}

func (f *fakeSpider) ProxyHandle(context.Context, Request[ProxyHandleInput]) (ProxyResponse, error) {
	return ProxyResponse{Status: 200, Headers: map[string]string{}}, nil
}

func (f *fakeSpider) ExtensionInvoke(context.Context, Request[ExtensionInvokeInput]) (json.RawMessage, error) {
	return json.RawMessage(`{"ok":true}`), nil
}
