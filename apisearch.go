package main

import (
	"context"
	"encoding/json"
	"strings"
)

type flexString string

func (s *flexString) UnmarshalJSON(data []byte) error {
	value := strings.TrimSpace(string(data))
	if value == "" || value == "null" {
		*s = ""
		return nil
	}
	if value[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		*s = flexString(text)
		return nil
	}
	*s = flexString(value)
	return nil
}

func (p *vodPlugin) searchHTTPGet(ctx context.Context, state sourceState, target string, headers map[string]string) ([]byte, error) {
	base := map[string]string{
		"Accept":          "application/json, text/plain, */*",
		"Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
		"User-Agent":      browserUA(state),
	}
	for key, value := range headers {
		if strings.TrimSpace(key) != "" && value != "" {
			base[key] = value
		}
	}
	return p.htmlGet(ctx, state, target, base, isCloudflareChallenge)
}
