package hac

import "net/url"

// ChangeLogLevel sets a Log4j logger to the given level via POST /platform/log4j/changeLevel.
func (c *Client) ChangeLogLevel(loggerName, levelName string) error {
	_, err := c.post("/platform/log4j/changeLevel", url.Values{"loggerName": {loggerName}, "levelName": {levelName}})
	return err
}
