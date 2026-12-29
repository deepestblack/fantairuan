package liveprovider

import (
	"fmt"
	"strings"
)

const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeBusinessError  = -32000
)

func protocolError(code int, message string, err error) error {
	return &ProtocolError{Code: code, Message: message, Err: err}
}

func invalidParams(format string, args ...any) error {
	return protocolError(codeInvalidParams, "invalid params", fmt.Errorf(format, args...))
}

func logLine(w interface{ Write([]byte) (int, error) }, format string, args ...any) {
	if w == nil {
		return
	}
	line := fmt.Sprintf(format, args...)
	_, _ = w.Write([]byte(strings.TrimRight(line, "\n") + "\n"))
}
