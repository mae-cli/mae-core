package agent

import (
	"errors"
	"strings"
)

const toolErrorPrefix = "error: "

var errStreamClosed = errors.New("stream closed, aborting task")
var errUserRejected = errors.New("user rejected this action")

// Renders a tool failure as tool-result content.
func FormatToolError(reason string) string { return toolErrorPrefix + reason }

// Reports whether tool-result content is a failure and why.
func ParseToolError(content string) (reason string, failed bool) {
	if after, ok := strings.CutPrefix(content, toolErrorPrefix); ok {
		return after, true
	}
	return "", false
}
