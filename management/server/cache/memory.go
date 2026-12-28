package cache

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/eko/gocache/lib/v4/store"
)

// MemoryStoreType is the store type reported by the in-memory store. It keeps
// the value the go-cache backed store reported.
const MemoryStoreType = "go-cache"

const tagKeyPattern = "gocache_tag_%s"

// defaultMaxEntries bounds the number of entries (live or expired) kept in a
// memory store, so a flood of distinct keys cannot grow it without limit.
const defaultMaxEntries = 100_000

var (
	errMemoryNotFound  = errors.New("value not found in memory store")
	errInvalidKeyType  = errors.New("cache key must be a string")
	errMemoryStoreFull = errors.New("memory store is full")
)

type memoryItem struct {
	value   any
	expires time.Time // zero means no expiry
	tags    []string  // tag keys (formatted with tagKeyPattern) this entry is indexed under
}

func (i memoryItem) expired(now time.Time) bool {
	return !i.expires.IsZero() && now.After(i.expires)
}

// memoryStore is an in-memory TTL map. A TTL of 0 means the store's default
// timeout, a negative TTL means no expiry. Expired entries are hidden on read
// and swept at most once per cleanup interval on write.
type memoryStore struct {
	mu              sync.Mutex
	items           map[string]memoryItem
	tags            map[string]map[string]struct{}
	defaultTTL      time.Duration
	cleanupInterval time.Duration
	lastSweep       time.Time
	maxEntries      int
}

func newMemoryStore(maxTimeout, cleanupInterval time.Duration) Store {
	return &memoryStore{
		items:           make(map[string]memoryItem),
		tags:            make(map[string]map[string]struct{}),
		defaultTTL:      maxTimeout,
		cleanupInterval: cleanupInterval,
		lastSweep:       time.Now(),
		maxEntries:      defaultMaxEntries,
	}
}

func stringKey(key any) (string, error) {
	k, ok := key.(string)
	if !ok {
		return "", fmt.Errorf("%w, got %T", errInvalidKeyType, key)
	}
	return k, nil
}

func (s *memoryStore) expiry(now time.Time, ttl time.Duration) time.Time {
	if ttl == 0 {
		ttl = s.defaultTTL
	}
	if ttl <= 0 {
		return time.Time{}
	}
	return now.Add(ttl)
}

// sweepLocked drops expired entries when the cleanup interval has passed.
func (s *memoryStore) sweepLocked(now time.Time) {
	if s.cleanupInterval <= 0 || now.Sub(s.lastSweep) < s.cleanupInterval {
		return
	}
	s.sweepExpiredLocked(now)
}

// sweepExpiredLocked drops every expired entry, regardless of the cleanup interval.
func (s *memoryStore) sweepExpiredLocked(now time.Time) {
	s.lastSweep = now
	for k, it := range s.items {
		if it.expired(now) {
			s.removeLocked(k)
		}
	}
}

// removeLocked deletes key and drops it from every tag it was indexed under.
func (s *memoryStore) removeLocked(key string) {
	it, ok := s.items[key]
	if !ok {
		return
	}
	delete(s.items, key)
	s.untagLocked(key, it.tags)
}

// untagLocked removes key from the given tags and deletes tags left empty.
func (s *memoryStore) untagLocked(key string, tags []string) {
	for _, tk := range tags {
		members, ok := s.tags[tk]
		if !ok {
			continue
		}
		delete(members, key)
		if len(members) == 0 {
			delete(s.tags, tk)
		}
	}
}

// makeRoomLocked makes sure a new entry can be stored without exceeding
// maxEntries. It first drops expired entries, then evicts the entry that
// expires first. Entries without expiry count as expiring last. It reports
// whether there is room.
func (s *memoryStore) makeRoomLocked(now time.Time) bool {
	if s.maxEntries <= 0 || len(s.items) < s.maxEntries {
		return true
	}
	s.sweepExpiredLocked(now)
	if len(s.items) < s.maxEntries {
		return true
	}

	var victim string
	var victimExpiry time.Time
	found := false
	for k, it := range s.items {
		if !found || expiresBefore(it.expires, victimExpiry) {
			victim, victimExpiry, found = k, it.expires, true
		}
	}
	if !found {
		return false
	}
	s.removeLocked(victim)
	return true
}

// expiresBefore orders expiry times with the zero value (no expiry) last.
func expiresBefore(a, b time.Time) bool {
	if a.IsZero() {
		return false
	}
	if b.IsZero() {
		return true
	}
	return a.Before(b)
}

func (s *memoryStore) getLocked(key string, now time.Time) (memoryItem, bool) {
	it, ok := s.items[key]
	if !ok || it.expired(now) {
		return memoryItem{}, false
	}
	return it, true
}

func (s *memoryStore) Get(_ context.Context, key any) (any, error) {
	k, err := stringKey(key)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.getLocked(k, time.Now())
	if !ok {
		return nil, store.NotFoundWithCause(errMemoryNotFound)
	}
	return it.value, nil
}

func (s *memoryStore) GetWithTTL(_ context.Context, key any) (any, time.Duration, error) {
	k, err := stringKey(key)
	if err != nil {
		return nil, 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	it, ok := s.getLocked(k, now)
	if !ok {
		return nil, 0, store.NotFoundWithCause(errMemoryNotFound)
	}
	// Same as eko/gocache's go-cache store: time.Until(expiration), which is
	// a large negative duration for items without expiry.
	return it.value, it.expires.Sub(now), nil
}

func (s *memoryStore) Set(_ context.Context, key any, value any, options ...store.Option) error {
	k, err := stringKey(key)
	if err != nil {
		return err
	}
	opts := store.ApplyOptions(options...)

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.sweepLocked(now)

	// Overwriting replaces the old tag memberships, so tags the entry no
	// longer carries do not keep pointing at it.
	if _, exists := s.items[k]; exists {
		s.removeLocked(k)
	} else if !s.makeRoomLocked(now) {
		return errMemoryStoreFull
	}

	item := memoryItem{value: value, expires: s.expiry(now, opts.Expiration)}
	for _, tag := range opts.Tags {
		tk := fmt.Sprintf(tagKeyPattern, tag)
		if s.tags[tk] == nil {
			s.tags[tk] = make(map[string]struct{})
		}
		if _, dup := s.tags[tk][k]; dup {
			continue
		}
		s.tags[tk][k] = struct{}{}
		item.tags = append(item.tags, tk)
	}
	s.items[k] = item
	return nil
}

func (s *memoryStore) Delete(_ context.Context, key any) error {
	k, err := stringKey(key)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeLocked(k)
	return nil
}

func (s *memoryStore) Invalidate(_ context.Context, options ...store.InvalidateOption) error {
	opts := store.ApplyInvalidateOptions(options...)

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, tag := range opts.Tags {
		tk := fmt.Sprintf(tagKeyPattern, tag)
		for k := range s.tags[tk] {
			// Also drops k from its other tags.
			s.removeLocked(k)
		}
		delete(s.tags, tk)
	}
	return nil
}

func (s *memoryStore) Clear(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = make(map[string]memoryItem)
	s.tags = make(map[string]map[string]struct{})
	return nil
}

func (s *memoryStore) GetType() string {
	return MemoryStoreType
}

// SetNX stores value only when no unexpired entry exists under key.
func (s *memoryStore) SetNX(_ context.Context, key, value string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.sweepLocked(now)
	if _, ok := s.getLocked(key, now); ok {
		return false, nil
	}
	// An expired entry under key is replaced; its tags go with it.
	if _, exists := s.items[key]; exists {
		s.removeLocked(key)
	} else if !s.makeRoomLocked(now) {
		return false, errMemoryStoreFull
	}
	s.items[key] = memoryItem{value: value, expires: s.expiry(now, ttl)}
	return true, nil
}

// GetDel reads the value under key and removes it atomically, so no value is
// consumed twice.
func (s *memoryStore) GetDel(_ context.Context, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.getLocked(key, time.Now())
	if !ok {
		return "", false, nil
	}
	s.removeLocked(key)

	str, isStr := it.value.(string)
	if !isStr {
		return "", false, fmt.Errorf("cached value is %T, not a string", it.value)
	}
	return str, true, nil
}
