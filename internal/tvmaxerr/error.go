package tvmaxerr

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	CodeInvalidArgument            = "INVALID_ARGUMENT"
	CodeInvalidState               = "INVALID_STATE"
	CodeUnsupportedCapability      = "UNSUPPORTED_CAPABILITY"
	CodeNotFound                   = "NOT_FOUND"
	CodeAuthenticationRequired     = "AUTHENTICATION_REQUIRED"
	CodePermissionDenied           = "PERMISSION_DENIED"
	CodeSharePasswordRequired      = "SHARE_PASSWORD_REQUIRED"
	CodeInvalidSharePassword       = "INVALID_SHARE_PASSWORD"
	CodeShareUnavailable           = "SHARE_UNAVAILABLE"
	CodeCredentialRefreshFailed    = "CREDENTIAL_REFRESH_FAILED"
	CodeRateLimited                = "RATE_LIMITED"
	CodeProviderUnavailable        = "PROVIDER_UNAVAILABLE"
	CodeNetworkError               = "NETWORK_ERROR"
	CodeParseError                 = "PARSE_ERROR"
	CodeTimeout                    = "TIMEOUT"
	CodeCancelled                  = "CANCELLED"
	CodePluginCrashed              = "PLUGIN_CRASHED"
	CodePluginUnavailable          = "PLUGIN_UNAVAILABLE"
	CodeProtocolMismatch           = "PROTOCOL_MISMATCH"
	CodePluginDescriptorInvalid    = "PLUGIN_DESCRIPTOR_INVALID"
	CodeFileNotPlayable            = "FILE_NOT_PLAYABLE"
	CodeMediaExpired               = "MEDIA_EXPIRED"
	CodeInternalError              = "INTERNAL_ERROR"
	CodeCaptchaRequired            = "CAPTCHA_REQUIRED"
	CodeQuotaExceeded              = "QUOTA_EXCEEDED"
	CodeVIPRequired                = "VIP_REQUIRED"
	CodeGeoRestricted              = "GEO_RESTRICTED"
	CodeUnsupportedProtocolVersion = "UNSUPPORTED_PROTOCOL_VERSION"
	CodeResourceLimitExceeded      = "RESOURCE_LIMIT_EXCEEDED"
	CodeCompatUnsupportedAPI       = "COMPAT_UNSUPPORTED_API"
	CodeCompatPartial              = "COMPAT_PARTIAL"
	CodeCompatRuntimeMissing       = "COMPAT_RUNTIME_MISSING"
)

type Error struct {
	Code       string
	Message    string
	Retryable  bool
	RetryAfter time.Duration
	Domain     string
	RequestID  string
	SourceID   string
	PluginID   string
	Provider   string
	Details    map[string]any
	Err        error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

func New(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

func Wrap(code, message string, err error) *Error {
	return &Error{Code: code, Message: message, Err: err}
}

func Code(err error) string {
	var target *Error
	if errors.As(err, &target) {
		return target.Code
	}
	return ""
}

func Is(err error, code string) bool {
	return Code(err) == code
}

// Clone returns an independent copy. Errors cross goroutines (a provider
// failure can be returned to several callers), so every With* helper decorates
// a copy instead of mutating a value another caller may still hold.
func (e *Error) Clone() *Error {
	if e == nil {
		return nil
	}
	clone := *e
	if e.Details != nil {
		clone.Details = make(map[string]any, len(e.Details))
		for key, value := range e.Details {
			clone.Details[key] = value
		}
	}
	return &clone
}

func (e *Error) WithRequestID(id string) *Error {
	if e == nil {
		return nil
	}
	clone := e.Clone()
	clone.RequestID = id
	return clone
}

func (e *Error) WithSource(pluginID, sourceID string) *Error {
	if e == nil {
		return nil
	}
	clone := e.Clone()
	clone.PluginID = pluginID
	clone.SourceID = sourceID
	return clone
}

func (e *Error) WithRetry(after time.Duration) *Error {
	if e == nil {
		return nil
	}
	clone := e.Clone()
	clone.Retryable = true
	clone.RetryAfter = after
	return clone
}

// NewRequestID returns the log correlation id shown to the user.
func NewRequestID() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "err_unavailable"
	}
	return "err_" + hex.EncodeToString(buf[:])
}

func As(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

type userFacing interface {
	UserFacingMessage() string
}

// UserFacingMessage keeps the most specific provider-supplied reason. Stable
// error codes still drive UI actions; this text is only for display.
func UserFacingMessage(err error, fallback string) string {
	if err != nil {
		var message userFacing
		if errors.As(err, &message) {
			if value := strings.TrimSpace(message.UserFacingMessage()); value != "" {
				return value
			}
		}
	}
	return fallback
}

func (e *Error) String() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Error())
}
