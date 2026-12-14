package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"glance/auth"
	"glance/userdata"
)

type authVerifyRequest struct {
	Passcode string `json:"passcode"`
}

type googleTokenResponse struct {
	AccessToken string `json:"access_token"`
}

type googleUserInfo struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

// AuthHandler serves status, legacy local PIN auth, Google OAuth callback/login and logout.
func AuthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	switch r.URL.Query().Get("action") {
	case "google_login":
		if r.Method != http.MethodGet {
			auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		googleLogin(w, r)
		return
	case "google_callback":
		if r.Method != http.MethodGet {
			auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		googleCallback(w, r)
		return
	case "logout":
		auth.ClearGoogleSessionCookie(w, r)
		http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode})
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		status := auth.GetStatus(r)
		if status.GoogleEnabled {
			if err := userdata.StorageConfigError(); err != nil {
				status.Authenticated = false
				status.Required = true
				status.Misconfigured = true
			}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		_ = json.NewEncoder(w).Encode(status)
		return
	}

	if r.Method != http.MethodPost {
		auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if auth.GoogleOAuthPartiallyConfigured() {
		auth.WriteJSONError(w, http.StatusForbidden, "Use Google sign-in")
		return
	}
	if auth.IsMisconfigured() {
		auth.WriteJSONError(w, http.StatusServiceUnavailable, auth.MisconfiguredMessage())
		return
	}
	if !auth.IsRequired() {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(auth.Status{Authenticated: true, Required: false})
		return
	}

	if retryAfter := auth.CheckRateLimit(r); retryAfter > 0 {
		secs := int(retryAfter.Seconds())
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		auth.WriteJSONError(w, http.StatusTooManyRequests, "Too many incorrect attempts. Try again in a few minutes.")
		return
	}
	var payload authVerifyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&payload); err != nil {
		auth.WriteJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	pin := strings.TrimSpace(payload.Passcode)
	if !auth.VerifyPasscode(pin) {
		if auth.WrongPinDelay > 0 {
			time.Sleep(auth.WrongPinDelay)
		}
		if auth.RecordFailure(r) {
			w.Header().Set("Retry-After", strconv.Itoa(5*60))
			auth.WriteJSONError(w, http.StatusTooManyRequests, "Too many incorrect attempts. Try again in 5 minutes.")
			return
		}
		auth.WriteJSONError(w, http.StatusUnauthorized, "Incorrect PIN")
		return
	}
	auth.ClearFailures(r)
	if !auth.SetSessionCookie(w, r) {
		auth.WriteJSONError(w, http.StatusInternalServerError, "failed to issue session")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(auth.Status{Authenticated: true, Required: true})
}

func googleLogin(w http.ResponseWriter, r *http.Request) {
	if !auth.GoogleOAuthConfigured() || auth.GoogleOAuthMisconfigured() || userdata.StorageConfigError() != nil {
		http.Error(w, "Google sign-in is not configured", http.StatusServiceUnavailable)
		return
	}
	redirectURI := strings.TrimSpace(os.Getenv("GOOGLE_REDIRECT_URL"))
	if redirectURI == "" {
		http.Error(w, "Google redirect URL is not configured", http.StatusServiceUnavailable)
		return
	}
	state, err := auth.GenerateOAuthState()
	if err != nil {
		http.Error(w, "Unable to start Google sign-in", http.StatusInternalServerError)
		return
	}
	auth.SetOAuthStateCookie(w, r, state)
	query := url.Values{
		"client_id":     {strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))},
		"redirect_uri":  {redirectURI},
		"response_type": {"code"},
		"scope":         {"openid email profile"},
		"state":         {state},
		"prompt":        {"select_account"},
	}
	http.Redirect(w, r, "https://accounts.google.com/o/oauth2/v2/auth?"+query.Encode(), http.StatusFound)
}

func googleCallback(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	validState := auth.VerifyOAuthState(r, state)
	auth.ClearOAuthStateCookie(w, r)
	if !validState {
		http.Error(w, "Google sign-in state check failed; try again", http.StatusBadRequest)
		return
	}
	if r.URL.Query().Get("error") != "" || r.URL.Query().Get("code") == "" {
		http.Error(w, "Google sign-in was not completed", http.StatusUnauthorized)
		return
	}
	redirectURI := strings.TrimSpace(os.Getenv("GOOGLE_REDIRECT_URL"))
	if redirectURI == "" || !auth.GoogleOAuthConfigured() || auth.GoogleOAuthMisconfigured() {
		http.Error(w, "Google sign-in is not configured", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	form := url.Values{
		"code":          {r.URL.Query().Get("code")},
		"client_id":     {strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))},
		"client_secret": {strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET"))},
		"redirect_uri":  {redirectURI},
		"grant_type":    {"authorization_code"},
	}
	tokenRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
	if err != nil {
		http.Error(w, "Google sign-in failed", http.StatusBadGateway)
		return
	}
	tokenRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenResponse, err := (&http.Client{Timeout: 12 * time.Second}).Do(tokenRequest)
	if err != nil {
		http.Error(w, "Google sign-in failed", http.StatusBadGateway)
		return
	}
	defer tokenResponse.Body.Close()
	if tokenResponse.StatusCode != http.StatusOK {
		http.Error(w, "Google sign-in failed", http.StatusBadGateway)
		return
	}
	var token googleTokenResponse
	if json.NewDecoder(io.LimitReader(tokenResponse.Body, 1<<20)).Decode(&token) != nil || token.AccessToken == "" {
		http.Error(w, "Google sign-in failed", http.StatusBadGateway)
		return
	}
	profileRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://openidconnect.googleapis.com/v1/userinfo", nil)
	if err != nil {
		http.Error(w, "Google profile lookup failed", http.StatusBadGateway)
		return
	}
	profileRequest.Header.Set("Authorization", "Bearer "+token.AccessToken)
	profileResponse, err := (&http.Client{Timeout: 12 * time.Second}).Do(profileRequest)
	if err != nil {
		http.Error(w, "Google profile lookup failed", http.StatusBadGateway)
		return
	}
	defer profileResponse.Body.Close()
	if profileResponse.StatusCode != http.StatusOK {
		http.Error(w, "Google profile lookup failed", http.StatusBadGateway)
		return
	}
	var profile googleUserInfo
	if json.NewDecoder(io.LimitReader(profileResponse.Body, 1<<20)).Decode(&profile) != nil || !profile.EmailVerified || profile.Sub == "" || profile.Email == "" {
		http.Error(w, "A verified Google email is required", http.StatusUnauthorized)
		return
	}
	user := auth.GoogleUser{ID: profile.Sub, Email: strings.ToLower(profile.Email), Name: profile.Name, Picture: profile.Picture}
	if err := userdata.EnsureUser(ctx, userdata.Identity{ID: user.ID, Email: user.Email, Name: user.Name, Picture: user.Picture}); err != nil {
		http.Error(w, "Unable to initialize your account. Check MongoDB and encryption configuration.", http.StatusServiceUnavailable)
		return
	}
	if !auth.SetGoogleSessionCookie(w, r, user) {
		http.Error(w, "Unable to establish Google session", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
