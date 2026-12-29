package liveprovider

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/deepestblack/fantairuan/generated/go/common"
	"github.com/deepestblack/fantairuan/generated/go/livedomain"
)

func mustMarshal(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func liveParams(t *testing.T, id string, context map[string]any, input any) json.RawMessage {
	t.Helper()
	params := map[string]any{"input": input}
	if context != nil {
		params["context"] = context
	}
	return mustMarshal(t, params)
}

func liveContext(id string, deadline time.Time) map[string]any {
	return map[string]any{
		"trace_id":         "trace-" + id,
		"deadline_unix_ms": deadline.UnixMilli(),
		"live_source_id":   "ls-sdk-test",
	}
}

func validStream(streamID string) livedomain.LiveStream {
	url := common.MediaUri("https://media.invalid/live.m3u8")
	return livedomain.LiveStream{
		StreamId: common.Id(streamID),
		Protocol: livedomain.LiveStreamProtocolHls,
		Url:      &url,
		Priority: 1,
	}
}
