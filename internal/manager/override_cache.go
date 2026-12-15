package manager

import "sync"

// A handler shares one entry across reads. Never retain profile contents.
type overrideCache struct {
	mu              sync.Mutex
	profile, digest string
	ports, logs     bool
}

func (c *overrideCache) available(id string, raw []byte) (bool, bool) {
	if c == nil {
		return overrideAvailability(raw)
	}
	digest := configDigest(raw)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.profile != id || c.digest != digest {
		c.ports, c.logs = overrideAvailability(raw)
		c.profile, c.digest = id, digest
	}
	return c.ports, c.logs
}
