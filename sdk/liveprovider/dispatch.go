package liveprovider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/deepestblack/fantairuan/generated/go/common"
	"github.com/deepestblack/fantairuan/generated/go/livedomain"
	"github.com/deepestblack/fantairuan/generated/go/liveproviderprotocol"
)

func (r *pluginRuntime) callLive(ctx context.Context, request businessRequest) (result any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			logLine(r.log, "plugin panic: %v (request %s)", recovered, request.ID)
			result = nil
			err = &BusinessError{
				DomainCode: common.DomainCodeINTERNALERROR,
				Message:    "plugin internal error",
			}
		}
	}()

	switch request.Method {
	case string(liveproviderprotocol.MethodNameValueLiveSourceConfigure):
		input, decodeErr := decodeInput[liveproviderprotocol.SourceConfigureInput](
			request.Input,
			"params.input",
			"source_definition_id",
			"config",
			"config_revision",
		)
		if decodeErr != nil {
			return nil, decodeErr
		}
		if input.Config == nil {
			return nil, invalidParams("params.input.config must be an object")
		}
		info, callErr := r.provider.SourceConfigure(ctx, Request[liveproviderprotocol.SourceConfigureInput]{
			Context: request.Context,
			Input:   input,
		})
		if callErr != nil {
			return nil, callErr
		}
		return wireSourceInfo(info), nil

	case string(liveproviderprotocol.MethodNameValueLiveSourceRelease):
		input, decodeErr := decodeInput[liveproviderprotocol.SourceReleaseInput](request.Input, "params.input")
		if decodeErr != nil {
			return nil, decodeErr
		}
		released, callErr := r.provider.SourceRelease(ctx, Request[liveproviderprotocol.SourceReleaseInput]{
			Context: request.Context,
			Input:   input,
		})
		if callErr != nil {
			return nil, callErr
		}
		return map[string]bool{"released": released.Released}, nil

	case string(liveproviderprotocol.MethodNameValueLiveCatalogGetChannels):
		input, decodeErr := decodePagedInput[liveproviderprotocol.GetChannelsInput](
			request.Input,
			"params.input",
			"revision",
			"changed_since_revision",
			"group_external_id",
			"keyword",
			"page_request",
		)
		if decodeErr != nil {
			return nil, decodeErr
		}
		page, callErr := r.provider.CatalogGetChannels(ctx, Request[liveproviderprotocol.GetChannelsInput]{
			Context: request.Context,
			Input:   input,
		})
		if callErr != nil {
			return nil, callErr
		}
		items := make([]liveChannelWire, 0, len(page.Items))
		for _, channel := range page.Items {
			if err := validateLiveChannel(channel); err != nil {
				return nil, invalidProviderResponse(request.Method, err)
			}
			items = append(items, wireLiveChannel(channel))
		}
		wireResult, wireErr := wirePageResult(PageResult[liveChannelWire]{
			Items:      items,
			Total:      page.Total,
			HasMore:    page.HasMore,
			NextCursor: page.NextCursor,
		})
		if wireErr != nil {
			return nil, invalidProviderResponse(request.Method, wireErr)
		}
		return wireResult, nil

	case string(liveproviderprotocol.MethodNameValueLiveCatalogGetGroups):
		input, decodeErr := decodeInput[liveproviderprotocol.GetGroupsInput](
			request.Input,
			"params.input",
			"revision",
		)
		if decodeErr != nil {
			return nil, decodeErr
		}
		groups, callErr := r.provider.CatalogGetGroups(ctx, Request[liveproviderprotocol.GetGroupsInput]{
			Context: request.Context,
			Input:   input,
		})
		if callErr != nil {
			return nil, callErr
		}
		if groups == nil {
			groups = []livedomain.LiveGroup{}
		}
		return groups, nil

	case string(liveproviderprotocol.MethodNameValueLiveEpgGet):
		input, decodeErr := decodePagedInput[liveproviderprotocol.EpgGetInput](
			request.Input,
			"params.input",
			"channel_external_ids",
			"start_at",
			"end_at",
			"page_request",
		)
		if decodeErr != nil {
			return nil, decodeErr
		}
		if validateErr := validateEPGInput(input); validateErr != nil {
			return nil, validateErr
		}
		page, callErr := r.provider.EPGGet(ctx, Request[liveproviderprotocol.EpgGetInput]{
			Context: request.Context,
			Input:   input,
		})
		if callErr != nil {
			return nil, callErr
		}
		items := make([]epgProgramWire, 0, len(page.Items))
		for _, program := range page.Items {
			wireProgram, wireErr := wireEPGProgram(program)
			if wireErr != nil {
				return nil, invalidProviderResponse(request.Method, wireErr)
			}
			items = append(items, wireProgram)
		}
		wireResult, wireErr := wirePageResult(PageResult[epgProgramWire]{
			Items:      items,
			Total:      page.Total,
			HasMore:    page.HasMore,
			NextCursor: page.NextCursor,
		})
		if wireErr != nil {
			return nil, invalidProviderResponse(request.Method, wireErr)
		}
		return wireResult, nil

	case string(liveproviderprotocol.MethodNameValueLivePlaybackResolveChannel):
		input, decodeErr := decodeInput[liveproviderprotocol.ResolveChannelInput](
			request.Input,
			"params.input",
			"channel_external_id",
		)
		if decodeErr != nil {
			return nil, decodeErr
		}
		if validateErr := validateResolveChannelInput(input); validateErr != nil {
			return nil, validateErr
		}
		resolved, callErr := r.provider.ResolveChannel(ctx, Request[liveproviderprotocol.ResolveChannelInput]{
			Context: request.Context,
			Input:   input,
		})
		if callErr != nil {
			return nil, callErr
		}
		wireResult, wireErr := wireResolveChannel(resolved, true)
		if wireErr != nil {
			return nil, invalidProviderResponse(request.Method, wireErr)
		}
		return wireResult, nil

	case string(liveproviderprotocol.MethodNameValueLivePlaybackRefreshStream):
		input, decodeErr := decodeInput[liveproviderprotocol.RefreshStreamInput](
			request.Input,
			"params.input",
			"channel_external_id",
			"stream_id",
		)
		if decodeErr != nil {
			return nil, decodeErr
		}
		if validateErr := validateRefreshStreamInput(input); validateErr != nil {
			return nil, validateErr
		}
		stream, callErr := r.provider.RefreshStream(ctx, Request[liveproviderprotocol.RefreshStreamInput]{
			Context: request.Context,
			Input:   input,
		})
		if callErr != nil {
			return nil, callErr
		}
		if wireErr := validateLiveStream(stream); wireErr != nil {
			return nil, invalidProviderResponse(request.Method, wireErr)
		}
		return wireLiveStream(stream), nil

	case string(liveproviderprotocol.MethodNameValueLivePlaybackResolveCatchup):
		input, decodeErr := decodeInput[liveproviderprotocol.ResolveCatchUpInput](
			request.Input,
			"params.input",
			"channel_external_id",
			"start_at",
			"end_at",
		)
		if decodeErr != nil {
			return nil, decodeErr
		}
		if validateErr := validateCatchUpInput(input); validateErr != nil {
			return nil, validateErr
		}
		resolved, callErr := r.provider.ResolveCatchUp(ctx, Request[liveproviderprotocol.ResolveCatchUpInput]{
			Context: request.Context,
			Input:   input,
		})
		if callErr != nil {
			return nil, callErr
		}
		wireResult, wireErr := wireResolveChannel(resolved, false)
		if wireErr != nil {
			return nil, invalidProviderResponse(request.Method, wireErr)
		}
		return wireResult, nil

	default:
		return nil, protocolError(codeMethodNotFound, "method not found", nil)
	}
}

func decodePagedInput[T any](raw json.RawMessage, label string, allowed ...string) (T, error) {
	var out T
	object, err := decodeObject(raw)
	if err != nil {
		return out, invalidParams("%s: %v", label, err)
	}
	pageRaw, ok := object["page_request"]
	if !ok {
		return out, invalidParams("%s.page_request is required", label)
	}
	if _, err := validatePageRequest(pageRaw); err != nil {
		return out, err
	}
	return decodeInput[T](raw, label, allowed...)
}

func invalidProviderResponse(method string, err error) *BusinessError {
	return &BusinessError{
		DomainCode: common.DomainCodeINTERNALERROR,
		Message:    "provider returned an invalid response",
		Details:    map[string]any{"method": method},
		Err:        fmt.Errorf("validate %s result: %w", method, err),
	}
}
