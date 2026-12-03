// Package api provides the HTTP interface layer.
package api

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"ddns-by-dnspod/internal/acme"
	"ddns-by-dnspod/internal/api/middleware"
	"ddns-by-dnspod/internal/auth"
	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/ddns"
	"ddns-by-dnspod/internal/dnspod"
	"ddns-by-dnspod/internal/ipdetect"
	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
	"ddns-by-dnspod/internal/store"
)

// clientCacheTTL is how long a DNSPod client is reused before it is rebuilt,
// which also bounds how long a rotated credential can stay in memory
const clientCacheTTL = 10 * time.Minute

type cachedClient struct {
	client  *dnspod.Client
	expires time.Time
}

// errClientStale is answered when a build loses the race against an account
// change: the credentials it was made from are already dropped, so the caller
// is asked to retry rather than handed a client built on the old ones.
var errClientStale = errors.New("the account changed while its client was being built, retry the request")

// clientBuild is a one-per-account placeholder. Requests for the same account
// wait on it and reuse the outcome instead of each opening their own DB row
// and decryption.
type clientBuild struct {
	done  chan struct{}
	cli   *dnspod.Client
	err   error
	stale bool
}

// clientCache reuses DNSPod clients per account, so their read caches survive
// across requests instead of being dropped with a per-request client
type clientCache struct {
	mu       sync.Mutex
	ttl      time.Duration
	clients  map[uint]cachedClient
	building map[uint]*clientBuild
	versions map[uint]uint64
}

func newClientCache(ttl time.Duration) *clientCache {
	return &clientCache{
		ttl:      ttl,
		clients:  make(map[uint]cachedClient),
		building: make(map[uint]*clientBuild),
		versions: make(map[uint]uint64),
	}
}

func (cc *clientCache) removeExpiredLocked(now time.Time) {
	for id, c := range cc.clients {
		if now.After(c.expires) {
			delete(cc.clients, id)
		}
	}
}

// getOrBuild returns the cached client, building and storing it when the entry
// is missing or expired. The build runs outside the lock: only the placeholder
// is held under it, so one slow account cannot delay every other account.
//
// The placeholder is installed under the same lock hold that decided it is
// missing. Deciding and installing in two steps would let two cold-start
// requests each install their own and overwrite the other, turning one build
// into several.
//
// A version counter keeps the old race from coming back. An account change
// bumps it while dropping the client; a build that started before that commit
// sees the mismatch and is discarded rather than cached with stale credentials.
func (cc *clientCache) getOrBuild(id uint, build func() (*dnspod.Client, error)) (*dnspod.Client, error) {
	cc.mu.Lock()
	now := time.Now()
	cc.removeExpiredLocked(now)
	if c, ok := cc.clients[id]; ok && now.Before(c.expires) {
		cc.mu.Unlock()
		return c.client, nil
	}
	if ongoing, ok := cc.building[id]; ok {
		cc.mu.Unlock()
		<-ongoing.done
		if ongoing.err != nil {
			return nil, ongoing.err
		}
		if ongoing.stale {
			// The build finished but was dropped for stale credentials.
			// Retrying here would only rebuild on the same losing race, so
			// the caller is asked to retry the request instead.
			return nil, errClientStale
		}
		return ongoing.cli, nil
	}
	version := cc.versions[id]
	ongoing := &clientBuild{done: make(chan struct{})}
	cc.building[id] = ongoing
	cc.mu.Unlock()

	return cc.build(id, version, ongoing, build)
}

// build runs one client build, releasing the per-account placeholder whatever
// the outcome - including a panic inside the build, which would otherwise
// leave the next caller for this account waiting forever.
func (cc *clientCache) build(id uint, version uint64, ongoing *clientBuild, build func() (*dnspod.Client, error)) (cli *dnspod.Client, err error) {
	defer func() {
		if r := recover(); r != nil {
			cli, err = nil, fmt.Errorf("panic building the client: %v", r)
		}
		cc.mu.Lock()
		delete(cc.building, id)
		stored := err == nil && cc.versions[id] == version
		if stored {
			cc.clients[id] = cachedClient{client: cli, expires: time.Now().Add(cc.ttl)}
		}
		ongoing.cli, ongoing.err = cli, err
		ongoing.stale = !stored && err == nil
		close(ongoing.done)
		cc.mu.Unlock()
		if !stored && err == nil {
			cli, err = nil, errClientStale
		}
	}()

	return build()
}

// remove drops a cached client, used when an account changes or is deleted.
// The version entry stays behind either way: a build that started before the
// drop compares against it to decide its result is stale, and deleting the
// entry would make that comparison pass again. That leaves one 8-byte entry
// per account ever created - unbounded in principle, but accounts are created
// by a human in a settings page, so the map stays a rounding error.
func (cc *clientCache) remove(id uint) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	cc.versions[id]++
	delete(cc.clients, id)
}

// Server holds the dependencies required by the interface layer
type Server struct {
	cfg       *config.Config
	store     *store.Store
	scheduler *ddns.Scheduler
	detector  *ipdetect.Detector
	sender    *notifier.Sender
	verifier  *auth.Verifier
	acme      *acme.Manager
	clients   *clientCache
	// domains answers which domains an account holds, which is what a
	// certificate name is checked against. An interface rather than a call into
	// the client cache, so a test can answer it without reaching DNSPod.
	domains domainCatalog
}

// domainCatalog is the one question the certificate name check asks.
type domainCatalog interface {
	OwnedDomains(ctx context.Context, accountID uint) ([]string, error)
}

// dnspodCatalog reads the answer through the account's own credentials.
type dnspodCatalog struct{ server *Server }

func (c dnspodCatalog) OwnedDomains(ctx context.Context, accountID uint) ([]string, error) {
	cli, err := c.server.clientFor(accountID)
	if err != nil {
		return nil, err
	}
	domains, err := cli.ListDomains(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(domains))
	for i := range domains {
		names = append(names, domains[i].Name)
	}
	return names, nil
}

// NewServer builds the API server
func NewServer(cfg *config.Config, st *store.Store, sch *ddns.Scheduler, det *ipdetect.Detector, snd *notifier.Sender, v *auth.Verifier, certs *acme.Manager) *Server {
	s := &Server{
		cfg:       cfg,
		store:     st,
		scheduler: sch,
		detector:  det,
		sender:    snd,
		verifier:  v,
		acme:      certs,
		clients:   newClientCache(clientCacheTTL),
	}
	s.domains = dnspodCatalog{server: s}
	return s
}

// clientFor builds a DNSPod client for an account; accountID 0 means the default account.
// Clients are reused per account so their read caches actually take effect.
func (s *Server) clientFor(accountID uint) (*dnspod.Client, error) {
	// Resolved to an id only: the row itself is read again inside the critical
	// section below. A credential rotation that commits while this request is
	// running drops the cached client, and a client built from a row read before
	// that commit would put the old credentials back for a whole TTL.
	if accountID == 0 {
		account, err := s.resolveAccount(0)
		if err != nil {
			return nil, err
		}
		accountID = account.ID
	}
	return s.clients.getOrBuild(accountID, func() (*dnspod.Client, error) {
		account, err := s.resolveAccount(accountID)
		if err != nil {
			return nil, err
		}
		secretKey, err := s.store.Encryptor().Decrypt(account.SecretKey)
		if err != nil {
			return nil, fmt.Errorf("decrypt account secret key: %w", err)
		}
		ttl := dnspod.CacheTTL{}
		if s.cfg.Cache.Enabled {
			ttl = dnspod.CacheTTL{
				Domains: time.Duration(s.cfg.Cache.DomainsSec) * time.Second,
				Records: time.Duration(s.cfg.Cache.RecordsSec) * time.Second,
				Lines:   time.Duration(s.cfg.Cache.LinesSec) * time.Second,
			}
		}
		return dnspod.NewClientWithCache(account.SecretID, secretKey, s.cfg.DNSPod.Endpoint,
			s.cfg.DNSPod.Timeout, ttl)
	})
}

// resolveAccount resolves an account: explicit ID first, then the default account, then a single row
func (s *Server) resolveAccount(accountID uint) (*model.Account, error) {
	var account model.Account

	if accountID > 0 {
		if err := s.store.DB().First(&account, accountID).Error; err != nil {
			return nil, &accountError{msg: fmt.Sprintf("account not found (id=%d)", accountID)}
		}
		return &account, nil
	}

	if err := s.store.DB().Where("is_default = ?", true).First(&account).Error; err == nil {
		return &account, nil
	}
	if err := s.store.DB().First(&account).Error; err != nil {
		return nil, &accountError{
			msg:  "no Tencent Cloud account is configured yet, add one first",
			code: CodeNoAccount,
		}
	}
	return &account, nil
}

// parseID parses the id path parameter. On failure the response is already written and 0 is returned, so callers must return at once.
func parseID(c *gin.Context) uint {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		badRequest(c, "invalid resource id")
		return 0
	}
	return uint(id)
}

// parseAccountID reads account_id from the query; 0 means the default account.
//
// An API key call may not choose an account: the key is bound to one, and
// letting the request pick would be a way around that binding.
//
// The boolean reports whether the value was usable. Unlike parseID it cannot use
// 0 as the failure marker, because 0 is the valid "default account" answer. When
// it is false the response is already written and the caller must return at once,
// otherwise the handler writes a second response on top of the 400.
func parseAccountID(c *gin.Context) (uint, bool) {
	if key, ok := middleware.APIKeyFrom(c); ok {
		return key.AccountID, true
	}

	raw := c.Query("account_id")
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		badRequest(c, "invalid account_id")
		return 0, false
	}
	return uint(id), true
}

// parseGroupID reads the group_id query parameter; 0 means no group filter.
//
// An unparsable value is ignored rather than rejected: a group is only ever a
// filter here, so falling back to "all records" keeps a stale link useful
// instead of turning it into an error.
func parseGroupID(c *gin.Context) uint64 {
	raw := strings.TrimSpace(c.Query("group_id"))
	if raw == "" {
		return 0
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// parseRecordID reads the DNSPod record ID from the path parameter
func parseRecordID(c *gin.Context) uint64 {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		badRequest(c, "invalid record id")
		return 0
	}
	return id
}
