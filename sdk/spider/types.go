package spider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/deepestblack/fantairuan/generated/go/protocol"
	"github.com/deepestblack/fantairuan/generated/go/voddomain"
)

const (
	ProtocolVersion      = "2.0.0"
	SchemaVersion        = "2.0.0"
	CapabilityAPIVersion = "1.0.0"
)

type RequestContext struct {
	TraceID        string `json:"trace_id"`
	DeadlineUnixMs int64  `json:"deadline_unix_ms,omitempty"`
	SourceID       string `json:"source_id,omitempty"`
	LiveSourceID   string `json:"live_source_id,omitempty"`
	Locale         string `json:"locale,omitempty"`
}

// Limits 对应 system.initialize 下发的运行时限额（framework.md §22.3）。
type Limits struct {
	MaxMessageBytes            int `json:"max_message_bytes"`
	MaxConcurrentRequests      int `json:"max_concurrent_requests"`
	MaxInflightCapabilityCalls int `json:"max_inflight_capability_calls"`
	DefaultTimeoutMs           int `json:"default_timeout_ms"`
	HTTPBodyMaxBytes           int `json:"http_body_max_bytes"`
}

// InitializeInput 是 system.initialize 的完整 input。
type InitializeInput struct {
	HostVersion               string         `json:"host_version"`
	SupportedProtocolVersions []string       `json:"supported_protocol_versions"`
	PluginConfig              map[string]any `json:"plugin_config"`
	Limits                    Limits         `json:"limits"`
}

type HTTPRequest struct {
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	Headers         map[string]string `json:"headers,omitempty"`
	BodyBase64      string            `json:"body_base64,omitempty"`
	TimeoutMs       int               `json:"timeout_ms,omitempty"`
	FollowRedirects *bool             `json:"follow_redirects,omitempty"`
	// Retry 为 false 时 Host 不自动重试，嗅探测速用，避免退避污染延迟。
	Retry *bool `json:"retry,omitempty"`
}

type HTTPResponse struct {
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers"`
	BodyBase64 string            `json:"body_base64"`
	FinalURL   string            `json:"final_url"`
	Redirects  []string          `json:"redirects"`
}

type SourceInfo struct {
	SourceID           string                      `json:"source_id"`
	SourceDefinitionID string                      `json:"source_definition_id"`
	Name               string                      `json:"name"`
	BaseURL            string                      `json:"base_url,omitempty"`
	Description        string                      `json:"description,omitempty"`
	IconURL            string                      `json:"icon_url,omitempty"`
	Capabilities       []string                    `json:"capabilities"`
	Search             voddomain.SearchDeclaration `json:"search"`
	EpisodeLoading     string                      `json:"episode_loading"`
	Metadata           map[string]json.RawMessage  `json:"metadata,omitempty"`
}

func (s SourceInfo) MarshalJSON() ([]byte, error) {
	capabilities := s.Capabilities
	if capabilities == nil {
		capabilities = []string{}
	}
	return json.Marshal(struct {
		SourceID           string                      `json:"source_id"`
		SourceDefinitionID string                      `json:"source_definition_id"`
		Name               string                      `json:"name"`
		BaseURL            string                      `json:"base_url,omitempty"`
		Description        string                      `json:"description,omitempty"`
		IconURL            string                      `json:"icon_url,omitempty"`
		Capabilities       []string                    `json:"capabilities"`
		Search             voddomain.SearchDeclaration `json:"search"`
		EpisodeLoading     string                      `json:"episode_loading"`
		Metadata           map[string]json.RawMessage  `json:"metadata,omitempty"`
	}{
		SourceID:           s.SourceID,
		SourceDefinitionID: s.SourceDefinitionID,
		Name:               s.Name,
		BaseURL:            s.BaseURL,
		Description:        s.Description,
		IconURL:            s.IconURL,
		Capabilities:       capabilities,
		Search:             s.Search,
		EpisodeLoading:     s.EpisodeLoading,
		Metadata:           s.Metadata,
	})
}

type Category struct {
	ExternalID       string `json:"external_id"`
	Name             string `json:"name"`
	ParentExternalID string `json:"parent_external_id,omitempty"`
	Order            int    `json:"order,omitempty"`
	HasFilters       bool   `json:"has_filters,omitempty"`
}

// PageRequest is cursor pagination (protocol 2.0 breaking change):
// first batch leaves Cursor empty, later batches pass NextCursor verbatim.
type PageRequest struct {
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type PageResult[T any] struct {
	Items      []T    `json:"items"`
	Total      *int64 `json:"total,omitempty"`
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor,omitempty"`
}

func (p PageResult[T]) MarshalJSON() ([]byte, error) {
	items := p.Items
	if items == nil {
		items = []T{}
	}
	return json.Marshal(struct {
		Items      []T    `json:"items"`
		Total      *int64 `json:"total,omitempty"`
		HasMore    bool   `json:"has_more"`
		NextCursor string `json:"next_cursor,omitempty"`
	}{Items: items, Total: p.Total, HasMore: p.HasMore, NextCursor: p.NextCursor})
}

type SortOption struct {
	Key       string `json:"key"`
	Direction string `json:"direction"`
}

type FilterValue struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

type FilterOption struct {
	Value    json.RawMessage `json:"value"`
	Label    string          `json:"label"`
	Disabled bool            `json:"disabled,omitempty"`
}

type FilterDependency struct {
	Key    string            `json:"key"`
	Values []json.RawMessage `json:"values"`
}

type FilterSchema struct {
	Key          string            `json:"key"`
	Label        string            `json:"label"`
	Type         string            `json:"type"`
	Required     bool              `json:"required"`
	Multiple     bool              `json:"multiple,omitempty"`
	Options      []FilterOption    `json:"options,omitempty"`
	DefaultValue json.RawMessage   `json:"default_value,omitempty"`
	Placeholder  string            `json:"placeholder,omitempty"`
	DependsOn    *FilterDependency `json:"depends_on,omitempty"`
	Min          *float64          `json:"min,omitempty"`
	Max          *float64          `json:"max,omitempty"`
	Step         *float64          `json:"step,omitempty"`
	ValueType    string            `json:"value_type,omitempty"`
}

type MediaKind string

const (
	MediaKindMovie       MediaKind = "movie"
	MediaKindSeries      MediaKind = "series"
	MediaKindAnime       MediaKind = "anime"
	MediaKindVariety     MediaKind = "variety"
	MediaKindDocumentary MediaKind = "documentary"
	MediaKindOther       MediaKind = "other"
)

type MediaItem struct {
	ExternalID  string                     `json:"external_id"`
	IDNamespace string                     `json:"id_namespace,omitempty"`
	Title       string                     `json:"title"`
	Subtitle    string                     `json:"subtitle,omitempty"`
	Kind        MediaKind                  `json:"kind"`
	Year        *int                       `json:"year,omitempty"`
	CoverURL    string                     `json:"cover_url,omitempty"`
	PlayURL     string                     `json:"play_url,omitempty"`
	Rating      *float64                   `json:"rating,omitempty"`
	Summary     string                     `json:"summary,omitempty"`
	Area        []string                   `json:"area,omitempty"`
	Genres      []string                   `json:"genres,omitempty"`
	Metadata    map[string]json.RawMessage `json:"metadata,omitempty"`
}

type HomeSectionType string

const (
	HomeSectionTypeMediaList     HomeSectionType = "media_list"
	HomeSectionTypeBanner        HomeSectionType = "banner"
	HomeSectionTypeCategoryEntry HomeSectionType = "category_entry"
)

// HomeSection 的 items 是必填数组，元素类型由 type 决定：
// media_list/banner 使用 MediaItems，category_entry 使用 Categories。
// 使用 NewMediaSection/NewCategorySection 构造，避免 type 与 items 不一致。
// CategoryExternalID 只用于 media_list：声明该行的分类后，Host 可在首页继续翻页加载。
type HomeSection struct {
	ID                 string
	Title              string
	Type               HomeSectionType
	MediaItems         []MediaItem
	Categories         []Category
	CategoryExternalID string
}

func NewMediaSection(id, title string, sectionType HomeSectionType, items []MediaItem) HomeSection {
	if sectionType != HomeSectionTypeBanner {
		sectionType = HomeSectionTypeMediaList
	}
	return HomeSection{ID: id, Title: title, Type: sectionType, MediaItems: items}
}

func NewCategorySection(id, title string, items []Category) HomeSection {
	return HomeSection{ID: id, Title: title, Type: HomeSectionTypeCategoryEntry, Categories: items}
}

func (s HomeSection) MarshalJSON() ([]byte, error) {
	var items any
	switch s.Type {
	case HomeSectionTypeMediaList, HomeSectionTypeBanner:
		if s.Categories != nil {
			return nil, errors.New("media home section must not contain categories")
		}
		if s.MediaItems == nil {
			s.MediaItems = []MediaItem{}
		}
		items = s.MediaItems
	case HomeSectionTypeCategoryEntry:
		if s.MediaItems != nil {
			return nil, errors.New("category home section must not contain media items")
		}
		if s.Categories == nil {
			s.Categories = []Category{}
		}
		items = s.Categories
	default:
		return nil, fmt.Errorf("invalid home section type %q", s.Type)
	}
	return json.Marshal(struct {
		ID                 string          `json:"id"`
		Title              string          `json:"title,omitempty"`
		Type               HomeSectionType `json:"type"`
		CategoryExternalID string          `json:"category_external_id,omitempty"`
		Items              any             `json:"items"`
	}{ID: s.ID, Title: s.Title, Type: s.Type, CategoryExternalID: s.CategoryExternalID, Items: items})
}

func (s *HomeSection) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID                 *string          `json:"id"`
		Title              *string          `json:"title"`
		Type               *HomeSectionType `json:"type"`
		CategoryExternalID *string          `json:"category_external_id"`
		Items              json.RawMessage  `json:"items"`
	}
	if err := decodeStrict(data, &raw); err != nil {
		return err
	}
	if raw.ID == nil || raw.Type == nil || !isJSONArray(raw.Items) {
		return errors.New("home section requires id, type and items array")
	}
	section := HomeSection{ID: *raw.ID}
	if raw.Title != nil {
		section.Title = *raw.Title
	}
	if raw.CategoryExternalID != nil {
		section.CategoryExternalID = *raw.CategoryExternalID
	}
	section.Type = *raw.Type
	switch section.Type {
	case HomeSectionTypeMediaList, HomeSectionTypeBanner:
		if err := decodeStrict(raw.Items, &section.MediaItems); err != nil {
			return err
		}
	case HomeSectionTypeCategoryEntry:
		if err := decodeStrict(raw.Items, &section.Categories); err != nil {
			return err
		}
	default:
		return fmt.Errorf("invalid home section type %q", section.Type)
	}
	*s = section
	return nil
}

type HomeResult struct {
	Sections []HomeSection `json:"sections"`
}

func (h HomeResult) MarshalJSON() ([]byte, error) {
	sections := h.Sections
	if sections == nil {
		sections = []HomeSection{}
	}
	return json.Marshal(struct {
		Sections []HomeSection `json:"sections"`
	}{Sections: sections})
}

type ResourceRef struct {
	ID              string                     `json:"id"`
	Kind            string                     `json:"kind"`
	Provider        string                     `json:"provider,omitempty"`
	ExternalID      string                     `json:"external_id,omitempty"`
	ParentID        string                     `json:"parent_id,omitempty"`
	URI             string                     `json:"uri,omitempty"`
	ParserURI       string                     `json:"parser_uri,omitempty"`
	CloudResourceID string                     `json:"cloud_resource_id,omitempty"`
	AccountHandle   string                     `json:"account_handle,omitempty"`
	Metadata        map[string]json.RawMessage `json:"metadata,omitempty"`
}

type Episode struct {
	ExternalID string      `json:"external_id"`
	Index      int         `json:"index"`
	Name       string      `json:"name"`
	Size       *int64      `json:"size,omitempty"`
	Resource   ResourceRef `json:"resource"`
}

type EpisodeGroup struct {
	ExternalID string    `json:"external_id"`
	Name       string    `json:"name"`
	Lazy       bool      `json:"lazy"`
	Episodes   []Episode `json:"episodes,omitempty"`
}

type Subtitle struct {
	ID       string `json:"id"`
	URL      string `json:"url,omitempty"`
	Language string `json:"language,omitempty"`
	Label    string `json:"label,omitempty"`
	Format   string `json:"format,omitempty"`
	Forced   bool   `json:"forced,omitempty"`
}

type DRMInfo struct {
	System     string            `json:"system"`
	LicenseURL string            `json:"license_url,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	Scheme     string            `json:"scheme,omitempty"`
}

type VODMediaCandidate struct {
	ID         string                     `json:"id"`
	Protocol   string                     `json:"protocol"`
	Delivery   string                     `json:"delivery"`
	URL        string                     `json:"url,omitempty"`
	Handle     string                     `json:"handle,omitempty"`
	ProxyPath  string                     `json:"proxy_path,omitempty"`
	Headers    map[string]string          `json:"headers,omitempty"`
	ExpiresAt  *int64                     `json:"expires_at,omitempty"`
	MIMEType   string                     `json:"mime_type,omitempty"`
	Container  string                     `json:"container,omitempty"`
	VideoCodec string                     `json:"video_codec,omitempty"`
	AudioCodec string                     `json:"audio_codec,omitempty"`
	Subtitles  []Subtitle                 `json:"subtitles,omitempty"`
	DRM        *DRMInfo                   `json:"drm,omitempty"`
	Metadata   map[string]json.RawMessage `json:"metadata,omitempty"`
}

type MediaDetail struct {
	Media         MediaItem                  `json:"media"`
	Description   string                     `json:"description,omitempty"`
	Credits       []Credit                   `json:"credits,omitempty"`
	Genres        []string                   `json:"genres,omitempty"`
	EpisodeGroups []EpisodeGroup             `json:"episode_groups"`
	Metadata      map[string]json.RawMessage `json:"metadata,omitempty"`
}

func (m MediaDetail) MarshalJSON() ([]byte, error) {
	groups := m.EpisodeGroups
	if groups == nil {
		groups = []EpisodeGroup{}
	}
	return json.Marshal(struct {
		Media         MediaItem                  `json:"media"`
		Description   string                     `json:"description,omitempty"`
		Credits       []Credit                   `json:"credits,omitempty"`
		Genres        []string                   `json:"genres,omitempty"`
		EpisodeGroups []EpisodeGroup             `json:"episode_groups"`
		Metadata      map[string]json.RawMessage `json:"metadata,omitempty"`
	}{
		Media:         m.Media,
		Description:   m.Description,
		Credits:       m.Credits,
		Genres:        m.Genres,
		EpisodeGroups: groups,
		Metadata:      m.Metadata,
	})
}

type Credit struct {
	Name       string `json:"name"`
	Role       string `json:"role,omitempty"`
	AvatarURL  string `json:"avatar_url,omitempty"`
	ExternalID string `json:"external_id,omitempty"`
}

type SafeError struct {
	DomainCode string `json:"domain_code"`
	Message    string `json:"message,omitempty"`
}

type SourceHealth struct {
	Status        string     `json:"status"`
	CheckedAt     int64      `json:"checked_at"`
	LatencyMs     *int64     `json:"latency_ms,omitempty"`
	LastSuccessAt *int64     `json:"last_success_at,omitempty"`
	LastError     *SafeError `json:"last_error,omitempty"`
	Message       string     `json:"message,omitempty"`
}

// ResolveResult 是 tagged union：kind 必填，只能出现 candidates 或
// resource_refs 其中一个属性。只有 kind 的空结果是合法的。
type ResolveResult struct {
	Kind         voddomain.ResolvePlayResultKind
	Candidates   []VODMediaCandidate
	ResourceRefs []ResourceRef
}

func NewCandidatesResult(items []VODMediaCandidate) ResolveResult {
	if items == nil {
		items = []VODMediaCandidate{}
	}
	return ResolveResult{Kind: voddomain.ResolvePlayResultKindCandidates, Candidates: items}
}

func NewResourceRefsResult(items []ResourceRef) ResolveResult {
	if items == nil {
		items = []ResourceRef{}
	}
	return ResolveResult{Kind: voddomain.ResolvePlayResultKindResourceRefs, ResourceRefs: items}
}

func (r ResolveResult) ValidateUnion() error {
	if r.Candidates != nil && r.ResourceRefs != nil {
		return errors.New("resolve result must contain candidates or resource_refs, not both")
	}
	switch r.Kind {
	case voddomain.ResolvePlayResultKindCandidates:
		if r.ResourceRefs != nil {
			return errors.New("candidates result must not contain resource_refs")
		}
	case voddomain.ResolvePlayResultKindResourceRefs:
		if r.Candidates != nil {
			return errors.New("resource_refs result must not contain candidates")
		}
	default:
		return fmt.Errorf("resolve result kind %q is invalid", r.Kind)
	}
	return nil
}

func (r ResolveResult) MarshalJSON() ([]byte, error) {
	if err := r.ValidateUnion(); err != nil {
		return nil, err
	}
	if r.Candidates != nil {
		return json.Marshal(struct {
			Kind       voddomain.ResolvePlayResultKind `json:"kind"`
			Candidates []VODMediaCandidate             `json:"candidates"`
		}{Kind: r.Kind, Candidates: r.Candidates})
	}
	if r.ResourceRefs != nil {
		return json.Marshal(struct {
			Kind         voddomain.ResolvePlayResultKind `json:"kind"`
			ResourceRefs []ResourceRef                   `json:"resource_refs"`
		}{Kind: r.Kind, ResourceRefs: r.ResourceRefs})
	}
	return json.Marshal(struct {
		Kind voddomain.ResolvePlayResultKind `json:"kind"`
	}{Kind: r.Kind})
}

func (r *ResolveResult) UnmarshalJSON(data []byte) error {
	var raw struct {
		Kind         *voddomain.ResolvePlayResultKind `json:"kind"`
		Candidates   json.RawMessage                  `json:"candidates"`
		ResourceRefs json.RawMessage                  `json:"resource_refs"`
	}
	if err := decodeStrict(data, &raw); err != nil {
		return err
	}
	if raw.Kind == nil {
		return errors.New("resolve result kind is required")
	}
	if raw.Candidates != nil && raw.ResourceRefs != nil {
		return errors.New("resolve result must contain candidates or resource_refs, not both")
	}
	rejectNull := func(name string, value json.RawMessage) error {
		if value != nil && string(value) == "null" {
			return fmt.Errorf("%s must be an array, not null", name)
		}
		return nil
	}
	if err := rejectNull("candidates", raw.Candidates); err != nil {
		return err
	}
	if err := rejectNull("resource_refs", raw.ResourceRefs); err != nil {
		return err
	}
	result := ResolveResult{Kind: *raw.Kind}
	switch *raw.Kind {
	case voddomain.ResolvePlayResultKindCandidates:
		if raw.ResourceRefs != nil {
			return errors.New("candidates result must not contain resource_refs")
		}
		if raw.Candidates != nil {
			if err := json.Unmarshal(raw.Candidates, &result.Candidates); err != nil {
				return err
			}
			if result.Candidates == nil {
				result.Candidates = []VODMediaCandidate{}
			}
		}
	case voddomain.ResolvePlayResultKindResourceRefs:
		if raw.Candidates != nil {
			return errors.New("resource_refs result must not contain candidates")
		}
		if raw.ResourceRefs != nil {
			if err := json.Unmarshal(raw.ResourceRefs, &result.ResourceRefs); err != nil {
				return err
			}
			if result.ResourceRefs == nil {
				result.ResourceRefs = []ResourceRef{}
			}
		}
	default:
		return fmt.Errorf("resolve result kind %q is invalid", *raw.Kind)
	}
	*r = result
	return nil
}

// Describer optionally provides the runtime descriptor. Metadata.Descriptor
// is the static equivalent; at least one is required at startup.
type Describer interface {
	Describe(context.Context) (protocol.PluginDescriptor, error)
}

type Spider interface {
	SourceConfigure(ctx context.Context, req Request[SourceConfigureInput]) (SourceInfo, error)
	SourceRelease(ctx context.Context, req Request[SourceReleaseInput]) (SourceReleaseResult, error)
	HomeGet(ctx context.Context, req Request[HomeGetInput]) (HomeResult, error)
	CatalogGetCategories(ctx context.Context, req Request[CatalogGetCategoriesInput]) ([]Category, error)
	CatalogGetContent(ctx context.Context, req Request[CatalogGetContentInput]) (PageResult[MediaItem], error)
	CatalogGetFilters(ctx context.Context, req Request[CatalogGetFiltersInput]) ([]FilterSchema, error)
	Search(ctx context.Context, req Request[SearchInput]) (PageResult[MediaItem], error)
	MediaGetDetail(ctx context.Context, req Request[MediaGetDetailInput]) (MediaDetail, error)
	PlaybackGetSources(ctx context.Context, req Request[PlaybackGetSourcesInput]) (EpisodeGroup, error)
	PlaybackResolve(ctx context.Context, req Request[PlaybackResolveInput]) (ResolveResult, error)
	ProxyHandle(ctx context.Context, req Request[ProxyHandleInput]) (ProxyResponse, error)
	ExtensionInvoke(ctx context.Context, req Request[ExtensionInvokeInput]) (json.RawMessage, error)
}

type SourceConfigureInput struct {
	SourceDefinitionID string         `json:"source_definition_id"`
	Config             map[string]any `json:"config"`
	ConfigRevision     int64          `json:"config_revision"`
}

type SourceReleaseInput struct{}

type SourceReleaseResult struct {
	Released bool `json:"released"`
}

type HomeGetInput struct{}

type CatalogGetCategoriesInput struct{}

type CatalogGetContentInput struct {
	CategoryExternalID string        `json:"category_external_id"`
	PageRequest        PageRequest   `json:"page_request"`
	Filters            []FilterValue `json:"filters,omitempty"`
	Sort               []SortOption  `json:"sort,omitempty"`
}

type CatalogGetFiltersInput struct {
	CategoryExternalID string `json:"category_external_id"`
}

type CatalogGetCachePolicyInput struct {
	CategoryExternalID string        `json:"category_external_id"`
	PageRequest        PageRequest   `json:"page_request"`
	Filters            []FilterValue `json:"filters,omitempty"`
	Sort               []SortOption  `json:"sort,omitempty"`
}

type CachePolicyResult struct {
	TTLMs   int64 `json:"ttl_ms"`
	Refresh bool  `json:"refresh"`
}

// CachePolicyProvider is the optional implementation of
// vod.catalog.get_cache_policy. A source must also declare the "cache_policy"
// capability for the Host to consult it.
type CachePolicyProvider interface {
	CatalogGetCachePolicy(ctx context.Context, req Request[CatalogGetCachePolicyInput]) (CachePolicyResult, error)
}

type SearchInput struct {
	Keyword     string        `json:"keyword"`
	PageRequest PageRequest   `json:"page_request"`
	Filters     []FilterValue `json:"filters,omitempty"`
}

type MediaGetDetailInput struct {
	ExternalID  string `json:"external_id"`
	IDNamespace string `json:"id_namespace,omitempty"`
}

type PlaybackGetSourcesInput struct {
	MediaExternalID        string `json:"media_external_id"`
	IDNamespace            string `json:"id_namespace,omitempty"`
	EpisodeGroupExternalID string `json:"episode_group_external_id"`
}

type PlaybackResolveInput struct {
	ResourceRef ResourceRef `json:"resource_ref"`
}

type ProxyHandleInput struct {
	ProxyPath string            `json:"proxy_path"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers,omitempty"`
	Range     string            `json:"range"`
}

type ProxyResponse struct {
	Status        int               `json:"status"`
	Headers       map[string]string `json:"headers"`
	BodyBase64    string            `json:"body_base64"`
	ContentLength *int64            `json:"content_length,omitempty"`
}

type ExtensionInvokeInput struct {
	ExtensionID string          `json:"extension_id"`
	Input       json.RawMessage `json:"input"`
}

type Capabilities interface {
	HTTP(ctx context.Context, req HTTPRequest) (HTTPResponse, error)
	// Secret reads one sensitive field of the Source bound to the current call
	// context (T-23). Only fields declared `secret: true` in this plugin's
	// source_definition config_schema can be read; another plugin's Source, or a
	// parent call without source scope, is rejected with PERMISSION_DENIED.
	// An empty value means the user has not configured the field yet.
	Secret(ctx context.Context, field string) (string, error)
}

// CapabilityScope 用于无父请求的后台 Capability 调用（framework.md §22.2）。
// 插件应通过 WithCapabilityScope 把 Source 作用域附加到后台任务 context。
type CapabilityScope struct {
	SourceID     string
	LiveSourceID string
	TraceID      string
}

type capabilitiesContextKey struct{}
type capabilityScopeKey struct{}
type pluginConfigContextKey struct{}

func CapabilitiesFromContext(ctx context.Context) Capabilities {
	capabilities, _ := ctx.Value(capabilitiesContextKey{}).(Capabilities)
	return capabilities
}

// WithCapabilities 把能力实现注入 context，供插件单测与本地 harness
// 模拟宿主；生产路径由 wasm dispatch 注入，插件代码不应自行调用。
func WithCapabilities(ctx context.Context, capabilities Capabilities) context.Context {
	return context.WithValue(ctx, capabilitiesContextKey{}, capabilities)
}

// PluginConfigFromContext returns the plugin-level config sent during initialize.
func PluginConfigFromContext(ctx context.Context) map[string]any {
	config, _ := ctx.Value(pluginConfigContextKey{}).(map[string]any)
	return config
}

// WithCapabilityScope 为后台 Capability 调用附加 Source 作用域。
func WithCapabilityScope(ctx context.Context, scope CapabilityScope) context.Context {
	return context.WithValue(ctx, capabilityScopeKey{}, scope)
}

func Deadline(ctx context.Context) time.Time {
	if deadline, ok := ctx.Deadline(); ok {
		return deadline
	}
	return time.Now().Add(15 * time.Second)
}

type BusinessError struct {
	DomainCode   string
	Message      string
	Retryable    bool
	RetryAfterMs int
	Details      map[string]any
	Err          error
}

func (e *BusinessError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.DomainCode, e.Message, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.DomainCode, e.Message)
}

func (e *BusinessError) Unwrap() error { return e.Err }
