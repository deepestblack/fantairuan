package protocol

import (
	"testing"
	"time"

	"github.com/deepestblack/fantairuan/internal/tvmaxerr"
)

func TestSupportedVersions(t *testing.T) {
	got, err := SupportedVersions("2.0.0")
	if err != nil {
		t.Fatalf("SupportedVersions: %v", err)
	}
	if len(got) != 1 || got[0] != ProtocolVersion {
		t.Fatalf("got %v", got)
	}
	if _, err := SupportedVersions("3.0.0"); !tvmaxerr.Is(err, tvmaxerr.CodeUnsupportedProtocolVersion) {
		t.Fatalf("err = %v, want UNSUPPORTED_PROTOCOL_VERSION", err)
	}
}

func TestCompatibleVersionsAllowFutureBackwardCompatibleHosts(t *testing.T) {
	got, err := CompatibleVersions("2.0.0", []string{"3.0.0", "2.0.0"})
	if err != nil {
		t.Fatalf("CompatibleVersions: %v", err)
	}
	if len(got) != 2 || got[0] != "2.0.0" || got[1] != "3.0.0" {
		t.Fatalf("got %v", got)
	}
}

func TestHostSupportedVersionsIncludeCurrentProtocol(t *testing.T) {
	versions, err := CompatibleVersions(ProtocolVersion, HostSupportedVersions())
	if err != nil {
		t.Fatalf("CompatibleVersions: %v", err)
	}
	if len(versions) == 0 {
		t.Fatalf("Host 支持列表 %v 不包含当前协议 %s", HostSupportedVersions(), ProtocolVersion)
	}
}

func TestValidateSelected(t *testing.T) {
	if err := ValidateSelected([]string{"1.0.0"}, "1.0.0"); err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if err := ValidateSelected([]string{"1.0.0"}, "1.1.0"); !tvmaxerr.Is(err, tvmaxerr.CodeUnsupportedProtocolVersion) {
		t.Fatalf("err = %v", err)
	}
}

func TestMethodSets(t *testing.T) {
	if len(Methods(DomainVOD)) != 13 {
		t.Fatalf("VOD 方法数 = %d", len(Methods(DomainVOD)))
	}
	if len(Methods(DomainLive)) != 8 {
		t.Fatalf("Live 方法数 = %d", len(Methods(DomainLive)))
	}
	if len(Methods(DomainDanmaku)) != 2 {
		t.Fatalf("Danmaku 方法数 = %d", len(Methods(DomainDanmaku)))
	}
	if IsMethod(DomainVOD, "live.catalog.get_channels") {
		t.Fatal("VOD 不得接受 Live 方法")
	}
	if IsMethod(DomainLive, "danmaku.search") {
		t.Fatal("Live 不得接受 Danmaku 方法")
	}
	if !IsMethod(DomainDanmaku, "danmaku.fetch") {
		t.Fatal("Danmaku 应接受 danmaku.fetch")
	}
	if AllowMethod(DomainLive, "system.health") != true {
		t.Fatal("system.* 应对所有业务域开放")
	}
}

func TestValidateContext(t *testing.T) {
	now := time.UnixMilli(1764000000000)
	rules := RulesForMethod("vod.search")
	rules.Now = func() time.Time { return now }
	ok := RequestContext{
		TraceID:        "t-1",
		DeadlineUnixMs: now.Add(15 * time.Second).UnixMilli(),
		SourceID:       "src-1",
	}
	if err := ValidateContext(rules, ok); err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	bad := ok
	bad.SourceID, bad.LiveSourceID = "src-1", "live-1"
	if err := ValidateContext(rules, bad); !tvmaxerr.Is(err, tvmaxerr.CodeInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
}
