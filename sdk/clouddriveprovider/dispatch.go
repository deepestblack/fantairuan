package clouddriveprovider

import (
	"context"
	"encoding/json"

	"github.com/deepestblack/fantairuan/generated/go/clouddriveproviderprotocol"
	"github.com/deepestblack/fantairuan/generated/go/common"
)

func (r *pluginRuntime) call(ctx context.Context, request businessRequest) (result any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = nil
			err = &BusinessError{
				DomainCode: common.DomainCodeINTERNALERROR,
				Message:    "plugin internal error",
			}
		}
	}()
	rc := request.Context
	switch request.Method {
	case "clouddrive.share.parse":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.ParseShareInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.ParseShare(ctx, Request[clouddriveproviderprotocol.ParseShareInput]{Context: rc, Input: input})
	case "clouddrive.files.list":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.ListFilesInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.ListFiles(ctx, Request[clouddriveproviderprotocol.ListFilesInput]{Context: rc, Input: input})
	case "clouddrive.files.metadata":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.FileInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.GetMetadata(ctx, Request[clouddriveproviderprotocol.FileInput]{Context: rc, Input: input})
	case "clouddrive.files.playback":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.PlaybackInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.ResolvePlayback(ctx, Request[clouddriveproviderprotocol.PlaybackInput]{Context: rc, Input: input})
	case "clouddrive.files.download":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.PlaybackInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.GetDownload(ctx, Request[clouddriveproviderprotocol.PlaybackInput]{Context: rc, Input: input})
	case "clouddrive.auth.start":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.StartAuthorizationInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.StartAuthorization(ctx, Request[clouddriveproviderprotocol.StartAuthorizationInput]{Context: rc, Input: input})
	case "clouddrive.auth.poll":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.PollAuthorizationInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.PollAuthorization(ctx, Request[clouddriveproviderprotocol.PollAuthorizationInput]{Context: rc, Input: input})
	case "clouddrive.auth.complete":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.CompleteAuthorizationInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.CompleteAuthorization(ctx, Request[clouddriveproviderprotocol.CompleteAuthorizationInput]{Context: rc, Input: input})
	case "clouddrive.auth.refresh":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.CredentialInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.RefreshCredential(ctx, Request[clouddriveproviderprotocol.CredentialInput]{Context: rc, Input: input})
	case "clouddrive.account.status":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.CredentialInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.GetAccountStatus(ctx, Request[clouddriveproviderprotocol.CredentialInput]{Context: rc, Input: input})
	case "clouddrive.account.revoke":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.CredentialInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.RevokeAuthorization(ctx, Request[clouddriveproviderprotocol.CredentialInput]{Context: rc, Input: input})
	case "clouddrive.share.save":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.SaveShareInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.SaveShare(ctx, Request[clouddriveproviderprotocol.SaveShareInput]{Context: rc, Input: input})
	case "clouddrive.transfer.clean":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.CleanTransferInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.CleanTransfer(ctx, Request[clouddriveproviderprotocol.CleanTransferInput]{Context: rc, Input: input})
	case "clouddrive.subtitles.list":
		input, decodeErr := decodeInput[clouddriveproviderprotocol.FileInput](request.Input)
		if decodeErr != nil {
			return nil, decodeErr
		}
		return r.provider.ListSubtitles(ctx, Request[clouddriveproviderprotocol.FileInput]{Context: rc, Input: input})
	default:
		return nil, protocolError(codeMethodNotFound, "method not found", nil)
	}
}

func decodeInput[T any](raw json.RawMessage) (T, error) {
	var out T
	if len(raw) == 0 {
		return out, invalidParams("params.input is required")
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, invalidParams("params.input: %v", err)
	}
	return out, nil
}
