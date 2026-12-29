package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"time"
	"unicode"
)

type tvboxConfig struct {
	Lives []tvboxLive `json:"lives"`
}

type tvboxLive struct {
	Name    string `json:"name"`
	Type    int    `json:"type"`
	URL     string `json:"url"`
	UA      string `json:"ua"`
	Timeout int    `json:"timeout"`
}

type tvboxCache struct {
	config    *tvboxConfig
	expiresAt time.Time
}

func decodeTVBox(body []byte) (*tvboxConfig, error) {
	trimmed := trimConfigBytes(body)
	if len(trimmed) == 0 {
		return nil, business("PARSE_ERROR", "TVBox config is empty", false, nil)
	}
	payload := trimmed
	if trimmed[0] != '{' {
		jpegStart := bytes.Index(trimmed, []byte{0xFF, 0xD8})
		if jpegStart < 0 {
			return nil, business("PARSE_ERROR", "TVBox config does not contain a JPEG header", false, nil)
		}
		jpegEnd := bytes.Index(trimmed[jpegStart:], []byte{0xFF, 0xD9})
		if jpegEnd < 0 {
			return nil, business("PARSE_ERROR", "TVBox config does not contain a JPEG trailer", false, nil)
		}
		rest := trimmed[jpegStart+jpegEnd+2:]
		marker := bytes.Index(rest, []byte("**"))
		if marker < 0 {
			return nil, business("PARSE_ERROR", "TVBox config payload marker is missing", false, nil)
		}
		encoded := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, string(rest[marker+2:]))
		decoded, err := decodeBase64Payload(encoded)
		if err != nil {
			return nil, business("PARSE_ERROR", "TVBox config payload is not valid base64", false, err)
		}
		payload = trimConfigBytes(decoded)
	}
	var config tvboxConfig
	if err := json.Unmarshal(normalizeJSONC(payload), &config); err != nil {
		return nil, business("PARSE_ERROR", "TVBox config is not valid JSON", false, err)
	}
	if len(config.Lives) == 0 {
		return nil, business("PARSE_ERROR", "TVBox config has no lives", false, nil)
	}
	return &config, nil
}

func trimConfigBytes(data []byte) []byte {
	data = bytes.TrimSpace(data)
	return bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
}

// normalizeJSONC accepts the comments and trailing commas TVBox configs use.
func normalizeJSONC(data []byte) []byte {
	return stripTrailingCommas(stripJSONComments(data))
}

func stripJSONComments(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inString, escaped := false, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			out = append(out, c)
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch {
		case c == '"':
			inString = true
			out = append(out, c)
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' && data[i] != '\r' {
				i++
			}
			if i < len(data) {
				out = append(out, data[i])
			}
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			i += 2
			for i+1 < len(data) && (data[i] != '*' || data[i+1] != '/') {
				i++
			}
			i++
		default:
			out = append(out, c)
		}
	}
	return out
}

func stripTrailingCommas(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inString, escaped := false, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			out = append(out, c)
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(data) && unicode.IsSpace(rune(data[j])) {
				j++
			}
			if j < len(data) && (data[j] == '}' || data[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

func decodeBase64Payload(encoded string) ([]byte, error) {
	decoders := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	var lastErr error
	for _, decoder := range decoders {
		decoded, err := decoder.DecodeString(encoded)
		if err == nil {
			return decoded, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func resolveReference(baseURL, reference string) string {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return ""
	}
	parsed, err := url.Parse(reference)
	if err != nil || parsed.IsAbs() {
		return reference
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return reference
	}
	return base.ResolveReference(parsed).String()
}
