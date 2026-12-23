package hac

// ClearRegionCache clears all region caches via POST /monitoring/cache/regionCache/clear.
func (c *Client) ClearRegionCache() error {
	_, err := c.post("/monitoring/cache/regionCache/clear", nil)
	return err
}
