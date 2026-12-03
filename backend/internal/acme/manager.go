// Package acme issues and renews TLS certificates through an ACME server,
// answering the DNS-01 challenge through the DNSPod account this deployment
// already writes records with.
//
// It is here because the certificate a TLS application needs is the one thing
// this server is already positioned to fetch: it holds the DNS credentials and
// it runs on a schedule, which is the whole of what an ACME client needs. The
// files land under the configured directory with the names certbot uses, so an
// application configured for certbot needs no change at all.
package acme

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"gorm.io/gorm"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/dnspod"
	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
	"ddns-by-dnspod/internal/notify"
	"ddns-by-dnspod/internal/store"
)

// errWrite is the one failure that happens on this side of the wire.
var errWrite = errors.New("the certificate could not be written to disk")

// errIssuanceRunning is what Start answers when this certificate already has a
// run in flight. The renewal check treats it as nothing to do: the minute tick
// and the check at start can look at the same row, and whoever got there first
// is enough.
var errIssuanceRunning = errors.New("an issuance for this certificate is already running")

// Manager owns the certificates: it runs issuance in the background, writes the
// files where the TLS applications can reach them, and announces the outcome.
type Manager struct {
	store  *store.Store
	cfg    config.ACMEConfig
	dnspod config.DNSPodConfig
	sender *notifier.Sender

	// One issuance per certificate at a time, the way the DDNS executor holds
	// one run per task: the schedule and the button can both ask at once.
	mu      sync.Mutex
	running map[uint]struct{}
	// cancels holds the run context of each in-flight issuance, so deleting
	// the certificate can stop the run instead of letting it spend the rest
	// of its budget signing for a row that no longer exists.
	cancels map[uint]context.CancelFunc

	// accountMu guards the account key, which is read and written back as one
	// row: two issuances at once would otherwise each write a key of their own
	// and the second would lose the account the first registered.
	accountMu sync.Mutex

	// slots bounds how many issuances are in flight at once, and inflight counts
	// the ones that are still going, so shutdown can give them a moment.
	slots    chan struct{}
	inflight sync.WaitGroup
}

// maxConcurrentIssuances is how many certificates are issued at the same time.
//
// An issuance is slow and rare, and both ends of it prefer a small number: a
// morning when every certificate is due should not become that many orders at
// the CA and that many record writes at DNSPod in the same second.
const maxConcurrentIssuances = 2

// NewManager builds the certificate manager.
func NewManager(st *store.Store, cfg config.ACMEConfig, dnspodCfg config.DNSPodConfig, sender *notifier.Sender) *Manager {
	return &Manager{
		store:   st,
		cfg:     cfg,
		dnspod:  dnspodCfg,
		sender:  sender,
		running: make(map[uint]struct{}),
		cancels: make(map[uint]context.CancelFunc),
		slots:   make(chan struct{}, maxConcurrentIssuances),
	}
}

// Enabled reports whether the manager is configured to run at all.
func (m *Manager) Enabled() bool { return m.cfg.Enabled }

// Config is what the API needs to answer with: where the files land, and how
// long before expiry a renewal is due.
func (m *Manager) Config() config.ACMEConfig { return m.cfg }

// OutputPath is the directory one certificate's files are written to: a
// subdirectory of the configured root, named after the certificate unless it
// named a subdirectory of its own.
//
// The subdirectory is checked when it is stored, so this only joins the two:
// nothing a certificate carries can walk out of the root.
func (m *Manager) OutputPath(cert *model.Certificate) string {
	sub := cert.OutputDir
	if sub == "" {
		sub = cert.Name
	}
	return filepath.Join(m.cfg.OutputDir, sub)
}

// Start begins one issuance in the background and returns at once.
//
// Issuance is asynchronous because it outlives a request: the CA has to be
// asked to validate a challenge and answers when it is done, which takes tens
// of seconds, while the HTTP server gives up after one. The row is what the UI
// watches - RUNNING first, then OK or FAIL.
func (m *Manager) Start(id uint) error {
	var cert model.Certificate
	if err := m.store.DB().First(&cert, id).Error; err != nil {
		return err
	}
	if !m.tryStart(id) {
		return errIssuanceRunning
	}
	// Written before the goroutine starts, so the caller that has just asked
	// for a run reads RUNNING back rather than the status of the run before it.
	m.setStatus(id, model.CertStatusRUNNING, "issuing")

	runCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.cancels[id] = cancel
	m.mu.Unlock()

	// Counted here rather than inside the goroutine: shutdown waits on this
	// counter, and a run that has not started yet is still a run it has to know
	// about.
	m.inflight.Add(1)
	go func() {
		defer m.inflight.Done()
		defer m.finish(id)
		defer m.recoverIssuance(&cert)
		m.run(&cert, runCtx)
	}()
	return nil
}

// recoverIssuance keeps a panic inside one issuance from taking the process
// down with it.
//
// The run is its own goroutine, and the process it would end holds the HTTP
// server, the DDNS schedule and every other certificate. The ACME client in
// there is third-party code, so a panic is not something this side can rule
// out. This is the only place a panic is caught: anywhere else it should reach
// the surface, and a panic swallowed where it happened is a bug nobody sees.
func (m *Manager) recoverIssuance(cert *model.Certificate) {
	recovered := recover()
	if recovered == nil {
		return
	}
	slog.Error("recovered from a panic while issuing a certificate",
		"certificate", cert.ID,
		"name", cert.Name,
		"panic", recovered,
		"stack", string(debug.Stack()),
	)
	m.recordFailure(cert, nil, "the issuance failed unexpectedly")
}

// Wait blocks until no issuance is running, or until the context ends, and
// reports whether it finished waiting.
//
// Shutdown calls this so a run in flight gets the chance to take its challenge
// record back out of DNS - that record is the one thing an abandoned issuance
// leaves behind. It does not wait indefinitely: an issuance can take minutes,
// and a service that will not stop is worse than a leftover TXT record.
func (m *Manager) Wait(ctx context.Context) bool {
	done := make(chan struct{})
	go func() {
		m.inflight.Wait()
		close(done)
	}()

	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// RenewDue starts an issuance for every certificate that is due, and reports
// how many it started.
//
// The check runs every minute and each certificate carries its own expression,
// so a check only looks at the rows whose schedule fires now. A certificate
// with no not_after has never been issued, and one that has is due once it is
// inside its renewal window - its own, or the deployment default. A failure is
// left in the row and announced; the next matching check tries again, which is
// why the window is weeks wide.
func (m *Manager) RenewDue() (int, error) {
	return m.renewDue(true)
}

// RenewDueNow is the check that runs once at start.
//
// A schedule measured in days can fall inside a restart, and a certificate that
// came due while the process was down would otherwise wait for the next tick -
// up to a month with the default. This looks at every certificate inside its
// window regardless of where its own expression points; the tick that follows
// resumes the normal filtering.
func (m *Manager) RenewDueNow() (int, error) {
	return m.renewDue(false)
}

func (m *Manager) renewDue(scheduled bool) (int, error) {
	if !m.cfg.Enabled {
		return 0, nil
	}

	var certs []model.Certificate
	if err := m.store.DB().Where("renew_cron <> ''").Order("id").Find(&certs).Error; err != nil {
		return 0, fmt.Errorf("read the certificates: %w", err)
	}

	started := 0
	for _, cert := range dueForRenewal(certs, m.cfg.RenewBeforeDays, time.Now(), scheduled) {
		if err := m.Start(cert); err != nil {
			if errors.Is(err, errIssuanceRunning) {
				// Two checks met on the same row: not a failure, and saying so
				// at error level every time they do would bury the real ones.
				continue
			}
			slog.Error("could not start a renewal", "certificate", cert, "error", err)
			continue
		}
		started++
	}
	return started, nil
}

// dueForRenewal picks the certificates a check at this moment should issue.
//
// A scheduled check only looks at the rows whose own expression fires now; the
// check at start passes scheduled=false and looks at every row inside its
// window, because a schedule measured in days can fall inside a restart. A
// certificate that has never been issued counts as due either way, which is how
// asking for one without pressing the button works.
func dueForRenewal(certs []model.Certificate, fallbackDays int, now time.Time, scheduled bool) []uint {
	var due []uint
	for i := range certs {
		cert := certs[i]
		if cert.RenewCron == "" {
			continue
		}
		if scheduled && !cronFires(cert.RenewCron, now) {
			continue
		}
		window := cert.RenewBeforeDays
		if window <= 0 {
			window = fallbackDays
		}
		if window <= 0 {
			// Automatic renewal is off deployment-wide and this row did not
			// name a window of its own.
			continue
		}
		if cert.NotAfter != nil && cert.NotAfter.After(now.AddDate(0, 0, window)) {
			continue
		}
		due = append(due, cert.ID)
	}
	return due
}

// cronFires reports whether the expression is due in the minute now falls in.
//
// The check ticks every minute, so this is what turns one shared tick into a
// schedule per certificate. An expression the parser rejects cannot have been
// stored through the API; a row edited by hand answers false rather than
// stopping the check.
func cronFires(expr string, now time.Time) bool {
	schedule, err := cron.ParseStandard(expr)
	if err != nil {
		return false
	}
	minute := now.Truncate(time.Minute)
	return !schedule.Next(minute.Add(-time.Minute)).After(minute)
}

// AdoptLegacyAutoRenew gives the rows that had the old on/off switch the
// schedule it stood for.
//
// Automatic renewal used to be a boolean checked once a day at the configured
// hour; it is a schedule per certificate now. Without this, upgrading would
// silently turn every automatic renewal into a manual one.
//
// The switch is consumed rather than re-read: this runs on every start, and a
// certificate the operator later put back on manual - an empty schedule - must
// stay that way instead of being handed a schedule again on the next boot.
func (m *Manager) AdoptLegacyAutoRenew() error {
	db := m.store.DB()
	if !db.Migrator().HasColumn("certificates", "auto_renew") {
		return nil
	}
	// A row written before the column existed has NULL rather than an empty
	// string, so both spellings of "no schedule" are covered.
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(
			`UPDATE certificates SET renew_cron = ?
			 WHERE auto_renew = ? AND (renew_cron IS NULL OR renew_cron = '')`,
			m.cfg.DefaultRenewCron(), true,
		).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE certificates SET auto_renew = ? WHERE auto_renew = ?`, false, true).Error
	})
	if err != nil {
		return fmt.Errorf("adopt the legacy auto_renew switch: %w", err)
	}
	return nil
}

// run performs one issuance and records what came of it. parent is the run's
// own context: it is cancelled when the certificate is deleted mid-flight, so
// a run does not keep spending its budget on a row that no longer exists.
func (m *Manager) run(cert *model.Certificate, parent context.Context) {
	// The row is read again rather than trusting the caller's snapshot: a
	// deletion that commits between Start and this read would otherwise leave
	// the run signing for, and writing status into, a certificate that is gone.
	var fresh model.Certificate
	if err := m.store.DB().First(&fresh, cert.ID).Error; err != nil {
		slog.Info("certificate row is gone, aborting the issuance",
			"certificate", cert.ID, "name", cert.Name, "error", err)
		return
	}
	cert = &fresh
	names := cert.Domains.Strings()
	if len(names) == 0 {
		slog.Error("certificate has an unusable domain list", "certificate", cert.ID, "name", cert.Name)
		m.recordFailure(cert, nil, "this certificate has no usable domain list")
		return
	}

	ctx, cancel := context.WithTimeout(parent, time.Duration(m.cfg.Timeout)*time.Second)
	defer cancel()

	status, message, announce := m.issuance(ctx, cert, names)
	// Sent only now: issuance holds a concurrency slot, and a slow channel
	// must not keep the next certificate waiting for its turn.
	if announce {
		m.notify(cert, names, status, message)
	}
}

// issuance performs one issuance under a concurrency slot and records what came
// of it. It reports what is worth announcing but never sends: the caller does
// that once the slot is back.
func (m *Manager) issuance(ctx context.Context, cert *model.Certificate, names []string) (string, string, bool) {
	// Waiting for a slot counts against the run's own deadline: a run that
	// cannot start inside its time budget is reported like any other failure,
	// which is what the deadline would have done to it anyway.
	select {
	case m.slots <- struct{}{}:
		defer func() { <-m.slots }()
	case <-ctx.Done():
		m.recordFailure(cert, names, "the issuance ran out of time before it could start")
		return "", "", false
	}

	cli, err := m.clientFor(cert.AccountID)
	if err != nil {
		slog.Error("the DNSPod credentials of this account could not be read", "certificate", cert.ID, "name", cert.Name, "error", err)
		return m.failRun(cert, "the DNSPod credentials of this account could not be read")
	}
	accountKey, err := m.accountKey()
	if err != nil {
		slog.Error("the ACME account key could not be prepared", "certificate", cert.ID, "name", cert.Name, "error", err)
		return m.failRun(cert, "the ACME account key could not be prepared")
	}
	presenter, err := newDNSPresenter(ctx, cli)
	if err != nil {
		slog.Error("the domains of this account could not be listed", "certificate", cert.ID, "name", cert.Name, "error", err)
		return m.failRun(cert, "the domains of this account could not be listed")
	}

	job := newRun(m.cfg, cert.KeyType, names, accountKey, presenter)
	bundle, err := job.issue(ctx)
	if err != nil {
		slog.Error("certificate issuance failed", "certificate", cert.ID, "name", cert.Name, "error", err)
		return m.failRun(cert, failureReason(err))
	}
	m.rememberAccountURL(job.accountURL)

	dir := m.OutputPath(cert)
	if err := WriteFiles(dir, bundle, m.cfg.KeyFileMode); err != nil {
		slog.Error("the certificate files could not be written", "certificate", cert.ID, "name", cert.Name, "error", err)
		return m.failRun(cert, errWrite.Error())
	}

	now := time.Now()
	message := fmt.Sprintf("issued, valid until %s", bundle.NotAfter.Format("2006-01-02 15:04:05"))
	if err := m.store.DB().Model(&model.Certificate{}).Where("id = ?", cert.ID).Updates(map[string]any{
		"last_status":    model.CertStatusOK,
		"last_message":   message,
		"not_after":      bundle.NotAfter,
		"last_issued_at": now,
		"fail_count":     0,
	}).Error; err != nil {
		slog.Error("could not record the issuance result", "certificate", cert.ID, "error", err)
	}

	// The serial is worth a log line: it is what the file on disk can be
	// matched against when two certificates for the same name are in play.
	slog.Info("certificate issued",
		"certificate", cert.ID,
		"name", cert.Name,
		"serial", bundle.Serial,
		"valid_until", bundle.NotAfter.Format(time.RFC3339),
		"directory", dir,
	)

	return model.CertStatusOK, fmt.Sprintf("%s, files in %s", message, dir), cert.NotifyOnIssue
}

// setStatus writes what the run is doing, so the UI can show it while it
// happens.
func (m *Manager) setStatus(id uint, status, message string) {
	if err := m.store.DB().Model(&model.Certificate{}).Where("id = ?", id).
		Updates(map[string]any{"last_status": status, "last_message": message}).Error; err != nil {
		slog.Error("could not record the run status", "certificate", id, "error", err)
	}
}

// recordFailure writes a failed run and announces it.
//
// A failure is always announced: a certificate that quietly stopped renewing is
// the one outcome this feature exists to prevent, and it is invisible until the
// day a browser refuses the connection.
func (m *Manager) recordFailure(cert *model.Certificate, names []string, reason string) {
	m.writeFailure(cert, reason)
	m.notify(cert, names, model.CertStatusFAIL, reason)
}

// failRun writes a failed run and answers what is worth announcing. The
// announcement itself is left to the caller: the issuance paths send it after
// the concurrency slot is back.
func (m *Manager) failRun(cert *model.Certificate, reason string) (string, string, bool) {
	m.writeFailure(cert, reason)
	return model.CertStatusFAIL, reason, true
}

// writeFailure records a failed run and its reason.
func (m *Manager) writeFailure(cert *model.Certificate, reason string) {
	failCount := cert.FailCount + 1
	if err := m.store.DB().Model(&model.Certificate{}).Where("id = ?", cert.ID).Updates(map[string]any{
		"last_status":  model.CertStatusFAIL,
		"last_message": reason,
		"fail_count":   failCount,
	}).Error; err != nil {
		slog.Error("could not record the failure", "certificate", cert.ID, "error", err)
	}
	slog.Error("certificate issuance failed", "certificate", cert.ID, "name", cert.Name, "reason", reason)
}

// notify pushes a message through the channels bound to this certificate, or
// through the deployment defaults when it has no bindings of its own.
func (m *Manager) notify(cert *model.Certificate, names []string, status, message string) {
	// A run cancelled by a delete must not announce: the row is gone, and a
	// failure message about a certificate nobody can see or renew is noise.
	var exists int64
	if err := m.store.DB().Model(&model.Certificate{}).Where("id = ?", cert.ID).
		Count(&exists).Error; err == nil && exists == 0 {
		slog.Info("skipping the announcement of a deleted certificate",
			"certificate", cert.ID, "name", cert.Name)
		return
	}

	title := "Certificate issued"
	if status == model.CertStatusFAIL {
		title = "Certificate renewal failed"
	}
	msg := notifier.Message{
		Title:   title,
		Content: fmt.Sprintf("%s (%s) %s", cert.Name, strings.Join(names, ", "), message),
		Status:  status,
		Event:   model.NotifyEventCertificate,
		Time:    time.Now().Format("2006-01-02 15:04:05"),
	}
	// A failure can be announced before the names could be read - a row whose
	// domain list is unusable is announced exactly that way - so the field is
	// filled only when there is something to fill it with. Indexing it blind
	// was a panic, and a panic here ends the process.
	if len(names) > 0 {
		msg.Domain = names[0]
	}

	bindings, err := notify.Load(m.store.DB(), map[uint]model.NotificationList{cert.ID: cert.Notifications})
	if err != nil {
		slog.Error("could not resolve the notification channels", "certificate", cert.ID, "error", err)
		return
	}
	effective := bindings[cert.ID]
	if len(effective) == 0 {
		defaults, err := notify.LoadDefaults(m.store.DB())
		if err != nil {
			slog.Error("could not read the default notification bindings", "error", err)
			return
		}
		effective = defaults
	}

	// The send path is shared with the DDNS executor: bounded fan-out, one
	// log row per attempt. The manager's own issuance deadline governs here;
	// there is no separate announcement budget to hand in. If a certificate
	// ever grows past a handful of channels, the bounded fan-out could stretch
	// an issuance's announcement - that is when to pass a deadline like the
	// executor does.
	notify.Deliver(m.store.DB(), m.sender, model.NotifyOwnerCertificate, cert.ID, effective, msg, time.Time{})
}

// tryStart marks a certificate as being issued, and reports false when one is
// already running for it.
func (m *Manager) tryStart(id uint) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.running[id]; ok {
		return false
	}
	m.running[id] = struct{}{}
	return true
}

// Running reports whether an issuance is in flight for a certificate.
func (m *Manager) Running(id uint) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.running[id]
	return ok
}

// Stop cancels the in-flight issuance of a certificate, if any. Called after
// a successful delete, so a run that has already passed its row check stops
// at the next context check instead of writing DNS records, files and
// announcements for a certificate that is gone.
func (m *Manager) Stop(id uint) {
	m.mu.Lock()
	cancel, ok := m.cancels[id]
	m.mu.Unlock()
	if ok {
		cancel()
	}
}

// finish releases the in-flight mark of a certificate.
func (m *Manager) finish(id uint) {
	m.mu.Lock()
	delete(m.running, id)
	if cancel, ok := m.cancels[id]; ok {
		cancel()
		delete(m.cancels, id)
	}
	m.mu.Unlock()
}

// clientFor builds a DNSPod client for the account a certificate answers its
// challenges with.
//
// It is deliberately not cached: an issuance is rare enough that a fresh client
// costs nothing, and this keeps the certificate manager out of the client cache
// the request path owns.
func (m *Manager) clientFor(accountID uint) (*dnspod.Client, error) {
	var account model.Account
	if err := m.store.DB().First(&account, accountID).Error; err != nil {
		return nil, fmt.Errorf("read the account %d: %w", accountID, err)
	}
	secret, err := m.store.Encryptor().Decrypt(account.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("read the credentials of account %d: %w", accountID, err)
	}
	// An empty TTL set turns the read cache off: a challenge listing is read
	// once per issuance, and a stale zone list is the one thing that would put
	// the TXT record in the wrong place.
	return dnspod.NewClientWithCache(account.SecretID, secret, m.dnspod.Endpoint, m.dnspod.Timeout, dnspod.CacheTTL{})
}

// accountKey returns the ACME account key for the configured directory,
// creating one the first time a certificate is issued there.
//
// The key is the account at the CA, so it is stored encrypted like every other
// credential here. Losing it means registering again as a new account: the
// certificates issued so far stay valid, they simply cannot be managed through
// the old account any more.
func (m *Manager) accountKey() (crypto.Signer, error) {
	key, err := m.readAccountKey()
	switch {
	case err == nil:
		return key, nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return m.createAccountKey()
	default:
		return nil, err
	}
}

// accountEntry is one directory's account as the settings row stores it.
type accountEntry struct {
	Key        string `json:"key"`
	KeyHint    string `json:"key_hint"`
	AccountURL string `json:"account_url"`
}

// accountMap is the stored form of the acme.account setting.
type accountMap map[string]accountEntry

// loadAccounts reads the stored ACME accounts keyed by directory.
func (m *Manager) loadAccounts() (accountMap, error) {
	raw, found, err := m.store.Setting(context.Background(), store.AcmeAccountSettingKey)
	if err != nil {
		return nil, err
	}
	accounts := accountMap{}
	if !found {
		return accounts, nil
	}
	if err := json.Unmarshal([]byte(raw), &accounts); err != nil {
		return nil, fmt.Errorf("decode the ACME accounts: %w", err)
	}
	return accounts, nil
}

// saveAccounts writes the whole account map back. Small and infrequent, so the
// row is rewritten rather than patched.
func (m *Manager) saveAccounts(accounts accountMap) error {
	raw, err := json.Marshal(accounts)
	if err != nil {
		return fmt.Errorf("encode the ACME accounts: %w", err)
	}
	return m.store.SaveSetting(context.Background(), store.AcmeAccountSettingKey, string(raw))
}

// readAccountKey reads the stored key, reporting gorm.ErrRecordNotFound when
// this directory has none yet.
func (m *Manager) readAccountKey() (crypto.Signer, error) {
	accounts, err := m.loadAccounts()
	if err != nil {
		return nil, err
	}
	entry, ok := accounts[m.cfg.Directory]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	plain, err := m.store.Encryptor().Decrypt(entry.Key)
	if err != nil {
		return nil, fmt.Errorf("read the ACME account key: %w", err)
	}
	return parseKey([]byte(plain))
}

// createAccountKey generates and stores an account key.
//
// P-256 rather than RSA: every ACME server accepts it, and it is a fraction of
// the work to sign with on every request of an order.
func (m *Manager) createAccountKey() (crypto.Signer, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate the ACME account key: %w", err)
	}
	encoded, err := keyPEM(key)
	if err != nil {
		return nil, err
	}
	encrypted, err := m.store.Encryptor().Encrypt(string(encoded))
	if err != nil {
		return nil, fmt.Errorf("encrypt the ACME account key: %w", err)
	}

	// The account map is one row, so reading it and writing it back is one
	// step: without the lock two issuances would each store a key of their own
	// and the second would drop the account the first registered.
	m.accountMu.Lock()
	defer m.accountMu.Unlock()

	accounts, err := m.loadAccounts()
	if err != nil {
		return nil, err
	}
	if _, exists := accounts[m.cfg.Directory]; exists {
		// Another issuance created one in the meantime - the first certificate
		// after a cold start, or two tabs at once. The account is the same
		// either way, so the stored key is used rather than failing a run that
		// has nothing wrong with it.
		slog.Info("another run created the ACME account key first, using it", "directory", m.cfg.Directory)
		return m.readAccountKey()
	}
	entry := accountEntry{
		Key:     encrypted,
		KeyHint: keyHint(key.Public()),
	}
	accounts[m.cfg.Directory] = entry
	if err := m.saveAccounts(accounts); err != nil {
		return nil, fmt.Errorf("store the ACME account key: %w", err)
	}
	slog.Info("created an ACME account key", "directory", m.cfg.Directory, "key_hint", entry.KeyHint)
	return key, nil
}

// rememberAccountURL keeps the URL the CA answered with, which is the account's
// identity in its own logs and in any support conversation about it.
func (m *Manager) rememberAccountURL(url string) {
	if url == "" {
		return
	}
	// The same row the account key lives in: writing it back without the lock
	// would drop a key another issuance stored in the meantime.
	m.accountMu.Lock()
	defer m.accountMu.Unlock()

	accounts, err := m.loadAccounts()
	if err != nil {
		slog.Error("could not record the account URL", "error", err)
		return
	}
	entry, ok := accounts[m.cfg.Directory]
	if !ok || entry.AccountURL == url {
		return
	}
	entry.AccountURL = url
	accounts[m.cfg.Directory] = entry
	if err := m.saveAccounts(accounts); err != nil {
		slog.Error("could not record the account URL", "error", err)
	}
}

// keyHint is a short fingerprint of an account's public key, so a log line can
// name the account without carrying the key.
func keyHint(pub crypto.PublicKey) string {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:8])
}
