package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// Notice is one alert, already localised, for the channels that have no service worker to do it.
type Notice struct {
	Event Kind   // the alert kind
	ID    string // identifies the alert (stable across channels)
	Lang  string
	Title string
	Body  string
}

// NtfyTarget is a ntfy topic; Token is the optional access token (plain here, sealed at rest).
type NtfyTarget struct{ Server, Topic, Token string }

// TelegramTarget is a Telegram chat reached with a bot.
type TelegramTarget struct{ BotToken, ChatID string }

// RelayTarget is a native app device behind the Push relay.
type RelayTarget struct {
	Platform, Token string
	Sandbox         bool // the token belongs to Apple's sandbox push service
}

// Channels delivers a Notice to the outbound channels. Errors never quote a URL or secret (they are logged and
// shown to the User); ErrGone means the target no longer exists.
type Channels interface {
	Ntfy(ctx context.Context, t NtfyTarget, n Notice) error
	Telegram(ctx context.Context, t TelegramTarget, n Notice) error
	Relay(ctx context.Context, t RelayTarget, n Notice) error
}

// DeliveryError is a failed send; Reason is short and holds no secret ("HTTP 401", "network").
type DeliveryError struct{ Reason string }

func (e *DeliveryError) Error() string { return "delivery failed: " + e.Reason }

// DeviceError is a failed relay send that is about the device itself (the relay answered 4xx other than
// 401/403/404/429, e.g. 400 for a bad token). Only these count toward pruning a device: relay-wide trouble
// (credentials, URL, rate limits, 5xx, transport, timeouts) must never delete every device.
type DeviceError struct{ Reason string }

func (e *DeviceError) Error() string { return "delivery failed: " + e.Reason }

// TelegramAPI is Telegram's Bot API base URL.
const TelegramAPI = "https://api.telegram.org"

// HTTPChannels is the net/http implementation of Channels.
type HTTPChannels struct {
	// Client reaches the ntfy server and Telegram (see Outbound.Client); RelayClient the Push relay.
	Client, RelayClient *http.Client
	// RelayURL and RelayKey are the Push relay's base URL and bearer key; empty: no relay.
	RelayURL, RelayKey string
	// RelayTextHidden leaves the title and body out of what the relay gets: it uses its own template of the event.
	RelayTextHidden bool
	// TelegramBase overrides TelegramAPI (tests).
	TelegramBase string
}

func (h *HTTPChannels) postJSON(ctx context.Context, c *http.Client, url, bearer string, body any, out any) (int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return 0, &DeliveryError{"encode"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return 0, &DeliveryError{"request"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Budgestify")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, &DeliveryError{"network"} // the transport's error quotes the URL (and a Telegram token)
	}
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if out != nil {
		_ = json.Unmarshal(data, out) // the relay explains its 4xx in JSON too
	}
	return res.StatusCode, nil
}

func httpFail(code int) error { return &DeliveryError{fmt.Sprintf("HTTP %d", code)} }

// Ntfy publishes to the topic through ntfy's JSON endpoint (UTF-8 safe, unlike headers).
func (h *HTTPChannels) Ntfy(ctx context.Context, t NtfyTarget, n Notice) error {
	code, err := h.postJSON(ctx, h.Client, strings.TrimRight(t.Server, "/")+"/", t.Token,
		map[string]string{"topic": t.Topic, "title": n.Title, "message": n.Body}, nil)
	if err != nil {
		return err
	}
	if code < 200 || code > 299 {
		return httpFail(code)
	}
	return nil
}

// Telegram sends the alert as a text message from the bot.
func (h *HTTPChannels) Telegram(ctx context.Context, t TelegramTarget, n Notice) error {
	base := h.TelegramBase
	if base == "" {
		base = TelegramAPI
	}
	text := n.Title
	if n.Body != "" && n.Body != n.Title {
		text += "\n" + n.Body
	}
	code, err := h.postJSON(ctx, h.Client, base+"/bot"+t.BotToken+"/sendMessage", "",
		map[string]string{"chat_id": t.ChatID, "text": text}, nil)
	if err != nil {
		return err
	}
	if code < 200 || code > 299 {
		return httpFail(code)
	}
	return nil
}

var (
	statusRE = regexp.MustCompile(`^[a-z_]{1,32}$`)
	unsafeRE = regexp.MustCompile(`[^A-Za-z0-9 .,:_/()-]`)
)

// shortText keeps the part of a remote message that is safe to log and show: plain characters, 80 at most.
func shortText(s string) string {
	s = strings.TrimSpace(unsafeRE.ReplaceAllString(s, ""))
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

// Relay posts to the Push relay: POST {base}/v1/push, Bearer key, answer {"status":"sent"}. Only the
// "invalid_token" status means the device is gone: a 404 is a wrong relay URL and must not delete anything.
// The relay's own {"error"} text is kept (sanitised) in the reason. The app behind the key needs templates for
// every Kind (see ADR 0009) and `free_text: true`, or title and body are ignored.
func (h *HTTPChannels) Relay(ctx context.Context, t RelayTarget, n Notice) error {
	if h.RelayURL == "" {
		return &DeliveryError{"relay not configured"}
	}
	var out struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	msg := map[string]any{"platform": t.Platform, "token": t.Token, "event": string(n.Event), "id": n.ID,
		"lang": n.Lang}
	if !h.RelayTextHidden {
		msg["title"], msg["body"] = n.Title, n.Body
	}
	if t.Sandbox {
		msg["sandbox"] = true
	}
	code, err := h.postJSON(ctx, h.RelayClient, strings.TrimRight(h.RelayURL, "/")+"/v1/push", h.RelayKey, msg, &out)
	if err != nil {
		return err
	}
	if out.Status == "invalid_token" {
		return ErrGone
	}
	why := ""
	if m := shortText(out.Error); m != "" {
		why = ": " + m
	}
	switch {
	case code >= 400 && code < 500 && code != 401 && code != 403 && code != 404 && code != 429:
		return &DeviceError{fmt.Sprintf("HTTP %d%s", code, why)}
	case code < 200 || code > 299:
		return &DeliveryError{fmt.Sprintf("HTTP %d%s", code, why)}
	case out.Status != "sent":
		if statusRE.MatchString(out.Status) {
			return &DeliveryError{"relay status " + out.Status + why}
		}
		return &DeliveryError{"relay status" + why}
	}
	return nil
}

// reason is the short, secret-free text kept for a failed send.
func reason(err error) string {
	var de *DeliveryError
	var dv *DeviceError
	switch {
	case errors.As(err, &de):
		return de.Reason
	case errors.As(err, &dv):
		return dv.Reason
	}
	return "error"
}
