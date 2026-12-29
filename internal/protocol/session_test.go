package protocol

import (
	"testing"

	"github.com/deepestblack/fantairuan/internal/tvmaxerr"
)

func TestSessionRequiresReady(t *testing.T) {
	s := NewSession(true, false, false, false, false)
	if err := s.CheckBusinessMethod("vod.search"); !tvmaxerr.Is(err, tvmaxerr.CodePluginUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if err := s.MarkReady(); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	if err := s.CheckBusinessMethod("vod.source.configure"); err != nil {
		t.Fatalf("CheckBusinessMethod: %v", err)
	}
	if err := s.CheckBusinessMethod("live.catalog.get_channels"); !tvmaxerr.Is(err, tvmaxerr.CodeInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
	if err := s.CheckBusinessMethod("danmaku.search"); !tvmaxerr.Is(err, tvmaxerr.CodeInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
}

func TestSessionAllowsDanmaku(t *testing.T) {
	s := NewSession(false, false, true, false, false)
	if err := s.MarkReady(); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	if err := s.CheckBusinessMethod("danmaku.fetch"); err != nil {
		t.Fatalf("CheckBusinessMethod: %v", err)
	}
}

func TestSessionAllowsSubtitle(t *testing.T) {
	s := NewSession(false, false, false, true, false)
	if err := s.MarkReady(); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	if err := s.CheckBusinessMethod("subtitle.search"); err != nil {
		t.Fatalf("CheckBusinessMethod: %v", err)
	}
}

func TestSessionAllowsCloudDrive(t *testing.T) {
	s := NewSession(false, false, false, false, true)
	if err := s.MarkReady(); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	if err := s.CheckBusinessMethod("clouddrive.share.parse"); err != nil {
		t.Fatalf("CheckBusinessMethod: %v", err)
	}
	if err := s.CheckBusinessMethod("vod.search"); !tvmaxerr.Is(err, tvmaxerr.CodeInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
}
