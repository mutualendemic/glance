package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	GoogleCookieName = "glance_google_session"
	googleSessionAge = 30 * 24 * time.Hour
)

type GoogleUser struct {
	ID      string `json:"id"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	Picture string `json:"picture,omitempty"`
}

type googleSession struct {
	User      GoogleUser `json:"user"`
	ExpiresAt int64      `json:"exp"`
}

func GoogleOAuthConfigured() bool {
	return strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")) != "" && strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")) != ""
}

func GoogleOAuthPartiallyConfigured() bool {
	return strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")) != "" || strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")) != ""
}

func GoogleOAuthMisconfigured() bool {
	return GoogleOAuthPartiallyConfigured() && (!GoogleOAuthConfigured() || configuredSessionSecret() == "")
}

func GoogleOAuthMissingMessage() string {
	return "GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET, and GLANCE_SESSION_SECRET (at least 32 characters) must be configured"
}

func GoogleSession(r *http.Request) (GoogleUser, bool) {
	cookie, err := r.Cookie(GoogleCookieName)
	if err != nil || cookie.Value == "" {
		return GoogleUser{}, false
	}
	secret := configuredSessionSecret()
	if secret == "" {
		return GoogleUser{}, false
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 2 {
		return GoogleUser{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return GoogleUser{}, false
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return GoogleUser{}, false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	if !hmac.Equal(signature, mac.Sum(nil)) {
		return GoogleUser{}, false
	}
	var session googleSession
	if json.Unmarshal(payload, &session) != nil || session.ExpiresAt <= time.Now().Unix() || session.User.ID == "" || session.User.Email == "" {
		return GoogleUser{}, false
	}
	return session.User, true
}

func SetGoogleSessionCookie(w http.ResponseWriter, r *http.Request, user GoogleUser) bool {
	secret := configuredSessionSecret()
	if secret == "" || user.ID == "" || user.Email == "" {
		return false
	}
	payload, err := json.Marshal(googleSession{User: user, ExpiresAt: time.Now().Add(googleSessionAge).Unix()})
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	token := base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	http.SetCookie(w, &http.Cookie{
		Name: GoogleCookieName, Value: token, Path: "/", MaxAge: int(googleSessionAge.Seconds()),
		HttpOnly: true, Secure: isHTTPSRequest(r), SameSite: http.SameSiteLaxMode,
	})
	return true
}

func ClearGoogleSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: GoogleCookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: isHTTPSRequest(r), SameSite: http.SameSiteLaxMode,
	})
}

func GenerateOAuthState() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func SetOAuthStateCookie(w http.ResponseWriter, r *http.Request, state string) {
	http.SetCookie(w, &http.Cookie{
		Name: "glance_oauth_state", Value: state, Path: "/api/auth", MaxAge: 5 * 60,
		HttpOnly: true, Secure: isHTTPSRequest(r), SameSite: http.SameSiteLaxMode,
	})
}

func VerifyOAuthState(r *http.Request, state string) bool {
	cookie, err := r.Cookie("glance_oauth_state")
	if err != nil || cookie.Value == "" || state == "" {
		return false
	}
	return hmac.Equal([]byte(cookie.Value), []byte(state))
}

func ClearOAuthStateCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: "glance_oauth_state", Value: "", Path: "/api/auth", MaxAge: -1,
		HttpOnly: true, Secure: isHTTPSRequest(r), SameSite: http.SameSiteLaxMode,
	})
}
