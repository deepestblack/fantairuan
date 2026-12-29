package liveprovider

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/deepestblack/fantairuan/generated/go/common"
	"github.com/deepestblack/fantairuan/generated/go/livedomain"
	"github.com/deepestblack/fantairuan/generated/go/liveproviderprotocol"
)

const (
	maxEPGChannels    = 50
	maxEPGRangeMillis = int64(7 * 24 * time.Hour / time.Millisecond)
)

type businessRequest struct {
	ID      string
	Method  string
	Context RequestContext
	Input   json.RawMessage
}

func decodeBusinessRequest(id string, params json.RawMessage) (businessRequest, error) {
	paramsObject, err := decodeObject(params)
	if err != nil {
		return businessRequest{}, invalidParams("params: %v", err)
	}
	if err := rejectUnknownKeys(paramsObject, "context", "input"); err != nil {
		return businessRequest{}, invalidParams("params: %v", err)
	}
	contextRaw, ok := paramsObject["context"]
	if !ok {
		return businessRequest{}, invalidParams("params.context is required")
	}
	inputRaw, ok := paramsObject["input"]
	if !ok {
		return businessRequest{}, invalidParams("params.input is required")
	}
	contextObject, err := decodeObject(contextRaw)
	if err != nil {
		return businessRequest{}, invalidParams("params.context: %v", err)
	}
	if err := rejectUnknownKeys(contextObject, "trace_id", "deadline_unix_ms", "live_source_id", "locale"); err != nil {
		return businessRequest{}, invalidParams("params.context: %v", err)
	}
	if _, ok := contextObject["source_id"]; ok {
		return businessRequest{}, invalidParams("params.context must use live_source_id, not source_id")
	}
	var context common.HostLiveBusinessContext
	if err := decodeStrict(contextRaw, &context); err != nil {
		return businessRequest{}, invalidParams("params.context: %v", err)
	}
	if strings.TrimSpace(context.TraceId) == "" {
		return businessRequest{}, invalidParams("params.context.trace_id is required")
	}
	if int64(context.DeadlineUnixMs) <= 0 {
		return businessRequest{}, invalidParams("params.context.deadline_unix_ms must be positive")
	}
	if context.LiveSourceId == "" {
		return businessRequest{}, invalidParams("params.context.live_source_id is required")
	}
	inputObject, err := decodeObject(inputRaw)
	if err != nil {
		return businessRequest{}, invalidParams("params.input: %v", err)
	}
	if _, ok := inputObject["live_source_id"]; ok {
		return businessRequest{}, invalidParams("params.input must not repeat live_source_id")
	}
	if _, ok := inputObject["source_id"]; ok {
		return businessRequest{}, invalidParams("params.input must not repeat source_id")
	}

	return businessRequest{
		ID:     id,
		Method: "",
		Context: RequestContext{
			TraceID:        context.TraceId,
			DeadlineUnixMs: int64(context.DeadlineUnixMs),
			LiveSourceID:   string(context.LiveSourceId),
			Locale:         localeValue(context.Locale),
		},
		Input: inputRaw,
	}, nil
}

func decodeInput[T any](raw json.RawMessage, label string, allowed ...string) (T, error) {
	var out T
	object, err := decodeObject(raw)
	if err != nil {
		return out, invalidParams("%s: %v", label, err)
	}
	if err := rejectUnknownKeys(object, allowed...); err != nil {
		return out, invalidParams("%s: %v", label, err)
	}
	if err := decodeStrict(raw, &out); err != nil {
		return out, invalidParams("%s: %v", label, err)
	}
	return out, nil
}

func validatePageRequest(raw json.RawMessage) (common.PageRequestCursor, error) {
	if len(raw) == 0 {
		return common.PageRequestCursor{}, invalidParams("page_request is required")
	}
	object, err := decodeObject(raw)
	if err != nil {
		return common.PageRequestCursor{}, invalidParams("page_request: %v", err)
	}
	if _, ok := object["page"]; ok {
		return common.PageRequestCursor{}, invalidParams("page_request must not mix cursor and page")
	}
	if err := rejectUnknownKeys(object, "cursor", "limit"); err != nil {
		return common.PageRequestCursor{}, invalidParams("page_request: %v", err)
	}
	var page common.PageRequestCursor
	if err := decodeStrict(raw, &page); err != nil {
		return common.PageRequestCursor{}, invalidParams("page_request: %v", err)
	}
	if page.Limit != nil && (*page.Limit < 1 || *page.Limit > 100) {
		return common.PageRequestCursor{}, invalidParams("limit must be between 1 and 100")
	}
	return page, nil
}

func validateEPGInput(input liveproviderprotocol.EpgGetInput) error {
	if len(input.ChannelExternalIds) < 1 || len(input.ChannelExternalIds) > maxEPGChannels {
		return invalidParams("channel_external_ids must contain 1 to %d channels", maxEPGChannels)
	}
	seen := make(map[common.Id]struct{}, len(input.ChannelExternalIds))
	for _, id := range input.ChannelExternalIds {
		if strings.TrimSpace(string(id)) == "" {
			return invalidParams("channel_external_ids must not contain empty IDs")
		}
		if _, duplicate := seen[id]; duplicate {
			return invalidParams("channel_external_ids must be unique")
		}
		seen[id] = struct{}{}
	}
	start := int64(input.StartAt)
	end := int64(input.EndAt)
	if end <= start {
		return invalidParams("end_at must be greater than start_at")
	}
	if end-start > maxEPGRangeMillis {
		return invalidParams("EPG range must not exceed 7 days")
	}
	return nil
}

func validateCatchUpInput(input liveproviderprotocol.ResolveCatchUpInput) error {
	if strings.TrimSpace(string(input.ChannelExternalId)) == "" {
		return invalidParams("channel_external_id must not be empty")
	}
	if int64(input.EndAt) <= int64(input.StartAt) {
		return invalidParams("end_at must be greater than start_at")
	}
	return nil
}

func validateResolveChannelInput(input liveproviderprotocol.ResolveChannelInput) error {
	if strings.TrimSpace(string(input.ChannelExternalId)) == "" {
		return invalidParams("channel_external_id must not be empty")
	}
	return nil
}

func validateRefreshStreamInput(input liveproviderprotocol.RefreshStreamInput) error {
	if strings.TrimSpace(string(input.ChannelExternalId)) == "" {
		return invalidParams("channel_external_id must not be empty")
	}
	if strings.TrimSpace(string(input.StreamId)) == "" {
		return invalidParams("stream_id must not be empty")
	}
	return nil
}

func localeValue(locale *common.Locale) string {
	if locale == nil {
		return ""
	}
	return string(*locale)
}

type liveSourceInfoWire struct {
	Name         string                        `json:"name"`
	InputFormats []string                      `json:"input_formats,omitempty"`
	Capabilities []livedomain.LiveCapabilityId `json:"capabilities"`
	Limits       map[string]any                `json:"limits,omitempty"`
}

func wireSourceInfo(info livedomain.LiveSourceInfo) liveSourceInfoWire {
	capabilities := info.Capabilities
	if capabilities == nil {
		capabilities = []livedomain.LiveCapabilityId{}
	}
	return liveSourceInfoWire{
		Name:         info.Name,
		InputFormats: info.InputFormats,
		Capabilities: capabilities,
		Limits:       info.Limits,
	}
}

type liveChannelWire struct {
	ExternalID      common.Id       `json:"external_id"`
	Name            string          `json:"name"`
	Number          *int            `json:"number,omitempty"`
	LogoURL         *common.HttpUri `json:"logo_url,omitempty"`
	GroupExternalID *common.Id      `json:"group_external_id,omitempty"`
	EPGID           *string         `json:"epg_id,omitempty"`
	Aliases         []string        `json:"aliases,omitempty"`
}

func wireLiveChannel(channel livedomain.LiveChannel) liveChannelWire {
	return liveChannelWire{
		ExternalID:      channel.ExternalId,
		Name:            channel.Name,
		Number:          channel.Number,
		LogoURL:         channel.LogoUrl,
		GroupExternalID: channel.GroupExternalId,
		EPGID:           channel.EpgId,
		Aliases:         channel.Aliases,
	}
}

func validateLiveChannel(channel livedomain.LiveChannel) error {
	if strings.TrimSpace(string(channel.ExternalId)) == "" {
		return fmt.Errorf("live channel external_id is empty")
	}
	if strings.TrimSpace(channel.Name) == "" {
		return fmt.Errorf("live channel %q name is empty", channel.ExternalId)
	}
	return nil
}

type epgProgramWire struct {
	ExternalID        *common.Id       `json:"external_id,omitempty"`
	ChannelExternalID common.Id        `json:"channel_external_id"`
	Title             string           `json:"title"`
	StartAt           common.Timestamp `json:"start_at"`
	EndAt             common.Timestamp `json:"end_at"`
	Description       *string          `json:"description,omitempty"`
	Category          *string          `json:"category,omitempty"`
}

func wireEPGProgram(program livedomain.EPGProgram) (epgProgramWire, error) {
	if strings.TrimSpace(string(program.ChannelExternalId)) == "" {
		return epgProgramWire{}, fmt.Errorf("EPG program channel_external_id is empty")
	}
	if strings.TrimSpace(program.Title) == "" {
		return epgProgramWire{}, fmt.Errorf("EPG program %q title is empty", program.ChannelExternalId)
	}
	if int64(program.EndAt) <= int64(program.StartAt) {
		return epgProgramWire{}, fmt.Errorf("EPG program %q end_at must be greater than start_at", program.ChannelExternalId)
	}
	return epgProgramWire{
		ExternalID:        program.ExternalId,
		ChannelExternalID: program.ChannelExternalId,
		Title:             program.Title,
		StartAt:           program.StartAt,
		EndAt:             program.EndAt,
		Description:       program.Description,
		Category:          program.Category,
	}, nil
}

type pageResultWire[T any] struct {
	Items      []T     `json:"items"`
	Total      *int64  `json:"total,omitempty"`
	HasMore    bool    `json:"has_more"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

func wirePageResult[T any](page PageResult[T]) (pageResultWire[T], error) {
	items := page.Items
	if items == nil {
		items = []T{}
	}
	if page.Total != nil && *page.Total < 0 {
		return pageResultWire[T]{}, fmt.Errorf("page total must be non-negative")
	}
	if page.HasMore {
		if page.NextCursor == nil || *page.NextCursor == "" {
			return pageResultWire[T]{}, fmt.Errorf("has_more requires next_cursor")
		}
	} else if page.NextCursor != nil {
		return pageResultWire[T]{}, fmt.Errorf("next_cursor must be absent when has_more is false")
	}
	if page.NextCursor != nil && utf8.RuneCountInString(*page.NextCursor) > 2048 {
		return pageResultWire[T]{}, fmt.Errorf("next_cursor exceeds 2048 characters")
	}
	return pageResultWire[T]{
		Items:      items,
		Total:      page.Total,
		HasMore:    page.HasMore,
		NextCursor: page.NextCursor,
	}, nil
}

type catchUpWire struct {
	Mode     livedomain.CatchUpCapabilityMode `json:"mode"`
	WindowMs common.DurationMs                `json:"window_ms"`
}

type liveStreamWire struct {
	StreamID  common.Id                     `json:"stream_id"`
	Protocol  livedomain.LiveStreamProtocol `json:"protocol"`
	URL       *common.MediaUri              `json:"url,omitempty"`
	Headers   common.Headers                `json:"headers,omitempty"`
	ExpiresAt *common.Timestamp             `json:"expires_at,omitempty"`
	Priority  int                           `json:"priority"`
	UserAgent *string                       `json:"user_agent,omitempty"`
	Metadata  common.Metadata               `json:"metadata,omitempty"`
}

func wireLiveStream(stream livedomain.LiveStream) liveStreamWire {
	return liveStreamWire{
		StreamID:  stream.StreamId,
		Protocol:  stream.Protocol,
		URL:       stream.Url,
		Headers:   stream.Headers,
		ExpiresAt: stream.ExpiresAt,
		Priority:  stream.Priority,
		UserAgent: stream.UserAgent,
		Metadata:  stream.Metadata,
	}
}

func validateLiveStream(stream livedomain.LiveStream) error {
	if strings.TrimSpace(string(stream.StreamId)) == "" {
		return fmt.Errorf("live stream stream_id is empty")
	}
	if !validLiveStreamProtocol(stream.Protocol) {
		return fmt.Errorf("live stream %q protocol %q is invalid", stream.StreamId, stream.Protocol)
	}
	if stream.Url == nil || strings.TrimSpace(string(*stream.Url)) == "" {
		return fmt.Errorf("live stream %q url is empty", stream.StreamId)
	}
	return nil
}

func validLiveStreamProtocol(protocol livedomain.LiveStreamProtocol) bool {
	switch protocol {
	case livedomain.LiveStreamProtocolDash,
		livedomain.LiveStreamProtocolHls,
		livedomain.LiveStreamProtocolMpegts,
		livedomain.LiveStreamProtocolOther,
		livedomain.LiveStreamProtocolRtmp,
		livedomain.LiveStreamProtocolRtsp:
		return true
	default:
		return false
	}
}

type resolveChannelWire struct {
	Streams          []liveStreamWire `json:"streams"`
	RefreshSupported bool             `json:"refresh_supported"`
	CatchUp          *catchUpWire     `json:"catch_up,omitempty"`
}

func wireResolveChannel(result livedomain.ResolveChannelResult, allowCatchUp bool) (resolveChannelWire, error) {
	if len(result.Streams) > 32 {
		return resolveChannelWire{}, fmt.Errorf("resolve result exceeds 32 streams")
	}
	if !allowCatchUp && result.CatchUp != nil {
		return resolveChannelWire{}, fmt.Errorf("resolve_catchup result must not contain catch_up")
	}
	streams := result.Streams
	if streams == nil {
		streams = []livedomain.LiveStream{}
	}
	wireStreams := make([]liveStreamWire, 0, len(streams))
	seenStreamIDs := make(map[string]struct{}, len(streams))
	for _, stream := range streams {
		if err := validateLiveStream(stream); err != nil {
			return resolveChannelWire{}, err
		}
		streamID := string(stream.StreamId)
		if _, duplicate := seenStreamIDs[streamID]; duplicate {
			return resolveChannelWire{}, fmt.Errorf("resolve result contains duplicate stream_id %q", streamID)
		}
		seenStreamIDs[streamID] = struct{}{}
		wireStreams = append(wireStreams, wireLiveStream(stream))
	}
	var catchUp *catchUpWire
	if allowCatchUp && result.CatchUp != nil {
		catchUp = &catchUpWire{Mode: result.CatchUp.Mode, WindowMs: result.CatchUp.WindowMs}
	}
	return resolveChannelWire{
		Streams:          wireStreams,
		RefreshSupported: result.RefreshSupported,
		CatchUp:          catchUp,
	}, nil
}
