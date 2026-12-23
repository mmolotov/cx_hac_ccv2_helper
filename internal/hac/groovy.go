package hac

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// ScriptRequest holds parameters for a Groovy script execution.
type ScriptRequest struct {
	Script string
	Commit bool
}

// ScriptResult holds the parsed HAC scripting response.
type ScriptResult struct {
	ExecutionResult string `json:"executionResult"`
	OutputText      string `json:"outputText"`
	StacktraceText  string `json:"stacktraceText"`
}

var scriptLineRe = regexp.MustCompile(`\.groovy:(\d+)\)`)

// Err returns the exception of the script, nil if there was none: the whole message (a compilation error has
// several lines) without the stack trace, plus the script line it was thrown from. Commerce 2211 sends no stack
// trace: there the line is known only for a compilation error, as part of its message.
func (r *ScriptResult) Err() error {
	if r.StacktraceText == "" {
		return nil
	}
	msg, stack, _ := strings.Cut(r.StacktraceText, "\n\tat ")
	msg = strings.TrimSpace(msg)
	if m := scriptLineRe.FindStringSubmatch(stack); m != nil {
		msg += " (script line " + m[1] + ")"
	}
	return errors.New(msg)
}

// ExecuteScript runs a Groovy script via the HAC scripting console. An exception in the script is not an
// error here: see ScriptResult.Err.
func (c *Client) ExecuteScript(req ScriptRequest) (*ScriptResult, error) {
	var result ScriptResult
	if err := c.postJSON("/console/scripting/execute", url.Values{
		"script":     {req.Script},
		"scriptType": {"groovy"},
		"commit":     {strconv.FormatBool(req.Commit)},
	}, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
