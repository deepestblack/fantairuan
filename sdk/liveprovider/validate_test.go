package liveprovider

import (
	"testing"
	"time"

	"github.com/deepestblack/fantairuan/generated/go/common"
	"github.com/deepestblack/fantairuan/generated/go/livedomain"
	"github.com/deepestblack/fantairuan/generated/go/liveproviderprotocol"
)

func TestDecodeBusinessRequestRequiresTraceAndDeadline(t *testing.T) {
	decode := func(t *testing.T, context map[string]any) error {
		t.Helper()
		params := liveParams(t, "h-1", context, map[string]any{"revision": "r-1"})
		_, err := decodeBusinessRequest("h-1", params)
		return err
	}

	t.Run("valid", func(t *testing.T) {
		if err := decode(t, liveContext("h-1", time.Now().Add(time.Minute))); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("missing trace_id", func(t *testing.T) {
		context := liveContext("h-1", time.Now().Add(time.Minute))
		delete(context, "trace_id")
		if err := decode(t, context); err == nil {
			t.Fatal("missing trace_id was accepted")
		}
	})

	t.Run("blank trace_id", func(t *testing.T) {
		context := liveContext("h-1", time.Now().Add(time.Minute))
		context["trace_id"] = "   "
		if err := decode(t, context); err == nil {
			t.Fatal("blank trace_id was accepted")
		}
	})

	t.Run("missing deadline", func(t *testing.T) {
		context := liveContext("h-1", time.Now().Add(time.Minute))
		delete(context, "deadline_unix_ms")
		if err := decode(t, context); err == nil {
			t.Fatal("missing deadline was accepted")
		}
	})

	t.Run("zero deadline", func(t *testing.T) {
		context := liveContext("h-1", time.Now().Add(time.Minute))
		context["deadline_unix_ms"] = 0
		if err := decode(t, context); err == nil {
			t.Fatal("zero deadline was accepted")
		}
	})

	t.Run("negative deadline", func(t *testing.T) {
		context := liveContext("h-1", time.Now().Add(time.Minute))
		context["deadline_unix_ms"] = -1
		if err := decode(t, context); err == nil {
			t.Fatal("negative deadline was accepted")
		}
	})
}

func TestBusinessIDSValidatorsRejectBlankValues(t *testing.T) {
	start := common.Timestamp(1_000)
	end := common.Timestamp(2_000)

	tests := []struct {
		name string
		err  error
	}{
		{
			name: "epg empty channel id",
			err: validateEPGInput(liveproviderprotocol.EpgGetInput{
				ChannelExternalIds: []common.Id{"ch-1", "   "},
				StartAt:            start,
				EndAt:              end,
			}),
		},
		{
			name: "resolve channel blank id",
			err:  validateResolveChannelInput(liveproviderprotocol.ResolveChannelInput{ChannelExternalId: common.Id("   ")}),
		},
		{
			name: "refresh stream blank channel id",
			err: validateRefreshStreamInput(liveproviderprotocol.RefreshStreamInput{
				ChannelExternalId: common.Id("  "),
				StreamId:          common.Id("stream-1"),
			}),
		},
		{
			name: "refresh stream blank stream id",
			err: validateRefreshStreamInput(liveproviderprotocol.RefreshStreamInput{
				ChannelExternalId: common.Id("ch-1"),
				StreamId:          common.Id("\t"),
			}),
		},
		{
			name: "resolve catchup blank channel id",
			err: validateCatchUpInput(liveproviderprotocol.ResolveCatchUpInput{
				ChannelExternalId: common.Id(" "),
				StartAt:           start,
				EndAt:             end,
			}),
		},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			if test.err == nil {
				t.Fatal("blank ID was accepted")
			}
		})
	}

	if err := validateEPGInput(liveproviderprotocol.EpgGetInput{
		ChannelExternalIds: []common.Id{"ch-1"},
		StartAt:            start,
		EndAt:              end,
	}); err != nil {
		t.Fatalf("valid EPG input rejected: %v", err)
	}
	if err := validateResolveChannelInput(liveproviderprotocol.ResolveChannelInput{ChannelExternalId: "ch-1"}); err != nil {
		t.Fatalf("valid resolve input rejected: %v", err)
	}
	if err := validateRefreshStreamInput(liveproviderprotocol.RefreshStreamInput{
		ChannelExternalId: "ch-1",
		StreamId:          "stream-1",
	}); err != nil {
		t.Fatalf("valid refresh stream input rejected: %v", err)
	}
	if err := validateCatchUpInput(liveproviderprotocol.ResolveCatchUpInput{
		ChannelExternalId: "ch-1",
		StartAt:           start,
		EndAt:             end,
	}); err != nil {
		t.Fatalf("valid catchup input rejected: %v", err)
	}
}

func TestProviderResultValidators(t *testing.T) {
	t.Run("live channel", func(t *testing.T) {
		if err := validateLiveChannel(livedomain.LiveChannel{ExternalId: "ch-1", Name: "Name"}); err != nil {
			t.Fatalf("valid channel rejected: %v", err)
		}
		if err := validateLiveChannel(livedomain.LiveChannel{ExternalId: " ", Name: "Name"}); err == nil {
			t.Fatal("blank external_id was accepted")
		}
		if err := validateLiveChannel(livedomain.LiveChannel{ExternalId: "ch-1", Name: "  "}); err == nil {
			t.Fatal("blank name was accepted")
		}
	})

	t.Run("epg program", func(t *testing.T) {
		valid := livedomain.EPGProgram{
			ChannelExternalId: "ch-1",
			Title:             "Title",
			StartAt:           1_000,
			EndAt:             2_000,
		}
		if _, err := wireEPGProgram(valid); err != nil {
			t.Fatalf("valid program rejected: %v", err)
		}
		withoutChannel := valid
		withoutChannel.ChannelExternalId = " "
		if _, err := wireEPGProgram(withoutChannel); err == nil {
			t.Fatal("blank channel_external_id was accepted")
		}
		withoutTitle := valid
		withoutTitle.Title = " "
		if _, err := wireEPGProgram(withoutTitle); err == nil {
			t.Fatal("blank title was accepted")
		}
		emptyInterval := valid
		emptyInterval.EndAt = emptyInterval.StartAt
		if _, err := wireEPGProgram(emptyInterval); err == nil {
			t.Fatal("non-positive interval was accepted")
		}
	})

	t.Run("resolve streams", func(t *testing.T) {
		valid := validStream("stream-1")
		if _, err := wireResolveChannel(livedomain.ResolveChannelResult{Streams: []livedomain.LiveStream{valid}}, true); err != nil {
			t.Fatalf("valid resolve result rejected: %v", err)
		}

		emptyID := validStream(" ")
		if _, err := wireResolveChannel(livedomain.ResolveChannelResult{Streams: []livedomain.LiveStream{emptyID}}, true); err == nil {
			t.Fatal("blank stream_id was accepted")
		}

		duplicate := livedomain.ResolveChannelResult{Streams: []livedomain.LiveStream{validStream("stream-1"), validStream("stream-1")}}
		if _, err := wireResolveChannel(duplicate, true); err == nil {
			t.Fatal("duplicate stream_id was accepted")
		}

		invalidProtocol := validStream("stream-1")
		invalidProtocol.Protocol = livedomain.LiveStreamProtocol("ftp")
		if _, err := wireResolveChannel(livedomain.ResolveChannelResult{Streams: []livedomain.LiveStream{invalidProtocol}}, true); err == nil {
			t.Fatal("invalid protocol was accepted")
		}

		emptyURL := validStream("stream-1")
		emptyURL.Url = nil
		if _, err := wireResolveChannel(livedomain.ResolveChannelResult{Streams: []livedomain.LiveStream{emptyURL}}, true); err == nil {
			t.Fatal("empty url was accepted")
		}

		noHeaders := validStream("stream-1")
		noHeaders.Headers = nil
		if _, err := wireResolveChannel(livedomain.ResolveChannelResult{Streams: []livedomain.LiveStream{noHeaders}}, true); err != nil {
			t.Fatalf("empty headers rejected: %v", err)
		}
	})

	t.Run("catchup result must not include catch_up", func(t *testing.T) {
		result := livedomain.ResolveChannelResult{
			Streams: []livedomain.LiveStream{validStream("stream-1")},
			CatchUp: &livedomain.CatchUpCapability{
				Mode:     livedomain.CatchUpCapabilityModeShift,
				WindowMs: common.DurationMs(1000),
			},
		}
		if _, err := wireResolveChannel(result, false); err == nil {
			t.Fatal("resolve_catchup result with catch_up was accepted")
		}
	})

	t.Run("refresh stream result", func(t *testing.T) {
		if err := validateLiveStream(validStream("stream-1")); err != nil {
			t.Fatalf("valid stream rejected: %v", err)
		}
		emptyID := validStream(" ")
		if err := validateLiveStream(emptyID); err == nil {
			t.Fatal("blank stream_id was accepted")
		}
		emptyURL := validStream("stream-1")
		emptyURL.Url = nil
		if err := validateLiveStream(emptyURL); err == nil {
			t.Fatal("empty url was accepted")
		}
	})
}
