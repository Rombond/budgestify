package notify

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// Channel kinds (ADR 0009).
const (
	ChannelNtfy     = "ntfy"
	ChannelTelegram = "telegram"
)

// Limits and defaults of channels and devices.
const (
	MaxChannels = 10
	MaxDevices  = 20
	// A device is dropped after maxDeviceFailures consecutive device-specific failures with no success for
	// deviceGrace (or, never accepted one, once older than deviceGrace); a success resets the count.
	maxDeviceFailures = 5
	deviceGrace       = 7 * 24 * time.Hour
	// Per-User limits over limitWindow: tests sent through channels and devices, and channel creates/updates.
	TestsPerWindow   = 10
	ChangesPerWindow = 20
	limitWindow      = 10 * time.Minute
	// DefaultNtfyServer is used when a ntfy channel gives no server.
	DefaultNtfyServer = "https://ntfy.sh"
)

// Errors of channels and devices.
var (
	// ErrUnavailable: the server cannot do it (no sealing box, or no Push relay configured).
	ErrUnavailable = errors.New("unavailable")
)

var (
	topicRE    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	chatRE     = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{4,31})$`)
	botTokenRE = regexp.MustCompile(`^[0-9]{3,20}:[A-Za-z0-9_-]{20,100}$`)
	// the Push relay's own token formats
	iosTokenRE     = regexp.MustCompile(`^[0-9a-fA-F]{64,200}$`)
	androidTokenRE = regexp.MustCompile(`^[A-Za-z0-9:_-]{20,1000}$`)
)

// Channel is a User's ntfy or Telegram channel. The secret is never part of it.
type Channel struct {
	ID, Kind, Name    string
	Enabled           bool
	ServerURL, Target string
	HasSecret         bool
	Locale            string
	LastSuccessAt     time.Time // zero: never
	LastError         string    // "" when the last send worked
	CreatedAt         time.Time
}

// ChannelInput creates or replaces a channel. Target is the ntfy topic or the Telegram chat id. Secret is the
// ntfy access token or the Telegram bot token: nil keeps the stored one, "" clears it (ntfy only).
type ChannelInput struct {
	Kind, Name        string
	Enabled           bool
	ServerURL, Target string
	Secret            *string
	Locale            string
}

// Device is a native app device registered for the Push relay. Its token is never shown back.
type Device struct {
	ID, Platform string
	CreatedAt    time.Time
}

func channelOf(r store.NotificationChannel) Channel {
	c := Channel{ID: r.ID, Kind: r.Kind, Name: r.Name, Enabled: r.Enabled, ServerURL: r.ServerURL, Target: r.Target,
		HasSecret: r.Secret != "", Locale: r.Locale, LastError: r.LastError, CreatedAt: time.Unix(r.CreatedAt, 0).UTC()}
	if r.LastSuccessAt > 0 {
		c.LastSuccessAt = time.Unix(r.LastSuccessAt, 0).UTC()
	}
	return c
}

// Channels lists the User's channels.
func (s *Service) Channels(ctx context.Context, userID string) ([]Channel, error) {
	rows, err := s.st.NotificationChannels(ctx, userID)
	out := make([]Channel, 0, len(rows))
	for _, r := range rows {
		out = append(out, channelOf(r))
	}
	return out, err
}

// validate normalises in for kind and reports ErrInvalid; secretGiven/secretValue describe the token to store.
func (s *Service) validate(in ChannelInput) (ChannelInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Target = strings.TrimSpace(in.Target)
	in.ServerURL = strings.TrimRight(strings.TrimSpace(in.ServerURL), "/")
	if len(in.Name) > 191 {
		return in, fmt.Errorf("%w: name too long", ErrInvalid)
	}
	if in.Locale != "" && !localeRE.MatchString(in.Locale) {
		return in, fmt.Errorf("%w: locale", ErrInvalid)
	}
	in.Locale = cmp.Or(in.Locale, "en")
	switch in.Kind {
	case ChannelNtfy:
		in.ServerURL = cmp.Or(in.ServerURL, DefaultNtfyServer)
		if err := s.outbound.CheckURL(in.ServerURL); err != nil {
			return in, err
		}
		if !topicRE.MatchString(in.Target) {
			return in, fmt.Errorf("%w: topic", ErrInvalid)
		}
		if in.Secret != nil && len(*in.Secret) > 512 {
			return in, fmt.Errorf("%w: token", ErrInvalid)
		}
		in.Name = cmp.Or(in.Name, in.Target)
	case ChannelTelegram:
		in.ServerURL = ""
		if !chatRE.MatchString(in.Target) {
			return in, fmt.Errorf("%w: chat id", ErrInvalid)
		}
		if in.Secret != nil && !botTokenRE.MatchString(*in.Secret) {
			return in, fmt.Errorf("%w: bot token", ErrInvalid)
		}
		in.Name = cmp.Or(in.Name, "Telegram")
	default:
		return in, fmt.Errorf("%w: kind", ErrInvalid)
	}
	return in, nil
}

// CreateChannel adds a channel (at most MaxChannels per User: ErrTooMany). sessionID is the session asking: when it is ended
// from another one, the channel is turned off.
func (s *Service) CreateChannel(ctx context.Context, userID, sessionID string, in ChannelInput) (Channel, error) {
	if s.box == nil {
		return Channel{}, ErrUnavailable
	}
	if !s.allow("change:"+userID, ChangesPerWindow, limitWindow) {
		return Channel{}, ErrRateLimited
	}
	in, err := s.validate(in)
	if err != nil {
		return Channel{}, err
	}
	if in.Kind == ChannelTelegram && (in.Secret == nil || *in.Secret == "") {
		return Channel{}, fmt.Errorf("%w: bot token", ErrInvalid)
	}
	id := uuid.Must(uuid.NewV7()).String()
	sealed := ""
	if in.Secret != nil && *in.Secret != "" {
		sealed = s.box.Seal(*in.Secret, id)
	}
	now := s.now().Unix()
	r := store.NotificationChannel{ID: id, UserID: userID, Kind: in.Kind, Name: in.Name, Enabled: in.Enabled,
		ServerURL: in.ServerURL, Target: in.Target, Secret: sealed, Locale: in.Locale, CreatedAt: now, UpdatedAt: now, SessionID: sessionID}
	if err := s.st.InsertNotificationChannel(ctx, r, MaxChannels); err != nil {
		if errors.Is(err, store.ErrTooMany) {
			return Channel{}, ErrTooMany
		}
		return Channel{}, err
	}
	return channelOf(r), nil
}

// UpdateChannel replaces a channel's settings (its kind cannot change); it is then sessionID's, as if it had added it. ErrNotFound for another User's.
func (s *Service) UpdateChannel(ctx context.Context, userID, sessionID, id string, in ChannelInput) (Channel, error) {
	if s.box == nil {
		return Channel{}, ErrUnavailable
	}
	if !s.allow("change:"+userID, ChangesPerWindow, limitWindow) {
		return Channel{}, ErrRateLimited
	}
	cur, err := s.st.NotificationChannel(ctx, userID, id)
	if errors.Is(err, store.ErrNotFound) {
		return Channel{}, ErrNotFound
	}
	if err != nil {
		return Channel{}, err
	}
	if in.Kind != cur.Kind {
		return Channel{}, fmt.Errorf("%w: kind cannot change", ErrInvalid)
	}
	in, err = s.validate(in)
	if err != nil {
		return Channel{}, err
	}
	// a stored token must not follow the channel to another server (it would leak to it)
	if in.ServerURL != cur.ServerURL && cur.Secret != "" && in.Secret == nil {
		return Channel{}, fmt.Errorf("%w: enter the token again for another server", ErrInvalid)
	}
	sealed := cur.Secret
	if in.Secret != nil {
		sealed = ""
		if *in.Secret != "" {
			sealed = s.box.Seal(*in.Secret, id)
		}
	}
	if in.Kind == ChannelTelegram && sealed == "" {
		return Channel{}, fmt.Errorf("%w: bot token", ErrInvalid)
	}
	cur.Name, cur.Enabled, cur.ServerURL, cur.Target, cur.Secret, cur.Locale = in.Name, in.Enabled, in.ServerURL,
		in.Target, sealed, in.Locale
	cur.UpdatedAt, cur.SessionID = s.now().Unix(), sessionID
	if err := s.st.UpdateNotificationChannel(ctx, cur); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Channel{}, ErrNotFound
		}
		return Channel{}, err
	}
	return channelOf(cur), nil
}

// DeleteChannel removes a channel (ErrNotFound for another User's).
func (s *Service) DeleteChannel(ctx context.Context, userID, id string) error {
	if err := s.st.DeleteNotificationChannel(ctx, userID, id); errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	} else {
		return err
	}
}

// rateLimit allows one test per key every TestEvery.
func (s *Service) rateLimit(key string) bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, ok := s.lastTest[key]; ok && now.Sub(last) < TestEvery {
		return false
	}
	s.lastTest[key] = now
	for k, t := range s.lastTest {
		if now.Sub(t) >= TestEvery {
			delete(s.lastTest, k)
		}
	}
	return true
}

// allow counts one event of key and reports whether fewer than max happened in the last window.
func (s *Service) allow(key string, max int, window time.Duration) bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.events == nil {
		s.events = map[string][]time.Time{}
	}
	kept := s.events[key][:0]
	for _, t := range s.events[key] {
		if now.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= max {
		s.events[key] = kept
		return false
	}
	s.events[key] = append(kept, now)
	return true
}

// TestChannel sends a test notification through one channel, even when it is turned off. A failure is a
// *DeliveryError (short, secret-free reason); at most once per TestEvery per channel (ErrRateLimited).
func (s *Service) TestChannel(ctx context.Context, userID, id string) error {
	c, err := s.st.NotificationChannel(ctx, userID, id)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !s.rateLimit("ch:"+id) || !s.allow("test:"+userID, TestsPerWindow, limitWindow) {
		return ErrRateLimited
	}
	a := Alert{Key: "test|" + uuid.NewString(), Kind: KindTest, URL: "/"}
	err = s.sendChannel(ctx, c, a)
	if err != nil {
		var de *DeliveryError
		if !errors.As(err, &de) {
			err = &DeliveryError{reason(err)}
		}
	}
	return err
}

func noticeID(a Alert) string {
	h := sha256.Sum256([]byte(a.Key))
	return hex.EncodeToString(h[:16])
}

func notice(a Alert, locale string) Notice {
	title, body := Text(a.Kind, a.Params, locale)
	return Notice{Event: a.Kind, ID: noticeID(a), Lang: locale, Title: title, Body: body}
}

// sendChannel delivers a to one channel and records the outcome. A panic of the adapter is a failure, not a crash.
func (s *Service) sendChannel(ctx context.Context, c store.NotificationChannel, a Alert) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &DeliveryError{"panic"}
		}
		s.recordChannel(ctx, c, err)
	}()
	plain := ""
	if c.Secret != "" {
		p, stale, oerr := s.box.Open(c.Secret, c.ID)
		if oerr != nil {
			return &DeliveryError{"secret unreadable"}
		}
		plain = p
		if stale {
			if err := s.st.SetNotificationChannelSecret(context.WithoutCancel(ctx), c.ID, s.box.Seal(p, c.ID)); err != nil {
				slog.ErrorContext(ctx, "reseal channel secret", "channel", c.ID, "err", err)
			}
		}
	}
	sctx, cancel := context.WithTimeout(ctx, SendTimeout)
	defer cancel()
	n := notice(a, c.Locale)
	switch c.Kind {
	case ChannelNtfy:
		// the policy is checked again: the Admin's allowlist may have changed since it was saved
		if s.outbound.CheckURL(c.ServerURL) != nil {
			return &DeliveryError{"url not allowed"}
		}
		return s.out.Ntfy(sctx, NtfyTarget{Server: c.ServerURL, Topic: c.Target, Token: plain}, n)
	case ChannelTelegram:
		return s.out.Telegram(sctx, TelegramTarget{BotToken: plain, ChatID: c.Target}, n)
	}
	return &DeliveryError{"unknown kind"}
}

func (s *Service) recordChannel(ctx context.Context, c store.NotificationChannel, err error) {
	if err != nil && ctx.Err() != nil {
		return // the sweep ran out of time or the server is stopping: not the channel's fault
	}
	code := ""
	if err != nil {
		code = reason(err)
		// a channel's URL and secrets are never logged
		slog.WarnContext(ctx, "notification channel send failed", "channel", c.ID, "kind", c.Kind, "reason", code)
	}
	if e := s.st.NotificationChannelSent(context.WithoutCancel(ctx), c.ID, code, s.now().Unix()); e != nil {
		slog.ErrorContext(ctx, "record channel send", "err", e)
	}
}

// RelayAvailable reports whether the Admin configured a Push relay.
func (s *Service) RelayAvailable() bool { return s.relay }

// RegisterDevice stores (or refreshes) a native app device token for the Push relay, for the User's current
// session (sessionID): logging out of it deletes the device. A token of another User moves to this one.
func (s *Service) RegisterDevice(ctx context.Context, userID, sessionID, platform, token, locale string, sandbox bool) (Device, error) {
	if !s.relay {
		return Device{}, ErrUnavailable
	}
	if platform != "ios" && platform != "android" {
		return Device{}, fmt.Errorf("%w: platform", ErrInvalid)
	}
	if (platform == "ios" && !iosTokenRE.MatchString(token)) || (platform == "android" && !androidTokenRE.MatchString(token)) {
		return Device{}, fmt.Errorf("%w: token", ErrInvalid)
	}
	if locale != "" && !localeRE.MatchString(locale) {
		return Device{}, fmt.Errorf("%w: locale", ErrInvalid)
	}
	h := sha256.Sum256([]byte(token))
	now := s.now().Unix()
	d := store.PushDevice{ID: uuid.Must(uuid.NewV7()).String(), UserID: userID, Platform: platform, Token: token,
		TokenHash: hex.EncodeToString(h[:]), Locale: cmp.Or(locale, "en"), SessionID: sessionID, CreatedAt: now, UpdatedAt: now,
		Sandbox: sandbox && platform == "ios"}
	if err := s.st.PutPushDevice(ctx, d, MaxDevices); err != nil {
		if errors.Is(err, store.ErrTooMany) {
			return Device{}, ErrTooMany
		}
		return Device{}, err
	}
	devs, err := s.st.PushDevices(ctx, userID)
	for _, x := range devs {
		if x.TokenHash == d.TokenHash {
			return Device{ID: x.ID, Platform: x.Platform, CreatedAt: time.Unix(x.CreatedAt, 0).UTC()}, nil
		}
	}
	return Device{}, cmp.Or(err, errors.New("device not stored"))
}

// Devices lists the User's devices.
func (s *Service) Devices(ctx context.Context, userID string) ([]Device, error) {
	rows, err := s.st.PushDevices(ctx, userID)
	out := make([]Device, 0, len(rows))
	for _, r := range rows {
		out = append(out, Device{ID: r.ID, Platform: r.Platform, CreatedAt: time.Unix(r.CreatedAt, 0).UTC()})
	}
	return out, err
}

// RemoveDevice forgets one of the User's devices (nothing happens for an unknown one).
func (s *Service) RemoveDevice(ctx context.Context, userID, id string) error {
	rows, err := s.st.PushDevices(ctx, userID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.ID == id {
			return s.st.DeletePushDevice(ctx, userID, r.TokenHash)
		}
	}
	return nil
}

// TestDevices sends a test notification to every device of the User through the Push relay and returns how
// many accepted it (at most once per TestEvery per User).
func (s *Service) TestDevices(ctx context.Context, userID string) (int, error) {
	if !s.relay {
		return 0, ErrUnavailable
	}
	if !s.rateLimit("dev:"+userID) || !s.allow("test:"+userID, TestsPerWindow, limitWindow) {
		return 0, ErrRateLimited
	}
	devs, err := s.st.PushDevices(ctx, userID)
	if err != nil {
		return 0, err
	}
	return s.deliverDevices(ctx, devs, Alert{Key: "test|" + uuid.NewString(), Kind: KindTest, URL: "/"}), nil
}

func (s *Service) deliverDevices(ctx context.Context, devs []store.PushDevice, a Alert) int {
	var n int
	var mu sync.Mutex
	s.fanOut(len(devs), func(i int) {
		if s.sendDevice(ctx, devs[i], a) {
			mu.Lock()
			n++
			mu.Unlock()
		}
	})
	return n
}

func (s *Service) sendDevice(ctx context.Context, d store.PushDevice, a Alert) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	sctx, cancel := context.WithTimeout(ctx, SendTimeout)
	defer cancel()
	err := s.out.Relay(sctx, RelayTarget{Platform: d.Platform, Token: d.Token, Sandbox: d.Sandbox}, notice(a, d.Locale))
	bg := context.WithoutCancel(ctx)
	switch {
	case err == nil:
		if e := s.st.PushDeviceSucceeded(bg, d.ID, s.now().Unix()); e != nil {
			slog.ErrorContext(ctx, "record device success", "err", e)
		}
		return true
	case errors.Is(err, ErrGone):
		if e := s.st.DeletePushDevice(bg, "", d.TokenHash); e != nil {
			slog.ErrorContext(ctx, "drop gone push device", "err", e)
		}
	case ctx.Err() == nil:
		slog.WarnContext(ctx, "push relay send failed", "device", d.ID, "reason", reason(err))
		var dv *DeviceError
		if errors.As(err, &dv) { // only a device-specific answer counts; relay-wide trouble never does
			if e := s.st.PushDeviceFailed(bg, d.ID); e != nil {
				slog.ErrorContext(ctx, "record device failure", "err", e)
			}
		}
	}
	return false
}

// fanOut runs fn(0..n-1), sendWorkers at a time, and waits.
func (s *Service) fanOut(n int, fn func(int)) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, sendWorkers)
	for i := range n {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			fn(i)
		}()
	}
	wg.Wait()
}

// deliverExtra sends a to the User's enabled channels and devices; each fails on its own.
func (s *Service) deliverExtra(ctx context.Context, chans []store.NotificationChannel, devs []store.PushDevice, a Alert) {
	var wg sync.WaitGroup
	if len(chans) > 0 {
		wg.Go(func() { s.fanOut(len(chans), func(i int) { _ = s.sendChannel(ctx, chans[i], a) }) })
	}
	if len(devs) > 0 {
		wg.Go(func() { s.deliverDevices(ctx, devs, a) })
	}
	wg.Wait()
}
