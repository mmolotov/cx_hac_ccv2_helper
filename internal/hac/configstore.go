package hac

import "net/url"

// SetConfigProperty writes a single property to the HAC platform config store
// via POST /platform/configstore with form body key=...&val=...
func (c *Client) SetConfigProperty(key, value string) error {
	_, err := c.post("/platform/configstore", url.Values{"key": {key}, "val": {value}})
	return err
}
