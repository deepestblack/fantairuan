package contract

import (
	"encoding/base64"

	"github.com/deepestblack/fantairuan/internal/tvmaxerr"
)

const (
	maxProxyBodyBytes      = 4 << 20
	maxProxyBodyBase64Size = (maxProxyBodyBytes + 2) / 3 * 4
)

func validateProxyResponseBodyLimit(schemaID string, instance any) error {
	if !isProxyResponseSchema(schemaID) {
		return nil
	}
	obj, ok := instance.(map[string]any)
	if !ok {
		return nil
	}
	body, ok := obj["body_base64"].(string)
	if !ok {
		return nil
	}
	if len(body) > maxProxyBodyBase64Size {
		return proxyBodyLimitError(schemaID, "body_base64 exceeds encoded limit")
	}
	// RawStdEncoding 省略填充，4 MiB+1 字节的编码长度比填充形式短 1 字节。
	// 只有短于该边界时才能确定解码结果不超过 4 MiB。
	if len(body) < maxProxyBodyBase64Size-1 {
		return nil
	}
	decoded, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(body)
		if err != nil {
			return nil
		}
	}
	if len(decoded) > maxProxyBodyBytes {
		return proxyBodyLimitError(schemaID, "body_base64 decodes to more than 4 MiB")
	}
	return nil
}

func isProxyResponseSchema(schemaID string) bool {
	switch schemaID {
	case "urn:tvmax:schema:vod-spider-protocol/methods#/$defs/ProxyHandleResult",
		"urn:tvmax:schema:vod-domain/models#/$defs/ProxyResponse":
		return true
	default:
		return false
	}
}

func proxyBodyLimitError(schemaID, reason string) error {
	err := tvmaxerr.New(tvmaxerr.CodeResourceLimitExceeded, "ProxyResponse.body_base64 超过 4 MiB")
	err.Details = map[string]any{
		"schema":    schemaID,
		"reason":    reason,
		"max_bytes": maxProxyBodyBytes,
	}
	return err
}
