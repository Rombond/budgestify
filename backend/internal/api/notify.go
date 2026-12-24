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
	var de *notify.DeliveryError
	switch {
	case errors.Is(err, notify.ErrInvalid):
		return http.StatusBadRequest, Error{Code: "bad_request", Message: err.Error()}, nil
	case errors.Is(err, notify.ErrTooMany):
		return http.StatusConflict, Error{Code: "too_many_items", Message: "too many subscribed browsers, channels or devices"}, nil
	case errors.Is(err, notify.ErrConflict):
		return http.StatusConflict, Error{Code: "conflict", Message: "this browser is subscribed by another user"}, nil
	case errors.Is(err, notify.ErrRateLimited):
		return http.StatusTooManyRequests, Error{Code: "rate_limited", Message: "too many requests, try again later"}, nil
	case errors.Is(err, notify.ErrUnavailable):
		return http.StatusServiceUnavailable, Error{Code: "channels_unavailable", Message: "not available on this server"}, nil
	case errors.As(err, &de):
		return http.StatusBadGateway, Error{Code: "channel_failed", Message: "the channel did not accept it (" + de.Reason + ")"}, nil
	case errors.Is(err, notify.ErrNotFound):
		return http.StatusNotFound, Error{Code: "not_found", Message: "not found"}, nil
	}
	return ledgerError(err)
}

func prefsJSON(p store.NotificationPrefs) NotificationPreferences {
	return NotificationPreferences{DueItems: p.DueItems, CapOver: p.CapOver, Coherence: p.Coherence, Connections: &p.Connections, CapNear: &p.CapNear,
		MutedHouseholdIds: p.MutedHouseholds}
}

// GetVapidPublicKey returns the key browsers subscribe with.
func (s Server) GetVapidPublicKey(context.Context, GetVapidPublicKeyRequestObject) (GetVapidPublicKeyResponseObject, error) {
	return GetVapidPublicKey200JSONResponse{PublicKey: s.notify.PublicKey()}, nil
}

// SubscribePush stores a browser subscription.
func (s Server) SubscribePush(ctx context.Context, req SubscribePushRequestObject) (SubscribePushResponseObject, error) {
	b := req.Body
	sessionID := auth.SessionID(s.sessionToken(ctx))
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
		Coherence: b.Coherence, Connections: b.Connections == nil || *b.Connections, CapNear: b.CapNear == nil || *b.CapNear, MutedHouseholds: b.MutedHouseholdIds})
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

// Channels and Push relay devices (ADR 0009).

// relayError is notifyError with the relay's own 503 code.
func relayError(err error) (int, Error, error) {
	if errors.Is(err, notify.ErrUnavailable) {
		return http.StatusServiceUnavailable, Error{Code: "relay_unavailable", Message: "this server has no push relay"}, nil
	}
	return notifyError(err)
}

func channelJSON(c notify.Channel) NotificationChannel {
	out := NotificationChannel{Id: c.ID, Kind: NotificationChannelKind(c.Kind), Name: c.Name, Enabled: c.Enabled,
		ServerUrl: ptr(c.ServerURL), Target: c.Target, HasSecret: c.HasSecret, Locale: c.Locale, LastError: ptr(c.LastError),
		CreatedAt: c.CreatedAt}
	if !c.LastSuccessAt.IsZero() {
		t := c.LastSuccessAt
		out.LastSuccessAt = &t
	}
	return out
}

func channelInput(b *NotificationChannelInput) notify.ChannelInput {
	return notify.ChannelInput{Kind: string(b.Kind), Name: str(b.Name), Enabled: b.Enabled, ServerURL: str(b.ServerUrl),
		Target: b.Target, Secret: b.Secret, Locale: str(b.Locale)}
}

// ListNotificationChannels lists the User's channels.
func (s Server) ListNotificationChannels(ctx context.Context, _ ListNotificationChannelsRequestObject) (ListNotificationChannelsResponseObject, error) {
	cs, err := s.notify.Channels(ctx, actor(ctx))
	if err != nil {
		return nil, err
	}
	out := make(ListNotificationChannels200JSONResponse, 0, len(cs))
	for _, c := range cs {
		out = append(out, channelJSON(c))
	}
	return out, nil
}

// CreateNotificationChannel adds a channel.
func (s Server) CreateNotificationChannel(ctx context.Context, req CreateNotificationChannelRequestObject) (CreateNotificationChannelResponseObject, error) {
	c, err := s.notify.CreateChannel(ctx, actor(ctx), auth.SessionID(s.sessionToken(ctx)), channelInput(req.Body))
	if err != nil {
		code, body, err := notifyError(err)
		return CreateNotificationChanneldefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreateNotificationChannel201JSONResponse(channelJSON(c)), nil
}

// UpdateNotificationChannel replaces a channel's settings.
func (s Server) UpdateNotificationChannel(ctx context.Context, req UpdateNotificationChannelRequestObject) (UpdateNotificationChannelResponseObject, error) {
	c, err := s.notify.UpdateChannel(ctx, actor(ctx), auth.SessionID(s.sessionToken(ctx)), req.ChannelId, channelInput(req.Body))
	if err != nil {
		code, body, err := notifyError(err)
		return UpdateNotificationChanneldefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UpdateNotificationChannel200JSONResponse(channelJSON(c)), nil
}

// DeleteNotificationChannel removes a channel.
func (s Server) DeleteNotificationChannel(ctx context.Context, req DeleteNotificationChannelRequestObject) (DeleteNotificationChannelResponseObject, error) {
	if err := s.notify.DeleteChannel(ctx, actor(ctx), req.ChannelId); err != nil {
		code, body, err := notifyError(err)
		return DeleteNotificationChanneldefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return DeleteNotificationChannel204Response{}, nil
}

// SendTestToNotificationChannel tests one channel.
func (s Server) SendTestToNotificationChannel(ctx context.Context, req SendTestToNotificationChannelRequestObject) (SendTestToNotificationChannelResponseObject, error) {
	if err := s.notify.TestChannel(ctx, actor(ctx), req.ChannelId); err != nil {
		code, body, err := notifyError(err)
		return SendTestToNotificationChanneldefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SendTestToNotificationChannel204Response{}, nil
}

func deviceJSON(d notify.Device) PushDevice {
	return PushDevice{Id: d.ID, Platform: PushPlatform(d.Platform), CreatedAt: d.CreatedAt}
}

// ListPushDevices lists the User's relay devices.
func (s Server) ListPushDevices(ctx context.Context, _ ListPushDevicesRequestObject) (ListPushDevicesResponseObject, error) {
	ds, err := s.notify.Devices(ctx, actor(ctx))
	if err != nil {
		return nil, err
	}
	out := ListPushDevices200JSONResponse{Available: s.notify.RelayAvailable(), Devices: []PushDevice{}}
	for _, d := range ds {
		out.Devices = append(out.Devices, deviceJSON(d))
	}
	return out, nil
}

// RegisterPushDevice registers a native app device.
func (s Server) RegisterPushDevice(ctx context.Context, req RegisterPushDeviceRequestObject) (RegisterPushDeviceResponseObject, error) {
	d, err := s.notify.RegisterDevice(ctx, actor(ctx), auth.SessionID(s.sessionToken(ctx)), string(req.Body.Platform), req.Body.Token, str(req.Body.Locale),
		req.Body.Sandbox != nil && *req.Body.Sandbox)
	if err != nil {
		code, body, err := relayError(err)
		return RegisterPushDevicedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return RegisterPushDevice200JSONResponse(deviceJSON(d)), nil
}

// SendTestToPushDevices tests the User's relay devices.
func (s Server) SendTestToPushDevices(ctx context.Context, _ SendTestToPushDevicesRequestObject) (SendTestToPushDevicesResponseObject, error) {
	n, err := s.notify.TestDevices(ctx, actor(ctx))
	if err != nil {
		code, body, err := relayError(err)
		return SendTestToPushDevicesdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return SendTestToPushDevices200JSONResponse{Sent: n}, nil
}

// DeletePushDevice forgets a device.
func (s Server) DeletePushDevice(ctx context.Context, req DeletePushDeviceRequestObject) (DeletePushDeviceResponseObject, error) {
	if err := s.notify.RemoveDevice(ctx, actor(ctx), req.DeviceId); err != nil {
		return nil, err
	}
	return DeletePushDevice204Response{}, nil
}
