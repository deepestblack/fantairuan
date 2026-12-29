package clouddriveprovider

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/deepestblack/fantairuan/generated/go/clouddriveproviderprotocol"
	"github.com/deepestblack/fantairuan/generated/go/common"
)

type parseProvider struct {
	Unimplemented
	calls int
}

func (p *parseProvider) ParseShare(context.Context, Request[clouddriveproviderprotocol.ParseShareInput]) (clouddriveproviderprotocol.ParseShareResult, error) {
	p.calls++
	return clouddriveproviderprotocol.ParseShareResult{RootFileId: "root"}, nil
}

type panicProvider struct{ Unimplemented }

func (panicProvider) ParseShare(context.Context, Request[clouddriveproviderprotocol.ParseShareInput]) (clouddriveproviderprotocol.ParseShareResult, error) {
	panic("boom")
}

func TestInvokeDispatchesMethod(t *testing.T) {
	provider := &parseProvider{}
	result, err := Invoke(context.Background(), provider, "clouddrive.share.parse", RequestContext{TraceID: "t"}, json.RawMessage(`{"provider_id":"p","share_url":"u"}`), "t")
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("calls = %d, want 1", provider.calls)
	}
	if got := result.(clouddriveproviderprotocol.ParseShareResult).RootFileId; got != "root" {
		t.Fatalf("RootFileId = %q, want root", got)
	}
}

func TestInvokeUnknownMethod(t *testing.T) {
	_, err := Invoke(context.Background(), &parseProvider{}, "clouddrive.unknown", RequestContext{}, nil, "t")
	var protocolErr *ProtocolError
	if !errors.As(err, &protocolErr) || protocolErr.Code != codeMethodNotFound {
		t.Fatalf("err = %v, want method-not-found protocol error", err)
	}
}

func TestInvokeUnimplemented(t *testing.T) {
	_, err := Invoke(context.Background(), Unimplemented{}, "clouddrive.files.list", RequestContext{}, json.RawMessage(`{"provider_id":"p","share":{}}`), "t")
	var businessErr *BusinessError
	if !errors.As(err, &businessErr) || businessErr.DomainCode != common.DomainCodeUNSUPPORTEDCAPABILITY {
		t.Fatalf("err = %v, want UNSUPPORTED_CAPABILITY", err)
	}
}

func TestInvokeRecoversPanic(t *testing.T) {
	_, err := Invoke(context.Background(), panicProvider{}, "clouddrive.share.parse", RequestContext{}, json.RawMessage(`{"provider_id":"p","share_url":"u"}`), "t")
	var businessErr *BusinessError
	if !errors.As(err, &businessErr) || businessErr.DomainCode != common.DomainCodeINTERNALERROR {
		t.Fatalf("err = %v, want INTERNAL_ERROR", err)
	}
}
