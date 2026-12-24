package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Rombond/budgestify/backend/internal/auth"
)

// retryAfter sets the Retry-After header of a rate-limited or busy answer.
func retryAfter(ctx context.Context, err error) {
	var rl *auth.RateLimitedError
	if errors.As(err, &rl) {
		w, _ := rawHTTP(ctx)
		w.Header().Set("Retry-After", strconv.Itoa(int(rl.RetryAfter.Round(time.Second).Seconds())))
	}
	if errors.Is(err, auth.ErrBusy) {
		w, _ := rawHTTP(ctx)
		w.Header().Set("Retry-After", "1")
	}
}

// UpdateMe changes the current User's display name and language.
func (s Server) UpdateMe(ctx context.Context, req UpdateMeRequestObject) (UpdateMeResponseObject, error) {
	u, _ := currentUser(ctx)
	u, err := s.auth.UpdateProfile(ctx, u, req.Body.DisplayName, req.Body.Locale, str(req.Body.Currency), str(req.Body.Timezone))
	if err != nil {
		code, body, err := authError(err)
		return UpdateMedefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UpdateMe200JSONResponse(userJSON(u)), nil
}

// ChangePassword changes the current User's password and ends their other sessions.
func (s Server) ChangePassword(ctx context.Context, req ChangePasswordRequestObject) (ChangePasswordResponseObject, error) {
	u, _ := currentUser(ctx)
	if err := s.auth.ChangePassword(ctx, u, s.sessionToken(ctx), str(req.Body.CurrentPassword), req.Body.NewPassword); err != nil {
		retryAfter(ctx, err)
		code, body, err := authError(err)
		if code == http.StatusUnauthorized { // the session is fine: 401 would send the client to the login screen
			code = http.StatusForbidden
		}
		return ChangePassworddefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return ChangePassword204Response{}, nil
}

// ListSessions lists the current User's sessions.
func (s Server) ListSessions(ctx context.Context, _ ListSessionsRequestObject) (ListSessionsResponseObject, error) {
	u, _ := currentUser(ctx)
	list, err := s.auth.Sessions(ctx, u, s.sessionToken(ctx))
	if err != nil {
		return nil, err
	}
	out := ListSessions200JSONResponse{}
	for _, x := range list {
		out = append(out, Session{Id: x.ID, CreatedAt: x.CreatedAt, LastSeenAt: x.LastSeen, UserAgent: x.UserAgent,
			DeviceName: ptr(x.DeviceName), Current: x.Current})
	}
	return out, nil
}

// EndOtherSessions ends every session of the current User but this one.
func (s Server) EndOtherSessions(ctx context.Context, _ EndOtherSessionsRequestObject) (EndOtherSessionsResponseObject, error) {
	u, _ := currentUser(ctx)
	if err := s.auth.EndOtherSessions(ctx, u, s.sessionToken(ctx)); err != nil {
		return nil, err
	}
	return EndOtherSessions204Response{}, nil
}

// EndSession ends one session of the current User.
func (s Server) EndSession(ctx context.Context, req EndSessionRequestObject) (EndSessionResponseObject, error) {
	u, _ := currentUser(ctx)
	if err := s.auth.EndSession(ctx, u, req.SessionId); err != nil {
		code, body, err := authError(err)
		return EndSessiondefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return EndSession204Response{}, nil
}

// ListIdentities lists the identities that log in as the current User.
func (s Server) ListIdentities(ctx context.Context, _ ListIdentitiesRequestObject) (ListIdentitiesResponseObject, error) {
	u, _ := currentUser(ctx)
	list, err := s.auth.Identities(ctx, u)
	if err != nil {
		return nil, err
	}
	out := ListIdentities200JSONResponse{}
	for _, i := range list {
		out = append(out, LinkedIdentity{Id: i.ID, Name: ptr(i.Name), Issuer: i.Issuer, CreatedAt: i.CreatedAt})
	}
	return out, nil
}

// UnlinkIdentity removes an identity of the current User.
func (s Server) UnlinkIdentity(ctx context.Context, req UnlinkIdentityRequestObject) (UnlinkIdentityResponseObject, error) {
	u, _ := currentUser(ctx)
	if err := s.auth.UnlinkIdentity(ctx, u, req.IdentityId); err != nil {
		code, body, err := authError(err)
		return UnlinkIdentitydefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UnlinkIdentity204Response{}, nil
}

func managedUserJSON(m auth.User) ManagedUser {
	return ManagedUser{Id: m.ID, Login: m.Login, DisplayName: m.DisplayName, IsAdmin: m.IsAdmin, Disabled: m.DisabledAt != 0,
		CreatedAt: time.Unix(m.CreatedAt, 0).UTC()}
}

// UpdateUser disables or enables a User (admin).
func (s Server) UpdateUser(ctx context.Context, req UpdateUserRequestObject) (UpdateUserResponseObject, error) {
	u, _ := currentUser(ctx)
	m, err := s.auth.SetDisabled(ctx, u, req.UserId, req.Body.Disabled)
	if err != nil {
		code, body, err := authError(err)
		return UpdateUserdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UpdateUser200JSONResponse(managedUserJSON(m)), nil
}

// UnlinkUserConnections unlinks every bank of a disabled User (admin).
func (s Server) UnlinkUserConnections(ctx context.Context, req UnlinkUserConnectionsRequestObject) (UnlinkUserConnectionsResponseObject, error) {
	u, _ := currentUser(ctx)
	if err := s.auth.CheckDisabled(ctx, u, req.UserId); err != nil {
		code, body, err := authError(err)
		return UnlinkUserConnectionsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	c, err := s.connsOrErr()
	if err == nil {
		err = c.UnlinkAll(ctx, req.UserId)
	}
	if err != nil {
		code, body, err := connError(err)
		return UnlinkUserConnectionsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return UnlinkUserConnections204Response{}, nil
}

// CreatePasswordReset makes a reset link for a User (admin).
func (s Server) CreatePasswordReset(ctx context.Context, req CreatePasswordResetRequestObject) (CreatePasswordResetResponseObject, error) {
	u, _ := currentUser(ctx)
	tok, expires, err := s.auth.CreatePasswordReset(ctx, u, req.UserId)
	if err != nil {
		code, body, err := authError(err)
		return CreatePasswordResetdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return CreatePasswordReset201JSONResponse{Token: tok, ExpiresAt: expires}, nil
}

// ResetPassword sets a password with a reset link.
func (s Server) ResetPassword(ctx context.Context, req ResetPasswordRequestObject) (ResetPasswordResponseObject, error) {
	_, r := rawHTTP(ctx)
	if err := s.auth.ResetPassword(ctx, s.clientIP(r), req.Body.Token, req.Body.Password); err != nil {
		retryAfter(ctx, err)
		code, body, err := authError(err)
		return ResetPassworddefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return ResetPassword204Response{}, nil
}
