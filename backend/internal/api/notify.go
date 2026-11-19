package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/Rombond/budgestify/backend/internal/auth"
	"github.com/Rombond/budgestify/backend/internal/notify"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Web Push: map JSON to internal/notify; every rule lives there.

func notifyError(err error) (int, Error, error) {
	switch {
	case errors.Is(err, notify.ErrInvalid):
		return http.StatusBadRequest, Error{Code: "bad_request", Message: err.Error()}, nil
	case errors.Is(err, notify.ErrTooMany):
		return http.StatusConflict, Error{Code: "too_many_items", Message: "too many subscribed browsers"}, nil
	case errors.Is(err, notify.ErrConflict):
		return http.StatusConflict, Error{Code: "conflict", Message: "this browser is subscribed by another user"}, nil
	case errors.Is(err, notify.ErrRateLimited):
		return http.StatusTooManyRequests, Error{Code: "rate_limited", Message: "wait before sending another test"}, nil
	case errors.Is(err, notify.ErrNotFound):
		return http.StatusNotFound, Error{Code: "not_found", Message: "not found"}, nil
	}
	return ledgerError(err)
}

func prefsJSON(p store.NotificationPrefs) NotificationPreferences {
	return NotificationPreferences{DueItems: p.DueItems, CapOver: p.CapOver, Coherence: p.Coherence,
		MutedHouseholdIds: p.MutedHouseholds}
}

// GetVapidPublicKey returns the key browsers subscribe with.
func (s Server) GetVapidPublicKey(context.Context, GetVapidPublicKeyRequestObject) (GetVapidPublicKeyResponseObject, error) {
	return GetVapidPublicKey200JSONResponse{PublicKey: s.notify.PublicKey()}, nil
}

// SubscribePush stores a browser subscription.
func (s Server) SubscribePush(ctx context.Context, req SubscribePushRequestObject) (SubscribePushResponseObject, error) {
	b := req.Body
	sessionID := auth.SessionID(s.cookieValue(ctx, SessionCookie))
	if err := s.notify.Subscribe(ctx, actor(ctx), sessionID, notify.Subscription{Endpoint: b.Endpoint,
		P256dh: b.Keys.P256dh, Auth: b.Keys.Auth, Locale: str(b.Locale)}, flag(b.RefreshOnly)); err != nil {
		code, body, err := notifyError(err)
		return SubscribePushdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SubscribePush204Response{}, nil
}

// UnsubscribePush removes a browser subscription.
func (s Server) UnsubscribePush(ctx context.Context, req UnsubscribePushRequestObject) (UnsubscribePushResponseObject, error) {
	if err := s.notify.Unsubscribe(ctx, actor(ctx), req.Body.Endpoint); err != nil {
		return nil, err
	}
	return UnsubscribePush204Response{}, nil
}

// GetNotificationPreferences reads the User's preferences.
func (s Server) GetNotificationPreferences(ctx context.Context, _ GetNotificationPreferencesRequestObject) (GetNotificationPreferencesResponseObject, error) {
	p, err := s.notify.Prefs(ctx, actor(ctx))
	if err != nil {
		return nil, err
	}
	return GetNotificationPreferences200JSONResponse(prefsJSON(p)), nil
}

// PutNotificationPreferences replaces the User's preferences.
func (s Server) PutNotificationPreferences(ctx context.Context, req PutNotificationPreferencesRequestObject) (PutNotificationPreferencesResponseObject, error) {
	b := req.Body
	p, err := s.notify.PutPrefs(ctx, actor(ctx), store.NotificationPrefs{DueItems: b.DueItems, CapOver: b.CapOver,
		Coherence: b.Coherence, MutedHouseholds: b.MutedHouseholdIds})
	if err != nil {
		code, body, err := notifyError(err)
		return PutNotificationPreferencesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return PutNotificationPreferences200JSONResponse(prefsJSON(p)), nil
}

// SendTestNotification pushes a test alert to the User's browsers.
func (s Server) SendTestNotification(ctx context.Context, _ SendTestNotificationRequestObject) (SendTestNotificationResponseObject, error) {
	n, err := s.notify.SendTest(ctx, actor(ctx))
	if err != nil {
		code, body, err := notifyError(err)
		return SendTestNotificationdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SendTestNotification200JSONResponse{Sent: n}, nil
}
