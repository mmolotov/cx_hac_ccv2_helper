package hac

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// QueryRequest holds parameters for a FlexibleSearch or SQL query.
type QueryRequest struct {
	Query              string
	MaxCount           int
	Locale             string
	QueryTimeout       int // milliseconds; 0 = disabled
	CancelQueryTimeout int // milliseconds; 0 = disabled
}

// QueryResult holds the parsed HAC query response.
type QueryResult struct {
	ResultCount   int             `json:"resultCount"`
	ExecutionTime int             `json:"executionTime"` // ms, server-reported
	Headers       []string        `json:"headers"`
	Results       [][]interface{} `json:"resultList"`
	Exception     *struct {
		Message string `json:"message"`
	} `json:"exception"`
	ExceptionStackTrace string `json:"exceptionStackTrace"` // up to 10 KB of frames, without the message
}

// err returns the message of a failed query; without one, the first lines of the stack trace.
func (r *QueryResult) err() error {
	if r.Exception == nil && r.ExceptionStackTrace == "" {
		return nil
	}
	if r.Exception != nil && r.Exception.Message != "" {
		// An unknown attribute adds a dump of the whole type to the message: 6 KB for Product.
		msg, _, _ := strings.Cut(r.Exception.Message, " , infoMap=")
		return errors.New("query error: " + msg)
	}
	lines := strings.SplitN(strings.TrimSpace(r.ExceptionStackTrace), "\n", 4)
	return errors.New("query error (HAC gave no message): " + strings.Join(lines[:min(3, len(lines))], "\n"))
}

// ExecuteFlexSearch runs a FlexibleSearch query.
func (c *Client) ExecuteFlexSearch(req QueryRequest) (*QueryResult, error) {
	return c.executeQuery("flexibleSearchQuery", req)
}

// ExecuteSQL runs a direct SQL query.
func (c *Client) ExecuteSQL(req QueryRequest) (*QueryResult, error) {
	return c.executeQuery("sqlQuery", req)
}

func (c *Client) executeQuery(queryParam string, req QueryRequest) (*QueryResult, error) {
	form := url.Values{
		queryParam: {req.Query},
		"maxCount": {strconv.Itoa(req.MaxCount)},
		"commit":   {"false"},
		"user":     {"admin"},
	}
	if req.Locale != "" {
		form.Set("locale", req.Locale)
	}
	if req.QueryTimeout > 0 {
		form.Set("queryTimeout", strconv.Itoa(req.QueryTimeout))
	}
	if req.CancelQueryTimeout > 0 {
		form.Set("cancelQueryTimeout", strconv.Itoa(req.CancelQueryTimeout))
	}
	var result QueryResult
	if err := c.postJSON("/console/flexsearch/execute", form, &result); err != nil {
		return nil, err
	}
	if err := result.err(); err != nil {
		return nil, err
	}
	return &result, nil
}
