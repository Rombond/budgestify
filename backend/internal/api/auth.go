package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Rombond/budgestify/backend/internal/auth"
)

func userJSON(u auth.User) User {
	return User{Id: u.ID, Login: u.Login, DisplayName: u.DisplayName, Locale: u.Locale, IsAdmin: u.IsAdmin,
		HasPassword: u.PasswordHash != "", Currency: ptr(u.Currency), Timezone: ptr(u.Timezone)}
}

// authError maps the auth module's errors to the spec's Error; unknown errors are returned as is (500).
func authError(err error) (int, Error, error) {
	var rl *auth.RateLimitedError
	switch {
	case errors.As(err, &rl):
		return http.StatusTooManyRequests, Error{Code: "rate_limited", Message: "too many failed logins"}, nil
	case errors.Is(err, auth.ErrBusy):
		return http.StatusServiceUnavailable, Error{Code: "server_busy", Message: "too many logins at once, try again in a moment"}, nil
	case errors.Is(err, auth.ErrInvalidCredentials):
		return http.StatusUnauthorized, Error{Code: "invalid_credentials", Message: "wrong login or password"}, nil
	case errors.Is(err, auth.ErrLoginTaken):
		return http.StatusConflict, Error{Code: "login_taken", Message: "this login is taken"}, nil
	case errors.Is(err, auth.ErrInvitationRequired):
		return http.StatusForbidden, Error{Code: "invitation_required", Message: "registration needs an invitation"}, nil
	case errors.Is(err, auth.ErrInvitationInvalid):
		return http.StatusForbidden, Error{Code: "invitation_invalid", Message: "the invitation is unknown, used, expired or revoked"}, nil
	case errors.Is(err, auth.ErrAppCodeInvalid):
		return http.StatusForbidden, Error{Code: "app_code_invalid", Message: "the login code is unknown, used or expired"}, nil
	case errors.Is(err, auth.ErrInvalidInput):
		return http.StatusBadRequest, Error{Code: "bad_request", Message: err.Error()}, nil
	case errors.Is(err, auth.ErrRecentLoginRequired):
		return http.StatusForbidden, Error{Code: "recent_login_required", Message: "log in again first"}, nil
	case errors.Is(err, auth.ErrLastLogin):
		return http.StatusConflict, Error{Code: "last_login_method", Message: "it is the only way this user can log in"}, nil
	case errors.Is(err, auth.ErrResetInvalid):
		return http.StatusForbidden, Error{Code: "reset_invalid", Message: "the reset link is unknown, used or expired"}, nil
	case errors.Is(err, auth.ErrSelf):
		return http.StatusConflict, Error{Code: "conflict", Message: "an admin cannot disable themselves"}, nil
	case errors.Is(err, auth.ErrNotDisabled):
		return http.StatusConflict, Error{Code: "conflict", Message: "disable the user first"}, nil
	case errors.Is(err, auth.ErrForbidden):
		return http.StatusForbidden, Error{Code: "forbidden", Message: "admin only"}, nil
	case errors.Is(err, auth.ErrNotFound), errors.Is(err, auth.ErrOIDCDisabled):
		return http.StatusNotFound, Error{Code: "not_found", Message: "not found"}, nil
	}
	return 0, Error{}, err
}

// Register creates a local User and logs in.
func (s Server) Register(ctx context.Context, req RegisterRequestObject) (RegisterResponseObject, error) {
	b := req.Body
	in := auth.RegisterInput{Login: b.Login, DisplayName: b.DisplayName, Password: b.Password}
	if b.Locale != nil {
		in.Locale = *b.Locale
	}
	if b.Invitation != nil {
		in.Invitation = *b.Invitation
	}
	u, tok, err := s.auth.Register(ctx, in, auth.Client{OldToken: s.cookieValue(ctx, SessionCookie)})
	if err != nil {
		code, body, err := authError(err)
		return RegisterdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	s.setSession(ctx, tok)
	return Register201JSONResponse(userJSON(u)), nil
}

// Login checks a password and starts a session.
func (s Server) Login(ctx context.Context, req LoginRequestObject) (LoginResponseObject, error) {
	_, r := rawHTTP(ctx)
	u, tok, err := s.auth.Login(ctx, s.clientIP(r), req.Body.Login, req.Body.Password, auth.Client{OldToken: s.cookieValue(ctx, SessionCookie)})
	if err != nil {
		retryAfter(ctx, err)
		code, body, err := authError(err)
		return LogindefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	s.setSession(ctx, tok)
	return Login200JSONResponse(userJSON(u)), nil
}

func isApp(r *http.Request) bool { _, ok := bearer(r); return ok }

// appURL is where a native app's OIDC login ends: a fixed address, so a link never sends a code elsewhere.
func appURL(key, value string) string {
	return "budgestify://auth?" + url.Values{key: {value}}.Encode()
}

// appClient is the native app a request comes from.
func appClient(ctx context.Context, deviceName string) auth.Client {
	_, r := rawHTTP(ctx)
	old, _ := bearer(r)
	return auth.Client{OldToken: old, DeviceName: strings.TrimSpace(deviceName)}
}

// AppLogin checks a password and starts an App session.
func (s Server) AppLogin(ctx context.Context, req AppLoginRequestObject) (AppLoginResponseObject, error) {
	_, r := rawHTTP(ctx)
	u, tok, err := s.auth.Login(ctx, s.clientIP(r), req.Body.Login, req.Body.Password, appClient(ctx, req.Body.DeviceName))
	if err != nil {
		retryAfter(ctx, err)
		code, body, err := authError(err)
		return AppLogindefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return AppLogin200JSONResponse{Token: tok, User: userJSON(u)}, nil
}

// AppRegister creates a local User and starts an App session.
func (s Server) AppRegister(ctx context.Context, req AppRegisterRequestObject) (AppRegisterResponseObject, error) {
	b := req.Body
	u, tok, err := s.auth.Register(ctx, auth.RegisterInput{Login: b.Login, DisplayName: b.DisplayName, Password: b.Password,
		Locale: deref(b.Locale), Invitation: deref(b.Invitation)}, appClient(ctx, b.DeviceName))
	if err != nil {
		code, body, err := authError(err)
		return AppRegisterdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return AppRegister201JSONResponse{Token: tok, User: userJSON(u)}, nil
}

// AppOidcLogin exchanges the code of an app's OIDC login for an App session.
func (s Server) AppOidcLogin(ctx context.Context, req AppOidcLoginRequestObject) (AppOidcLoginResponseObject, error) {
	u, tok, err := s.auth.AppOIDCLogin(ctx, req.Body.Code, req.Body.Verifier, appClient(ctx, req.Body.DeviceName))
	if err != nil {
		code, body, err := authError(err)
		return AppOidcLogindefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return AppOidcLogin200JSONResponse{Token: tok, User: userJSON(u)}, nil
}

// Logout ends the session.
func (s Server) Logout(ctx context.Context, _ LogoutRequestObject) (LogoutResponseObject, error) {
	tok := s.sessionToken(ctx)
	// this session's browsers stop receiving the User's alerts (an expired or replaced session keeps them)
	if s.notify != nil {
		if err := s.notify.EndSession(ctx, auth.SessionID(tok)); err != nil {
			return nil, err
		}
	}
	if err := s.auth.Logout(ctx, tok); err != nil {
		return nil, err
	}
	if w, r := rawHTTP(ctx); !isApp(r) {
		s.clearCookie(ctx, SessionCookie)
		// what a version without noStore left in this browser
		w.Header().Set("Clear-Site-Data", `"cache"`)
	}
	return Logout204Response{}, nil
}

// GetAuthProviders says how Users can log in.
func (s Server) GetAuthProviders(ctx context.Context, _ GetAuthProvidersRequestObject) (GetAuthProvidersResponseObject, error) {
	setup, err := s.auth.SetupRequired(ctx)
	if err != nil {
		return nil, err
	}
	return GetAuthProviders200JSONResponse{Password: true, Oidc: s.auth.OIDCEnabled(), SetupRequired: setup}, nil
}

// OidcLogin redirects to the identity provider. It never links an identity (see OidcLink).
func (s Server) OidcLogin(ctx context.Context, req OidcLoginRequestObject) (OidcLoginResponseObject, error) {
	challenge := deref(req.Params.AppChallenge)
	_, r := rawHTTP(ctx)
	to, state := "", ""
	err := s.auth.AllowOIDCLogin(s.clientIP(r))
	if err == nil {
		to, state, err = s.auth.OIDCBegin(ctx, nil, challenge)
	}
	var limited *auth.RateLimitedError
	failed := ""
	switch {
	case errors.Is(err, auth.ErrOIDCUnavailable):
		logInfo(r, "oidc provider unavailable", err)
		failed = "oidc_unavailable"
	case errors.As(err, &limited):
		failed = "rate_limited"
	}
	if failed != "" { // a browser navigation: the person sees the message in the app, not JSON
		to, err = "/login?error="+failed, nil
		if challenge != "" {
			to = appURL("error", failed)
		}
	}
	if err != nil {
		code, body, err := authError(err)
		return OidcLogindefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	if state != "" {
		s.setOIDCState(ctx, state)
	}
	return OidcLogin302Response{Headers: OidcLogin302ResponseHeaders{Location: &to}}, nil
}

// OidcLink starts linking an OIDC identity to the current User and returns the provider URL.
func (s Server) OidcLink(ctx context.Context, req OidcLinkRequestObject) (OidcLinkResponseObject, error) {
	u, _ := currentUser(ctx)
	if _, r := rawHTTP(ctx); isApp(r) { // the login browser would come back without the User's session
		return OidcLinkdefaultJSONResponse{StatusCode: http.StatusForbidden,
			Body: Error{Code: "forbidden", Message: "link an identity from the web app"}}, nil
	}
	current := ""
	if req.Body != nil {
		current = deref(req.Body.CurrentPassword)
	}
	to, state, err := s.auth.OIDCLink(ctx, u, s.sessionToken(ctx), current)
	if errors.Is(err, auth.ErrOIDCUnavailable) {
		_, r := rawHTTP(ctx)
		logInfo(r, "oidc provider unavailable", err)
		return OidcLinkdefaultJSONResponse{StatusCode: http.StatusServiceUnavailable,
			Body: Error{Code: "oidc_unavailable", Message: "the identity provider cannot be reached"}}, nil
	}
	if err != nil {
		retryAfter(ctx, err)
		code, body, err := authError(err)
		if code == http.StatusUnauthorized { // the session is fine, as in ChangePassword
			code = http.StatusForbidden
		}
		return OidcLinkdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	s.setOIDCState(ctx, state)
	return OidcLink200JSONResponse{Url: to}, nil
}

// setOIDCState binds a flow's state to the browser with a short-lived cookie.
func (s Server) setOIDCState(ctx context.Context, state string) {
	w, r := rawHTTP(ctx)
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(r, oidcStateCookie), Value: state, Path: "/", HttpOnly: true,
		Secure: s.secure(r), SameSite: http.SameSiteLaxMode, MaxAge: 600})
}

// OidcCallback finishes an OIDC login and redirects into the web app.
func (s Server) OidcCallback(ctx context.Context, req OidcCallbackRequestObject) (OidcCallbackResponseObject, error) {
	browserState := s.cookieValue(ctx, oidcStateCookie)
	redirect := func(to string) OidcCallback302Response {
		return OidcCallback302Response{Headers: OidcCallback302ResponseHeaders{Location: &to}}
	}
	// a forged state only sends the visitor to the app with an error
	app, confirm := auth.AppState(deref(req.Params.State)), false
	defer func() {
		if !confirm {
			s.clearCookie(ctx, oidcStateCookie)
		}
	}()
	if req.Params.Error != nil {
		if app {
			return redirect(appURL("error", "oidc_failed")), nil
		}
		return redirect("/login?error=oidc_failed"), nil
	}
	_, tok, linking, err := s.auth.OIDCFinish(ctx, browserState, deref(req.Params.State), deref(req.Params.Code), s.cookieValue(ctx, SessionCookie))
	// a link flow comes back to the security settings it started from, a login flow to the login screen
	fail := func(code string) OidcCallback302Response {
		if app {
			return redirect(appURL("error", code))
		}
		if linking {
			return redirect("/settings/security?error=" + code)
		}
		return redirect("/login?error=" + code)
	}
	_, r := rawHTTP(ctx)
	switch {
	case errors.Is(err, auth.ErrOIDCAlreadyLinked):
		return fail("oidc_already_linked"), nil
	case errors.Is(err, auth.ErrOIDCNoAccount):
		return fail("oidc_no_account"), nil
	case errors.Is(err, auth.ErrOIDCUnavailable):
		logInfo(r, "oidc provider unavailable", err)
		return fail("oidc_unavailable"), nil
	case errors.Is(err, auth.ErrOIDCFailed):
		logInfo(r, "oidc login failed", err)
		return fail("oidc_failed"), nil
	case err != nil:
		code, body, err := authError(err)
		return OidcCallbackdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	if app {
		confirm = true // with the state still bound to this browser
		return redirect("/app-login?" + url.Values{"state": {browserState}}.Encode()), nil
	}
	s.setSession(ctx, tok)
	if linking {
		return redirect("/settings/security?linked=1"), nil
	}
	return redirect("/"), nil
}

// ConfirmAppOidcLogin gives an app's OIDC login its code, once the person has confirmed it.
func (s Server) ConfirmAppOidcLogin(ctx context.Context, req ConfirmAppOidcLoginRequestObject) (ConfirmAppOidcLoginResponseObject, error) {
	code, err := s.auth.ConfirmAppOIDC(ctx, s.cookieValue(ctx, oidcStateCookie), req.Body.State)
	if err != nil {
		code, body, err := authError(err)
		return ConfirmAppOidcLogindefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	s.clearCookie(ctx, oidcStateCookie)
	return ConfirmAppOidcLogin200JSONResponse{Url: appURL("code", code)}, nil
}

// GetMe is the logged-in User.
func (s Server) GetMe(ctx context.Context, _ GetMeRequestObject) (GetMeResponseObject, error) {
	u, _ := currentUser(ctx)
	return GetMe200JSONResponse(userJSON(u)), nil
}

func invitationJSON(i auth.Invitation) Invitation {
	return Invitation{Id: i.ID, CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, Status: InvitationStatus(i.Status)}
}

// CreateInvitation makes an invitation (admin).
func (s Server) CreateInvitation(ctx context.Context, req CreateInvitationRequestObject) (CreateInvitationResponseObject, error) {
	u, _ := currentUser(ctx)
	var ttl time.Duration
	if req.Body != nil && req.Body.ExpiresInHours != nil {
		h := *req.Body.ExpiresInHours
		if h < 1 || h > int(auth.MaxInvitationTTL/time.Hour) { // also checked by the spec validator
			return CreateInvitationdefaultJSONResponse{StatusCode: http.StatusBadRequest,
				Body: Error{Code: "bad_request", Message: "expiresInHours must be 1 to 720"}}, nil
		}
		ttl = time.Duration(h) * time.Hour
	}
	inv, tok, err := s.auth.CreateInvitation(ctx, u, ttl)
	if err != nil {
		code, body, err := authError(err)
		return CreateInvitationdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	j := invitationJSON(inv)
	return CreateInvitation201JSONResponse{Id: j.Id, CreatedAt: j.CreatedAt, ExpiresAt: j.ExpiresAt,
		Status: CreatedInvitationStatus(j.Status), Token: tok}, nil
}

// ListUsers lists every User (admin).
func (s Server) ListUsers(ctx context.Context, _ ListUsersRequestObject) (ListUsersResponseObject, error) {
	u, _ := currentUser(ctx)
	list, err := s.auth.Users(ctx, u)
	if err != nil {
		code, body, err := authError(err)
		return ListUsersdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListUsers200JSONResponse{}
	for _, m := range list {
		out = append(out, managedUserJSON(m))
	}
	return out, nil
}

// ListInvitations lists invitations (admin).
func (s Server) ListInvitations(ctx context.Context, _ ListInvitationsRequestObject) (ListInvitationsResponseObject, error) {
	u, _ := currentUser(ctx)
	list, err := s.auth.Invitations(ctx, u)
	if err != nil {
		code, body, err := authError(err)
		return ListInvitationsdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	out := ListInvitations200JSONResponse{}
	for _, i := range list {
		out = append(out, invitationJSON(i))
	}
	return out, nil
}

// RevokeInvitation revokes an invitation (admin).
func (s Server) RevokeInvitation(ctx context.Context, req RevokeInvitationRequestObject) (RevokeInvitationResponseObject, error) {
	u, _ := currentUser(ctx)
	if err := s.auth.RevokeInvitation(ctx, u, req.InvitationId); err != nil {
		code, body, err := authError(err)
		return RevokeInvitationdefaultJSONResponse{StatusCode: code, Body: body}, err
	}
	return RevokeInvitation204Response{}, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
