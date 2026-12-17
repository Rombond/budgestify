package notify

import (
	"context"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/schedule"
	"github.com/Rombond/budgestify/backend/internal/secretbox"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Limits and defaults.
const (
	// MaxSubscriptions caps the subscribed browsers of one User.
	MaxSubscriptions = 20
	// MaxEndpointLen caps a subscription endpoint URL.
	MaxEndpointLen = 2048
	// SweepInterval is how often the alert engine runs.
	SweepInterval = 15 * time.Minute
	// SendTimeout bounds one push; userBudget bounds one User's part of a sweep.
	SendTimeout = 5 * time.Second
	userBudget  = 60 * time.Second
	// sendWorkers is how many of one User's browsers are pushed to at once.
	sendWorkers = 4
	// A subscription is dropped after maxFailures consecutive failed sends with no success for noSuccessFor,
	// or, never accepted one, once older than neverSucceededFor.
	maxFailures       = 5
	noSuccessFor      = 24 * time.Hour
	neverSucceededFor = 7 * 24 * time.Hour
	// MaxAlertsPerSweep: more new alerts than this for one User in one sweep become one summary push.
	MaxAlertsPerSweep = 5
	// TestEvery is the rate limit of test notifications per User.
	TestEvery = 30 * time.Second
	// keepSent is how long a sent alert is remembered (longer than any alert stays fresh or in its month).
	keepSent = 400 * 24 * time.Hour
	// dueLookback reaches the Due items whose grace period (at most ledger.MaxGraceDays) ended FreshDays ago.
	dueLookback = ledger.MaxGraceDays + FreshDays
)

// Errors for expected conditions.
var (
	ErrInvalid  = errors.New("invalid input")
	ErrTooMany  = errors.New("too many subscriptions")
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("endpoint belongs to another user with other keys")
	// ErrRateLimited: a test notification was sent less than TestEvery ago.
	ErrRateLimited = errors.New("rate limited")
	// ErrGone is what a Sender returns when the push service says the subscription no longer exists (404/410).
	ErrGone = errors.New("subscription gone")
)

// Message is one push to one browser.
type Message struct {
	Endpoint, P256dh, Auth string
	Payload                []byte
}

// Sender delivers a Message (encrypted, VAPID-signed). ErrGone means drop the subscription.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// Options configure the Service.
type Options struct {
	Now func() time.Time
	// VAPID is the configured key pair; zero means read (or generate once) the one stored in the database.
	VAPID store.VAPIDKeys
	// NewSender builds the Sender once the keys are known.
	NewSender func(store.VAPIDKeys) Sender
	// Hosts allowlists push service hosts (DefaultPushHosts when nil).
	Hosts Hosts
	// Box seals the secrets of ntfy and Telegram channels (ADR 0009); nil turns those channels off.
	Box *secretbox.Box
	// Channels delivers to ntfy, Telegram and the Push relay (HTTPChannels over Outbound's client when nil).
	Channels Channels
	// Outbound is the SSRF policy of User-supplied channel URLs.
	Outbound Outbound
	// Relay says the Admin configured a Push relay (devices can register).
	Relay bool
}

// Service manages subscriptions, preferences and the alert engine.
type Service struct {
	st       *store.Store
	ledger   *ledger.Service
	now      func() time.Time
	keys     store.VAPIDKeys
	sender   Sender
	hosts    Hosts
	box      *secretbox.Box
	out      Channels
	outbound Outbound
	relay    bool

	mu       sync.Mutex
	lastTest map[string]time.Time
	events   map[string][]time.Time
}

// New resolves the VAPID keys and builds the Service.
func New(ctx context.Context, st *store.Store, l *ledger.Service, o Options) (*Service, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Hosts == nil {
		o.Hosts = DefaultPushHosts
	}
	s := &Service{st: st, ledger: l, now: o.Now, keys: o.VAPID, hosts: o.Hosts, lastTest: map[string]time.Time{},
		box: o.Box, out: o.Channels, outbound: o.Outbound, relay: o.Relay}
	if s.out == nil {
		s.out = &HTTPChannels{Client: o.Outbound.Client(), RelayClient: o.Outbound.Client()}
	}
	if s.keys == (store.VAPIDKeys{}) {
		k, err := st.VAPIDKeys(ctx, o.Now().Unix(), GenerateVAPIDKeys)
		if err != nil {
			return nil, fmt.Errorf("vapid keys: %w", err)
		}
		s.keys = k
	}
	if err := ValidateVAPIDKeys(s.keys); err != nil {
		return nil, err
	}
	s.sender = o.NewSender(s.keys)
	return s, nil
}

// PublicKey is the VAPID public key (base64url) browsers subscribe with.
func (s *Service) PublicKey() string { return s.keys.Public }

// Subscription is what a browser's PushSubscription gives, plus the language its alerts are shown in.
type Subscription struct {
	Endpoint, P256dh, Auth, Locale string
}

var localeRE = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})?$`)

func decodeKey(s string, n int) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	return err == nil && len(b) == n
}

// checkEndpoint accepts an https URL on an allowlisted, named host: the server POSTs to it, so IP literals and
// localhost are refused whatever the allowlist (the transport also refuses non-public addresses).
func (s *Service) checkEndpoint(raw string) error {
	if len(raw) > MaxEndpointLen {
		return fmt.Errorf("%w: endpoint too long", ErrInvalid)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
		return fmt.Errorf("%w: endpoint must be an https URL", ErrInvalid)
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if net.ParseIP(h) != nil || h == "localhost" || strings.HasSuffix(h, ".localhost") || !strings.Contains(h, ".") {
		return fmt.Errorf("%w: endpoint host", ErrInvalid)
	}
	if !s.hosts.Allows(h) {
		return fmt.Errorf("%w: endpoint host is not a known push service", ErrInvalid)
	}
	return nil
}

func endpointHash(e string) string {
	h := sha256.Sum256([]byte(e))
	return hex.EncodeToString(h[:])
}

// Subscribe stores a browser subscription for the User's current session (sessionID). With refreshOnly the
// endpoint must already be the User's (ErrNotFound); otherwise an endpoint of another User moves only when its
// keys match (ErrConflict).
func (s *Service) Subscribe(ctx context.Context, userID, sessionID string, in Subscription, refreshOnly bool) error {
	if err := s.checkEndpoint(in.Endpoint); err != nil {
		return err
	}
	if !validP256dh(in.P256dh) || !decodeKey(in.Auth, 16) {
		return fmt.Errorf("%w: keys", ErrInvalid)
	}
	// no locale keeps the stored one (the service worker does not know the User's chosen language)
	if in.Locale != "" && !localeRE.MatchString(in.Locale) {
		return fmt.Errorf("%w: locale", ErrInvalid)
	}
	now := s.now().Unix()
	err := s.st.PutPushSubscription(ctx, store.PushSubscription{ID: uuid.Must(uuid.NewV7()).String(), UserID: userID,
		Endpoint: in.Endpoint, EndpointHash: endpointHash(in.Endpoint), P256dh: in.P256dh, Auth: in.Auth,
		Locale: in.Locale, SessionID: sessionID, CreatedAt: now, UpdatedAt: now}, MaxSubscriptions, refreshOnly)
	switch {
	case errors.Is(err, store.ErrTooMany):
		return ErrTooMany
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, store.ErrConflict):
		return ErrConflict
	}
	return err
}

// validP256dh accepts an uncompressed P-256 public key.
func validP256dh(s string) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	if err != nil {
		return false
	}
	_, err = ecdh.P256().NewPublicKey(b)
	return err == nil
}

// EndSession removes the subscriptions and relay devices a session enabled: called on explicit logout, before the session goes.
func (s *Service) EndSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	if err := s.st.DeleteSessionPushDevices(ctx, sessionID); err != nil {
		return err
	}
	return s.st.DeleteSessionPushSubscriptions(ctx, sessionID)
}

// Unsubscribe removes a User's subscription by endpoint (nothing happens for an unknown one).
func (s *Service) Unsubscribe(ctx context.Context, userID, endpoint string) error {
	return s.st.DeletePushSubscription(ctx, userID, endpointHash(endpoint))
}

// memberOf is the set of the User's Households.
func (s *Service) memberOf(ctx context.Context, userID string) (map[string]bool, error) {
	hs, err := s.ledger.Households(ctx, userID)
	mine := map[string]bool{}
	for _, h := range hs {
		mine[h.ID] = true
	}
	return mine, err
}

// Prefs reads a User's preferences; only Households they are still a Member of are listed as muted.
func (s *Service) Prefs(ctx context.Context, userID string) (store.NotificationPrefs, error) {
	p, err := s.st.NotificationPrefs(ctx, userID)
	if err != nil {
		return p, err
	}
	mine, err := s.memberOf(ctx, userID)
	if err != nil {
		return p, err
	}
	muted := []string{}
	for _, h := range p.MutedHouseholds {
		if mine[h] {
			muted = append(muted, h)
		}
	}
	p.MutedHouseholds = muted
	return p, nil
}

// PutPrefs replaces a User's preferences. Muted ids that are not the User's Households are dropped (an
// unknown id reveals nothing).
func (s *Service) PutPrefs(ctx context.Context, userID string, p store.NotificationPrefs) (store.NotificationPrefs, error) {
	mine, err := s.memberOf(ctx, userID)
	if err != nil {
		return p, err
	}
	seen := map[string]bool{}
	muted := []string{}
	for _, h := range p.MutedHouseholds {
		if mine[h] && !seen[h] {
			seen[h] = true
			muted = append(muted, h)
		}
	}
	p.MutedHouseholds = muted
	if err := s.st.PutNotificationPrefs(ctx, userID, p, s.now().Unix()); err != nil {
		return p, err
	}
	return s.Prefs(ctx, userID)
}

// payload is the JSON a browser receives: no amount, only names the User already sees. The service worker
// localises it from kind and params.
type payload struct {
	Kind   Kind              `json:"kind"`
	Tag    string            `json:"tag"`
	Params map[string]string `json:"params"`
	URL    string            `json:"url"`
	Lang   string            `json:"lang"`
}

// deliver sends a to every subscription of subs, a few at a time, each send bounded by SendTimeout. A gone
// subscription, or one on a host no longer allowed, is deleted; others record success or failure. It returns
// how many sends succeeded.
func (s *Service) deliver(ctx context.Context, subs []store.PushSubscription, a Alert) int {
	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		n   int
		sem = make(chan struct{}, sendWorkers)
	)
	for _, sub := range subs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			if s.sendOne(ctx, sub, a) {
				mu.Lock()
				n++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return n
}

func (s *Service) sendOne(ctx context.Context, sub store.PushSubscription, a Alert) bool {
	params := a.Params
	if params == nil {
		params = map[string]string{}
	}
	body, err := json.Marshal(payload{Kind: a.Kind, Tag: a.Key, Params: params, URL: a.URL, Lang: sub.Locale})
	if err != nil {
		return false
	}
	if s.checkEndpoint(sub.Endpoint) != nil {
		err = ErrGone // the allowlist changed since it subscribed
	} else {
		sctx, cancel := context.WithTimeout(ctx, SendTimeout)
		err = s.sender.Send(sctx, Message{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth, Payload: body})
		cancel()
	}
	// bookkeeping must not be cut short by an expired sweep budget
	bg := context.WithoutCancel(ctx)
	switch {
	case err == nil:
		if err := s.st.PushSent(bg, sub.ID, true, s.now().Unix()); err != nil {
			slog.ErrorContext(ctx, "record push success", "err", err)
		}
		return true
	case errors.Is(err, ErrGone):
		if err := s.st.DeletePushSubscription(bg, "", sub.EndpointHash); err != nil {
			slog.ErrorContext(ctx, "drop gone push subscription", "err", err)
		}
	case ctx.Err() != nil:
		// the sweep ran out of time or the server is stopping: not the endpoint's fault
	default:
		// the endpoint carries a capability token: never logged
		slog.WarnContext(ctx, "push send failed", "subscription", sub.ID, "err", err)
		if err := s.st.PushSent(bg, sub.ID, false, s.now().Unix()); err != nil {
			slog.ErrorContext(ctx, "record push failure", "err", err)
		}
	}
	return false
}

// SendTest sends a test notification to every browser of the User (at most once per TestEvery); it returns
// how many accepted it.
func (s *Service) SendTest(ctx context.Context, userID string) (int, error) {
	if !s.rateLimit(userID) {
		return 0, ErrRateLimited
	}
	subs, err := s.st.PushSubscriptions(ctx, userID)
	if err != nil {
		return 0, err
	}
	return s.deliver(ctx, subs, Alert{Key: "test|" + uuid.NewString(), Kind: KindTest, URL: "/"}), nil
}

// Sweep computes and sends the new alerts of every subscribed User, then forgets old sent alerts.
func (s *Service) Sweep(ctx context.Context) error {
	now := s.now()
	if err := s.st.DropFailingPushSubscriptions(ctx, maxFailures, now.Add(-noSuccessFor).Unix(),
		now.Add(-neverSucceededFor).Unix()); err != nil {
		return err
	}
	if s.relay {
		if err := s.st.DropFailingPushDevices(ctx, maxDeviceFailures, now.Add(-deviceGrace).Unix(),
			now.Add(-deviceGrace).Unix()); err != nil {
			return err
		}
	}
	subs, err := s.st.PushSubscriptions(ctx, "")
	if err != nil {
		return err
	}
	chans, err := s.st.NotificationChannels(ctx, "")
	if err != nil {
		return err
	}
	var devs []store.PushDevice
	if s.relay {
		if devs, err = s.st.PushDevices(ctx, ""); err != nil {
			return err
		}
	}
	byUser := map[string]*targets{}
	var users []string
	of := func(u string) *targets {
		if byUser[u] == nil {
			byUser[u] = &targets{}
			users = append(users, u)
		}
		return byUser[u]
	}
	for _, sub := range subs {
		of(sub.UserID).subs = append(of(sub.UserID).subs, sub)
	}
	for _, c := range chans {
		if c.Enabled && s.box != nil {
			of(c.UserID).chans = append(of(c.UserID).chans, c)
		}
	}
	for _, d := range devs {
		of(d.UserID).devs = append(of(d.UserID).devs, d)
	}
	disabled, err := s.st.DisabledUsers(ctx)
	if err != nil {
		return err
	}
	sort.Strings(users)
	for _, u := range users {
		if disabled[u] {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		uctx, cancel := context.WithTimeout(ctx, userBudget)
		err := s.sweepUser(uctx, u, *byUser[u])
		cancel()
		if err != nil {
			slog.ErrorContext(ctx, "alert sweep", "user", u, "err", err)
		}
	}
	return s.st.PurgeSentAlerts(ctx, s.now().Add(-keepSent).Unix())
}

// targets are where one User's alerts go: browsers, enabled channels, and relay devices.
type targets struct {
	subs  []store.PushSubscription
	chans []store.NotificationChannel
	devs  []store.PushDevice
}

func (s *Service) sweepUser(ctx context.Context, userID string, tg targets) error {
	subs := tg.subs
	p, err := s.st.NotificationPrefs(ctx, userID)
	if err != nil {
		return err
	}
	prefs := Prefs{DueItems: p.DueItems, CapOver: p.CapOver, Coherence: p.Coherence, Connections: p.Connections, CapNear: p.CapNear, Muted: map[string]bool{}}
	for _, h := range p.MutedHouseholds {
		prefs.Muted[h] = true
	}
	sent, err := s.st.SentAlertKeys(ctx, userID)
	if err != nil {
		return err
	}
	// Alerts carry names in the recipient's language (seeded categories), so each distinct locale of the User's
	// targets gets its own snapshot; keys do not depend on it, so the first locale decides what is new.
	var locales []string
	seen := map[string]bool{}
	note := func(l string) {
		if !seen[l] {
			seen[l] = true
			locales = append(locales, l)
		}
	}
	for _, x := range subs {
		note(x.Locale)
	}
	for _, x := range tg.chans {
		note(x.Locale)
	}
	for _, x := range tg.devs {
		note(x.Locale)
	}
	byLocale := map[string][]Alert{}
	for _, l := range locales {
		snap, err := s.snapshot(ctx, userID, prefs, l)
		if err != nil {
			return err
		}
		byLocale[l] = Compute(snap, prefs, sent)
	}
	fresh := map[string]bool{}
	for _, a := range byLocale[locales[0]] {
		// recorded before sending: an alert is sent at most once, even if a send fails
		first, err := s.st.MarkAlertSent(ctx, userID, a.Key, s.now().Unix())
		if err != nil {
			return err
		}
		if first {
			fresh[a.Key] = true
		}
	}
	for _, l := range locales {
		var mine []Alert
		for _, a := range byLocale[l] {
			if fresh[a.Key] {
				mine = append(mine, a)
			}
		}
		var lsubs []store.PushSubscription
		var lchans []store.NotificationChannel
		var ldevs []store.PushDevice
		for _, x := range subs {
			if x.Locale == l {
				lsubs = append(lsubs, x)
			}
		}
		for _, x := range tg.chans {
			if x.Locale == l {
				lchans = append(lchans, x)
			}
		}
		for _, x := range tg.devs {
			if x.Locale == l {
				ldevs = append(ldevs, x)
			}
		}
		for _, a := range Collapse(mine, s.now()) {
			// every target on its own: one failing never blocks the others
			var wg sync.WaitGroup
			wg.Go(func() { s.deliver(ctx, lsubs, a) })
			wg.Go(func() { s.deliverExtra(ctx, lchans, ldevs, a) })
			wg.Wait()
		}
	}
	return nil
}

func householdIDs(hs []ledger.Household) []string {
	ids := make([]string, len(hs))
	for i, h := range hs {
		ids[i] = h.ID
	}
	return ids
}

// snapshot reads what the User sees, through the ledger (its visibility rules), skipping what prefs turn off.
func (s *Service) snapshot(ctx context.Context, userID string, prefs Prefs, locale string) (Snapshot, error) {
	hs, err := s.ledger.Households(ctx, userID)
	if err != nil {
		return Snapshot{}, err
	}
	archived := map[string]bool{}
	hs = slices.DeleteFunc(hs, func(h ledger.Household) bool {
		archived[h.ID] = h.Archived
		return h.Archived
	})
	// the day, and the month, of each tree follow its time zone (ADR 0020)
	days := map[string]string{}
	// nothing is computed for a tree where it is night: alerts derive from the state, the morning's sweep finds them
	quiet := map[string]bool{}
	var snap Snapshot
	for _, h := range append([]string{""}, householdIDs(hs)...) {
		local, err := s.ledger.LocalTime(ctx, userID, h)
		if err != nil {
			return snap, err
		}
		days[h], quiet[h] = local.Format(time.DateOnly), local.Hour() < FirstAlertHour || local.Hour() >= LastAlertHour
		snap.Today = max(snap.Today, days[h])
	}
	if prefs.DueItems {
		today, _ := schedule.ParseDate(snap.Today)
		items, err := s.ledger.DueItems(ctx, userID, ledger.DueFilter{
			From: ledger.Date(today.AddDays(-dueLookback).String()), To: ledger.Date(snap.Today)})
		if err != nil {
			return snap, err
		}
		for _, d := range items {
			if archived[d.SharedWith] || quiet[d.SharedWith] || string(d.Date) > days[d.SharedWith] {
				continue // night there, or not yet that day
			}
			snap.Due = append(snap.Due, DueItem{ChargeID: d.ChargeID, ChargeName: d.ChargeName, Household: d.SharedWith,
				Date: string(d.Date), GraceEnd: string(d.GraceEnd), State: string(d.State)})
		}
	}
	if prefs.Connections && !quiet[""] {
		rows, err := s.st.BankConnectionsOf(ctx, userID)
		if err != nil {
			return snap, err
		}
		for _, r := range rows {
			if cause := connections.AttentionOf(r, s.now()); cause != "" {
				var waiting []string
				if cause == connections.AttentionMap {
					for _, a := range r.Accounts {
						if a.AccountID == "" && !a.Ignored {
							waiting = append(waiting, a.ExternalID)
						}
					}
					sort.Strings(waiting)
				}
				snap.Banks = append(snap.Banks, Bank{ConnectionID: r.ID, Institution: r.InstitutionName, Cause: string(cause),
					Since: time.Unix(r.LastSyncAt, 0).UTC().Format(time.DateOnly), Waiting: waiting})
			}
		}
	}
	if !prefs.CapOver && !prefs.Coherence && !prefs.CapNear {
		return snap, nil
	}
	trees := []string{""}
	for _, h := range hs {
		if !prefs.Muted[h.ID] {
			trees = append(trees, h.ID)
		}
	}
	for _, h := range trees {
		if quiet[h] {
			continue
		}
		t, err := s.tree(ctx, userID, h, days[h], locale)
		if err != nil {
			return snap, err
		}
		snap.Trees = append(snap.Trees, t)
	}
	return snap, nil
}

func (s *Service) tree(ctx context.Context, userID, household, day, locale string) (Tree, error) {
	month := day[:len("2006-01")]
	t := Tree{Household: household, Month: month}
	if d, ok := schedule.ParseDate(day); ok {
		t.DaysLeft = time.Date(d.Year, d.Month+1, 0, 0, 0, 0, 0, time.UTC).Day() - d.Day
	}
	rep, err := s.ledger.CapStatus(ctx, userID, household, ledger.Month(month))
	if err != nil || len(rep.Caps) == 0 {
		return t, err
	}
	cats, err := s.ledger.Categories(ctx, userID, household)
	if err != nil {
		return t, err
	}
	names := map[string]string{}
	var walk func([]ledger.Category)
	walk = func(cs []ledger.Category) {
		for _, c := range cs {
			names[c.ID] = c.Name
			if c.SeedKey != "" && !c.NameCustom { // a seeded name follows the recipient's language
				if n := ledger.SeedName(c.SeedKey, locale); n != "" {
					names[c.ID] = n
				}
			}
			walk(c.Children)
		}
	}
	walk(cats)
	for _, st := range rep.Statuses {
		if st.Over {
			t.Over = append(t.Over, CapOver{CategoryID: st.Category, CategoryName: names[st.Category]})
		}
	}
	for _, id := range rep.Near {
		if t.DaysLeft >= 2 {
			t.Near = append(t.Near, CapOver{CategoryID: id, CategoryName: names[id]})
		}
	}
	for _, a := range rep.Alerts {
		t.Coherence = append(t.Coherence, Coherence{CategoryID: a.Category, CategoryName: names[a.Category],
			Signature: fmt.Sprintf("%d:%d", a.Cap.Minor(), a.ChildrenCaps.Minor())})
	}
	return t, nil
}
