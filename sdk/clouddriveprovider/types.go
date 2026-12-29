// Package clouddriveprovider implements the plugin side of the TVMax
// CloudDrive provider protocol.
package clouddriveprovider

import (
	"context"
	"fmt"

	"github.com/deepestblack/fantairuan/generated/go/clouddriveproviderprotocol"
	"github.com/deepestblack/fantairuan/generated/go/common"
	"github.com/deepestblack/fantairuan/generated/go/protocol"
)

// Metadata describes the plugin identity advertised during the handshake.
type Metadata struct {
	PluginID       string
	Name           string
	Version        string
	RuntimeVersion string
	Descriptor     protocol.PluginDescriptor
}

// RequestContext is the Host business context for one cloud drive call.
type RequestContext struct {
	TraceID        string
	DeadlineUnixMs int64
	Locale         string
}

// Request carries the Host context and typed method input to a Provider.
type Request[T any] struct {
	Context RequestContext
	Input   T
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

// Provider is the CloudDrive provider surface. A plugin may embed
// Unimplemented and override only the capabilities it declares.
type Provider interface {
	ParseShare(context.Context, Request[clouddriveproviderprotocol.ParseShareInput]) (clouddriveproviderprotocol.ParseShareResult, error)
	ListFiles(context.Context, Request[clouddriveproviderprotocol.ListFilesInput]) (clouddriveproviderprotocol.ListFilesResult, error)
	GetMetadata(context.Context, Request[clouddriveproviderprotocol.FileInput]) (clouddriveproviderprotocol.ProviderFile, error)
	ResolvePlayback(context.Context, Request[clouddriveproviderprotocol.PlaybackInput]) (clouddriveproviderprotocol.PlaybackResult, error)
	GetDownload(context.Context, Request[clouddriveproviderprotocol.PlaybackInput]) (clouddriveproviderprotocol.PlaybackResult, error)
	StartAuthorization(context.Context, Request[clouddriveproviderprotocol.StartAuthorizationInput]) (clouddriveproviderprotocol.AuthorizationSession, error)
	PollAuthorization(context.Context, Request[clouddriveproviderprotocol.PollAuthorizationInput]) (clouddriveproviderprotocol.PollAuthorizationResult, error)
	CompleteAuthorization(context.Context, Request[clouddriveproviderprotocol.CompleteAuthorizationInput]) (clouddriveproviderprotocol.CompleteAuthorizationResult, error)
	RefreshCredential(context.Context, Request[clouddriveproviderprotocol.CredentialInput]) (clouddriveproviderprotocol.CredentialResult, error)
	GetAccountStatus(context.Context, Request[clouddriveproviderprotocol.CredentialInput]) (clouddriveproviderprotocol.AccountStatusResult, error)
	RevokeAuthorization(context.Context, Request[clouddriveproviderprotocol.CredentialInput]) (clouddriveproviderprotocol.RevokeResult, error)
	SaveShare(context.Context, Request[clouddriveproviderprotocol.SaveShareInput]) (clouddriveproviderprotocol.SaveShareResult, error)
	CleanTransfer(context.Context, Request[clouddriveproviderprotocol.CleanTransferInput]) (clouddriveproviderprotocol.CleanTransferResult, error)
	ListSubtitles(context.Context, Request[clouddriveproviderprotocol.FileInput]) (clouddriveproviderprotocol.SubtitleListResult, error)
}

// Unimplemented returns UNSUPPORTED_CAPABILITY for every CloudDrive method.
type Unimplemented struct{}

func unsupportedCapability() error {
	return &BusinessError{
		DomainCode: common.DomainCodeUNSUPPORTEDCAPABILITY,
		Message:    "unsupported capability",
	}
}

func (Unimplemented) ParseShare(context.Context, Request[clouddriveproviderprotocol.ParseShareInput]) (clouddriveproviderprotocol.ParseShareResult, error) {
	return clouddriveproviderprotocol.ParseShareResult{}, unsupportedCapability()
}

func (Unimplemented) ListFiles(context.Context, Request[clouddriveproviderprotocol.ListFilesInput]) (clouddriveproviderprotocol.ListFilesResult, error) {
	return clouddriveproviderprotocol.ListFilesResult{}, unsupportedCapability()
}

func (Unimplemented) GetMetadata(context.Context, Request[clouddriveproviderprotocol.FileInput]) (clouddriveproviderprotocol.ProviderFile, error) {
	return clouddriveproviderprotocol.ProviderFile{}, unsupportedCapability()
}

func (Unimplemented) ResolvePlayback(context.Context, Request[clouddriveproviderprotocol.PlaybackInput]) (clouddriveproviderprotocol.PlaybackResult, error) {
	return clouddriveproviderprotocol.PlaybackResult{}, unsupportedCapability()
}

func (Unimplemented) GetDownload(context.Context, Request[clouddriveproviderprotocol.PlaybackInput]) (clouddriveproviderprotocol.PlaybackResult, error) {
	return clouddriveproviderprotocol.PlaybackResult{}, unsupportedCapability()
}

func (Unimplemented) StartAuthorization(context.Context, Request[clouddriveproviderprotocol.StartAuthorizationInput]) (clouddriveproviderprotocol.AuthorizationSession, error) {
	return clouddriveproviderprotocol.AuthorizationSession{}, unsupportedCapability()
}

func (Unimplemented) PollAuthorization(context.Context, Request[clouddriveproviderprotocol.PollAuthorizationInput]) (clouddriveproviderprotocol.PollAuthorizationResult, error) {
	return clouddriveproviderprotocol.PollAuthorizationResult{}, unsupportedCapability()
}

func (Unimplemented) CompleteAuthorization(context.Context, Request[clouddriveproviderprotocol.CompleteAuthorizationInput]) (clouddriveproviderprotocol.CompleteAuthorizationResult, error) {
	return clouddriveproviderprotocol.CompleteAuthorizationResult{}, unsupportedCapability()
}

func (Unimplemented) RefreshCredential(context.Context, Request[clouddriveproviderprotocol.CredentialInput]) (clouddriveproviderprotocol.CredentialResult, error) {
	return clouddriveproviderprotocol.CredentialResult{}, unsupportedCapability()
}

func (Unimplemented) GetAccountStatus(context.Context, Request[clouddriveproviderprotocol.CredentialInput]) (clouddriveproviderprotocol.AccountStatusResult, error) {
	return clouddriveproviderprotocol.AccountStatusResult{}, unsupportedCapability()
}

func (Unimplemented) RevokeAuthorization(context.Context, Request[clouddriveproviderprotocol.CredentialInput]) (clouddriveproviderprotocol.RevokeResult, error) {
	return clouddriveproviderprotocol.RevokeResult{}, unsupportedCapability()
}

func (Unimplemented) SaveShare(context.Context, Request[clouddriveproviderprotocol.SaveShareInput]) (clouddriveproviderprotocol.SaveShareResult, error) {
	return clouddriveproviderprotocol.SaveShareResult{}, unsupportedCapability()
}

func (Unimplemented) CleanTransfer(context.Context, Request[clouddriveproviderprotocol.CleanTransferInput]) (clouddriveproviderprotocol.CleanTransferResult, error) {
	return clouddriveproviderprotocol.CleanTransferResult{}, unsupportedCapability()
}

func (Unimplemented) ListSubtitles(context.Context, Request[clouddriveproviderprotocol.FileInput]) (clouddriveproviderprotocol.SubtitleListResult, error) {
	return clouddriveproviderprotocol.SubtitleListResult{}, unsupportedCapability()
}
