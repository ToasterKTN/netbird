package cache

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/eko/gocache/lib/v4/store"
)

func newTestMemoryStore(cleanup time.Duration) *memoryStore {
	return newMemoryStore(time.Minute, cleanup).(*memoryStore)
}

func tagKey(tag string) string {
	return fmt.Sprintf(tagKeyPattern, tag)
}

func TestMemoryStoreSweepRemovesExpiredKeysFromTags(t *testing.T) {
	ctx := context.Background()
	s := newTestMemoryStore(time.Millisecond)

	if err := s.Set(ctx, "a", 1, store.WithExpiration(5*time.Millisecond), store.WithTags([]string{"t1", "t2"})); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx, "b", 2, store.WithTags([]string{"t2"})); err != nil {
		t.Fatal(err)
	}

	time.Sleep(20 * time.Millisecond)
	// Any write after the cleanup interval triggers the sweep.
	if err := s.Set(ctx, "c", 3); err != nil {
		t.Fatal(err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items["a"]; ok {
		t.Fatal("expired key a was not swept")
	}
	if _, ok := s.tags[tagKey("t1")]; ok {
		t.Errorf("tag t1 still present after its only key expired: %v", s.tags[tagKey("t1")])
	}
	members := s.tags[tagKey("t2")]
	if _, ok := members["a"]; ok {
		t.Errorf("expired key a still listed under tag t2")
	}
	if _, ok := members["b"]; !ok {
		t.Errorf("live key b missing from tag t2")
	}
}

func TestMemoryStoreDeleteRemovesKeyFromTags(t *testing.T) {
	ctx := context.Background()
	s := newTestMemoryStore(time.Minute)

	if err := s.Set(ctx, "a", 1, store.WithTags([]string{"t1"})); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx, "b", 2, store.WithTags([]string{"t1", "t2"})); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "b"); err != nil {
		t.Fatal(err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tags[tagKey("t1")]["b"]; ok {
		t.Errorf("deleted key b still listed under tag t1")
	}
	if _, ok := s.tags[tagKey("t2")]; ok {
		t.Errorf("tag t2 still present after its only key was deleted")
	}
	if _, ok := s.tags[tagKey("t1")]["a"]; !ok {
		t.Errorf("key a missing from tag t1")
	}
}

func TestMemoryStoreGetDelRemovesKeyFromTags(t *testing.T) {
	ctx := context.Background()
	s := newTestMemoryStore(time.Minute)

	if err := s.Set(ctx, "a", "v", store.WithTags([]string{"t1"})); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.GetDel(ctx, "a"); err != nil || !found {
		t.Fatalf("GetDel: found=%v err=%v", found, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tags) != 0 {
		t.Errorf("tags left after GetDel: %v", s.tags)
	}
}

func TestMemoryStoreOverwriteReplacesTags(t *testing.T) {
	ctx := context.Background()
	s := newTestMemoryStore(time.Minute)

	if err := s.Set(ctx, "a", 1, store.WithTags([]string{"old"})); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx, "a", 2, store.WithTags([]string{"new"})); err != nil {
		t.Fatal(err)
	}

	s.mu.Lock()
	if _, ok := s.tags[tagKey("old")]; ok {
		t.Errorf("stale tag old still present after overwrite")
	}
	if _, ok := s.tags[tagKey("new")]["a"]; !ok {
		t.Errorf("key a missing from new tag")
	}
	if got := s.items["a"].tags; len(got) != 1 || got[0] != tagKey("new") {
		t.Errorf("item tags = %v, want [%s]", got, tagKey("new"))
	}
	s.mu.Unlock()

	// Invalidating the old tag must not delete the overwritten entry.
	if err := s.Invalidate(ctx, store.WithInvalidateTags([]string{"old"})); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Get(ctx, "a"); err != nil || v != 2 {
		t.Errorf("Get(a) = %v, %v; want 2", v, err)
	}
}

func TestMemoryStoreInvalidateCleansOtherTags(t *testing.T) {
	ctx := context.Background()
	s := newTestMemoryStore(time.Minute)

	if err := s.Set(ctx, "a", 1, store.WithTags([]string{"t1", "t2"})); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx, "b", 2, store.WithTags([]string{"t2"})); err != nil {
		t.Fatal(err)
	}
	if err := s.Invalidate(ctx, store.WithInvalidateTags([]string{"t1"})); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Get(ctx, "a"); err == nil {
		t.Errorf("key a still present after invalidating t1")
	}
	if v, err := s.Get(ctx, "b"); err != nil || v != 2 {
		t.Errorf("Get(b) = %v, %v; want 2", v, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tags[tagKey("t1")]; ok {
		t.Errorf("tag t1 still present after invalidation")
	}
	if _, ok := s.tags[tagKey("t2")]["a"]; ok {
		t.Errorf("invalidated key a still listed under tag t2")
	}
	if _, ok := s.tags[tagKey("t2")]["b"]; !ok {
		t.Errorf("key b missing from tag t2")
	}
}

func TestMemoryStoreNonStringKeyReturnsError(t *testing.T) {
	ctx := context.Background()
	s := newTestMemoryStore(time.Minute)

	calls := map[string]func() error{
		"Get": func() error {
			_, err := s.Get(ctx, 42)
			return err
		},
		"GetWithTTL": func() error {
			_, _, err := s.GetWithTTL(ctx, 42)
			return err
		},
		"Set": func() error {
			return s.Set(ctx, 42, "v")
		},
		"Delete": func() error {
			return s.Delete(ctx, []byte("k"))
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(); !errors.Is(err, errInvalidKeyType) {
				t.Errorf("%s with non-string key: err = %v, want %v", name, err, errInvalidKeyType)
			}
		})
	}
}

func TestMemoryStoreMaxEntries(t *testing.T) {
	ctx := context.Background()
	s := newTestMemoryStore(time.Hour)
	s.maxEntries = 3

	for _, k := range []string{"a", "b", "c"} {
		if err := s.Set(ctx, k, k, store.WithTags([]string{"t"})); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}

	// Overwriting an existing key at the cap must not evict anything.
	if err := s.Set(ctx, "c", "c2", store.WithTags([]string{"t"})); err != nil {
		t.Fatal(err)
	}
	if len(s.items) != 3 {
		t.Fatalf("len(items) = %d after overwrite, want 3", len(s.items))
	}
	if _, err := s.Get(ctx, "a"); err != nil {
		t.Fatalf("overwrite evicted a: %v", err)
	}

	// A new key at the cap evicts the entry that expires first, here "a".
	if err := s.Set(ctx, "d", "d"); err != nil {
		t.Fatal(err)
	}
	if len(s.items) != 3 {
		t.Errorf("len(items) = %d, want cap 3", len(s.items))
	}
	if _, err := s.Get(ctx, "a"); err == nil {
		t.Errorf("oldest entry a was not evicted")
	}
	s.mu.Lock()
	_, tagged := s.tags[tagKey("t")]["a"]
	s.mu.Unlock()
	if tagged {
		t.Errorf("evicted key a still listed under tag t")
	}

	// SetNX respects the cap as well.
	created, err := s.SetNX(ctx, "e", "e", time.Minute)
	if err != nil || !created {
		t.Fatalf("SetNX: created=%v err=%v", created, err)
	}
	if len(s.items) != 3 {
		t.Errorf("len(items) = %d after SetNX, want cap 3", len(s.items))
	}
}

func TestMemoryStoreMaxEntriesSweepsExpiredFirst(t *testing.T) {
	ctx := context.Background()
	s := newTestMemoryStore(time.Hour)
	s.maxEntries = 2

	if err := s.Set(ctx, "short", 1, store.WithExpiration(5*time.Millisecond), store.WithTags([]string{"t"})); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx, "long", 2); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)

	// The cleanup interval has not passed, but the cap forces a sweep.
	if err := s.Set(ctx, "new", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "long"); err != nil {
		t.Errorf("live entry long was evicted although an expired one existed: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items["short"]; ok {
		t.Errorf("expired entry short still stored")
	}
	if _, ok := s.tags[tagKey("t")]; ok {
		t.Errorf("tag t still present after its expired key was swept")
	}
}
