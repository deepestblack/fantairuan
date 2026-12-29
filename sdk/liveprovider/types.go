// Package liveprovider implements the TVMax Live Provider Protocol and its
// local stdio conformance harness.
package liveprovider

import (
	"context"
	"fmt"

	"github.com/deepestblack/fantairuan/generated/go/common"
	"github.com/deepestblack/fantairuan/generated/go/livedomain"
	"github.com/deepestblack/fantairuan/generated/go/liveproviderprotocol"
	"github.com/deepestblack/fantairuan/generated/go/protocol"
)

const (
	ProtocolVersion      = "2.0.0"
	SchemaVersion        = "2.0.0"
	CapabilityAPIVersion = "1.0.0"
)

const (
	MethodInitialize = "system.initialize"
	MethodHealth     = "system.health"
	MethodClose      = "system.close"
)

// Metadata describes the plugin identity advertised during the handshake.
type Metadata struct {
	PluginID       string
	Name           string
	Version        string
	RuntimeVersion string
	Descriptor     protocol.PluginDescriptor
}

// RequestContext is the Host business context scoped to one live source.
type RequestContext struct {
	TraceID        string
	DeadlineUnixMs int64
	LiveSourceID   string
	Locale         string
}

// Request carries the source-scoped context and method input to a Provider.
type Request[T any] struct {
	Context RequestContext
	Input   T
}

// Describer optionally provides the runtime descriptor.
type Describer interface {
	Describe(context.Context) (protocol.PluginDescriptor, error)
}

// PageResult is the cursor-paginated Live result shape.
type PageResult[T any] struct {
	Items      []T     `json:"items"`
	Total      *int64  `json:"total,omitempty"`
	HasMore    bool    `json:"has_more"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

// SourceReleaseResult is the Live source release response.
type SourceReleaseResult struct {
	Released bool `json:"released"`
}

// BusinessError is returned by providers for stable protocol errors.
type BusinessError struct {
	DomainCode   common.DomainCode
	Message      string
	Retryable    bool
	RetryAfterMs int64
	Details      map[string]any
	Err          error
}

func (e *BusinessError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return string(e.DomainCode)
}

func (e *BusinessError) Unwrap() error { return e.Err }

// ProtocolError is a JSON-RPC protocol error independent of the business domain.
type ProtocolError struct {
	Code    int
	Message string
	Err     error
}

func (e *ProtocolError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

func (e *ProtocolError) Unwrap() error { return e.Err }

// Provider is the Live Provider SDK surface. A plugin may embed Unimplemented
// and override only the capabilities it supports.
type Provider interface {
	SourceConfigure(context.Context, Request[liveproviderprotocol.SourceConfigureInput]) (livedomain.LiveSourceInfo, error)
	SourceRelease(context.Context, Request[liveproviderprotocol.SourceReleaseInput]) (SourceReleaseResult, error)
	CatalogGetChannels(context.Context, Request[liveproviderprotocol.GetChannelsInput]) (PageResult[livedomain.LiveChannel], error)
	CatalogGetGroups(context.Context, Request[liveproviderprotocol.GetGroupsInput]) ([]livedomain.LiveGroup, error)
	EPGGet(context.Context, Request[liveproviderprotocol.EpgGetInput]) (PageResult[livedomain.EPGProgram], error)
	ResolveChannel(context.Context, Request[liveproviderprotocol.ResolveChannelInput]) (livedomain.ResolveChannelResult, error)
	RefreshStream(context.Context, Request[liveproviderprotocol.RefreshStreamInput]) (livedomain.LiveStream, error)
	ResolveCatchUp(context.Context, Request[liveproviderprotocol.ResolveCatchUpInput]) (livedomain.ResolveChannelResult, error)
}

// Unimplemented returns UNSUPPORTED_CAPABILITY for every Live Provider method.
type Unimplemented struct{}

func unsupportedCapability() error {
	return &BusinessError{
		DomainCode: common.DomainCodeUNSUPPORTEDCAPABILITY,
		Message:    "unsupported capability",
	}
}

func (Unimplemented) SourceConfigure(context.Context, Request[liveproviderprotocol.SourceConfigureInput]) (livedomain.LiveSourceInfo, error) {
	return livedomain.LiveSourceInfo{}, unsupportedCapability()
}

func (Unimplemented) SourceRelease(context.Context, Request[liveproviderprotocol.SourceReleaseInput]) (SourceReleaseResult, error) {
	return SourceReleaseResult{}, unsupportedCapability()
}

func (Unimplemented) CatalogGetChannels(context.Context, Request[liveproviderprotocol.GetChannelsInput]) (PageResult[livedomain.LiveChannel], error) {
	return PageResult[livedomain.LiveChannel]{}, unsupportedCapability()
}

func (Unimplemented) CatalogGetGroups(context.Context, Request[liveproviderprotocol.GetGroupsInput]) ([]livedomain.LiveGroup, error) {
	return nil, unsupportedCapability()
}

func (Unimplemented) EPGGet(context.Context, Request[liveproviderprotocol.EpgGetInput]) (PageResult[livedomain.EPGProgram], error) {
	return PageResult[livedomain.EPGProgram]{}, unsupportedCapability()
}

func (Unimplemented) ResolveChannel(context.Context, Request[liveproviderprotocol.ResolveChannelInput]) (livedomain.ResolveChannelResult, error) {
	return livedomain.ResolveChannelResult{}, unsupportedCapability()
}

func (Unimplemented) RefreshStream(context.Context, Request[liveproviderprotocol.RefreshStreamInput]) (livedomain.LiveStream, error) {
	return livedomain.LiveStream{}, unsupportedCapability()
}

func (Unimplemented) ResolveCatchUp(context.Context, Request[liveproviderprotocol.ResolveCatchUpInput]) (livedomain.ResolveChannelResult, error) {
	return livedomain.ResolveChannelResult{}, unsupportedCapability()
}
