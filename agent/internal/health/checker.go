package health

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// CheckHTTP verifies that url returns a 2xx/3xx status within retries.
func CheckHTTP(ctx context.Context, url string, retries int, delay time.Duration) error {
	if url == "" {
		return nil
	}
	if retries <= 0 {
		retries = 3
	}
	if delay <= 0 {
		delay = 2 * time.Second
	}
	cli := &http.Client{Timeout: 5 * time.Second}
	var lastErr error
	for i := 0; i < retries; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := cli.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				return nil
			}
			lastErr = fmt.Errorf("health check returned HTTP %d", resp.StatusCode)
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	return fmt.Errorf("health check failed after %d attempts: %v", retries, lastErr)
}
