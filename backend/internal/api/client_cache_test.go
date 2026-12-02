package api

import (
	"sync"
	"testing"
	"time"

	"ddns-by-dnspod/internal/dnspod"
)

func TestClientCacheDoesNotBlockOtherAccountsWhileBuilding(t *testing.T) {
	cc := newClientCache(time.Minute)
	started := make(chan uint, 2)
	release := make(chan struct{})
	build := func(id uint) func() (*dnspod.Client, error) {
		return func() (*dnspod.Client, error) {
			started <- id
			if id == 1 {
				<-release
			}
			return &dnspod.Client{}, nil
		}
	}

	first := make(chan struct{})
	go func() {
		defer close(first)
		_, _ = cc.getOrBuild(1, build(1))
	}()
	if id := <-started; id != 1 {
		t.Fatalf("first build for account %d, want 1", id)
	}

	second := make(chan struct{})
	go func() {
		defer close(second)
		_, _ = cc.getOrBuild(2, build(2))
	}()
	select {
	case id := <-started:
		if id != 2 {
			t.Fatalf("second build for account %d, want 2", id)
		}
	case <-time.After(time.Second):
		t.Fatal("a slow account blocked another account's build")
	}

	close(release)
	<-first
	<-second
}

func TestClientCacheDiscardsBuildInvalidatedWhileRunning(t *testing.T) {
	cc := newClientCache(time.Minute)
	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	calls := 0
	build := func() (*dnspod.Client, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		close(started)
		<-release
		return &dnspod.Client{}, nil
	}

	done := make(chan struct{})
	var err error
	go func() {
		defer close(done)
		_, err = cc.getOrBuild(1, build)
	}()
	<-started
	cc.remove(1)
	close(release)
	<-done

	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("build called %d times, want 1", calls)
	}
	if err == nil {
		t.Fatal("a build invalidated by an account change must answer an error, not the stale client")
	}
	cc.mu.Lock()
	n := len(cc.clients)
	cc.mu.Unlock()
	if n != 0 {
		t.Fatalf("cached %d clients, want 0: the invalidated client must not be cached", n)
	}
}
