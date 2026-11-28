package vault

import (
	"sync"
	"time"
)

// noLeaseTTL is how long a token without a lease duration is reused.
const noLeaseTTL = time.Hour

// TokenCache keeps Vault tokens from Kubernetes auth logins, so each source
// logs in once per token lifetime and not on every sync. Every login creates a
// token and a lease in Vault, so logging in on each sync fills Vault up.
type TokenCache struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]cachedToken
}

type cachedToken struct {
	token   string
	renewAt time.Time
}

// NewTokenCache returns an empty cache.
func NewTokenCache() *TokenCache {
	return &TokenCache{now: time.Now, entries: map[string]cachedToken{}}
}

func (c *TokenCache) get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || !c.now().Before(entry.renewAt) {
		return "", false
	}
	return entry.token, true
}

// put stores a token until two thirds of its lifetime have passed.
func (c *TokenCache) put(key, token string, ttl time.Duration) {
	if ttl <= 0 {
		ttl = noLeaseTTL
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for k, entry := range c.entries {
		if !now.Before(entry.renewAt) {
			delete(c.entries, k)
		}
	}
	c.entries[key] = cachedToken{token: token, renewAt: now.Add(ttl * 2 / 3)}
}

func (c *TokenCache) drop(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}
