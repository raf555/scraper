package redis

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"
)

// GetJSON reads key and decodes it into a T. ok is false when the key doesn't exist.
func (c *Client) GetJSON[T any](ctx context.Context, operation, key string) (value T, ok bool, err error) {
	raw, ok, err := c.Get(ctx, operation, key)
	if err != nil || !ok {
		return value, false, err
	}

	if err := json.Unmarshal(raw, &value); err != nil {
		return value, false, fmt.Errorf("decoding json: %w", err)
	}

	return value, true, nil
}

// SetJSON encodes value as JSON and stores it under key for ttl.
func (c *Client) SetJSON(ctx context.Context, operation, key string, value any, ttl time.Duration) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encoding json: %w", err)
	}

	return c.Set(ctx, operation, key, raw, ttl)
}
