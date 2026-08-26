package server

import (
	"context"
	"sync"
	"time"

	"wellspiking.ai/platform/kasm-manager/internal/platform"
)

// routeCache keeps workspace endpoints and credentials in memory for a short
// window. Without it every proxied asset request would hit the API server, and
// a single desktop loads dozens of them.
type routeCache struct {
	resolver WorkspaceRouteResolver
	ttl      time.Duration
	now      func() time.Time

	mutex   sync.RWMutex
	entries map[string]routeCacheEntry
}

type routeCacheEntry struct {
	route     platform.WorkspaceRoute
	expiresAt time.Time
}

func newRouteCache(resolver WorkspaceRouteResolver, ttl time.Duration) *routeCache {
	return &routeCache{
		resolver: resolver,
		ttl:      ttl,
		now:      time.Now,
		entries:  map[string]routeCacheEntry{},
	}
}

func (cache *routeCache) resolve(
	ctx context.Context,
	namespace string,
	name string,
) (platform.WorkspaceRoute, error) {
	key := namespace + "/" + name
	if route, ok := cache.lookup(key); ok {
		return route, nil
	}

	route, err := cache.resolver.ResolveRoute(ctx, namespace, name)
	if err != nil {
		return platform.WorkspaceRoute{}, err
	}
	cache.store(key, route)
	return route, nil
}

// invalidate drops a cached entry, for example after a workspace password is
// reset.
func (cache *routeCache) invalidate(namespace string, name string) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	delete(cache.entries, namespace+"/"+name)
}

func (cache *routeCache) lookup(key string) (platform.WorkspaceRoute, bool) {
	cache.mutex.RLock()
	defer cache.mutex.RUnlock()
	entry, ok := cache.entries[key]
	if !ok || !cache.now().Before(entry.expiresAt) {
		return platform.WorkspaceRoute{}, false
	}
	return entry.route, true
}

func (cache *routeCache) store(key string, route platform.WorkspaceRoute) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cache.entries[key] = routeCacheEntry{
		route:     route,
		expiresAt: cache.now().Add(cache.ttl),
	}
}
