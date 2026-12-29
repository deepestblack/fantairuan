package clouddriveprovider

import "fmt"

const (
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

func protocolError(code int, message string, err error) error {
	return &ProtocolError{Code: code, Message: message, Err: err}
}

func invalidParams(format string, args ...any) error {
	return protocolError(codeInvalidParams, "invalid params", fmt.Errorf(format, args...))
}
