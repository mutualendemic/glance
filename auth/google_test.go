package auth

import (
	"net/http/httptest"
	"testing"
)

func TestGoogleSessionCookieAndGoogleOnlyMode(t *testing.T) {
	t.Setenv("GOOGLE_CLIENT_ID", "client-id")
	t.Setenv("GOOGLE_CLIENT_SECRET", "client-secret")
	t.Setenv("GLANCE_SESSION_SECRET", "test-session-secret-0123456789abcdef")
	t.Setenv("GLANCE_PASSCODE", "2468")
	t.Setenv("VERCEL", "1")
	user := GoogleUser{ID: "google-subject", Email: "user@example.com", Name: "Test User"}
	w := httptest.NewRecorder()
	if !SetGoogleSessionCookie(w, httptest.NewRequest("GET", "https://glance.example/", nil), user) {
		t.Fatal("expected Google session cookie to be set")
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != GoogleCookieName || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatalf("unexpected Google cookie attributes: %+v", cookies)
	}
	request := httptest.NewRequest("GET", "https://glance.example/api/settings", nil)
	request.AddCookie(cookies[0])
	verified, ok := GoogleSession(request)
	if !ok || verified.ID != user.ID || verified.Email != user.Email {
		t.Fatalf("Google session did not verify: user=%+v ok=%t", verified, ok)
	}
	if !IsAuthenticated(request) {
		t.Fatal("Google session should authenticate protected API calls")
	}
	pinOnly := httptest.NewRequest("GET", "https://glance.example/api/weather", nil)
	pinCookie := httptest.NewRecorder()
	if !SetSessionCookie(pinCookie, pinOnly) {
		t.Fatal("could not create legacy PIN session")
	}
	pinOnly.AddCookie(pinCookie.Result().Cookies()[0])
	if IsAuthenticated(pinOnly) {
		t.Fatal("Google mode must not accept legacy PIN-only sessions")
	}
}

func TestGoogleOAuthStateCookie(t *testing.T) {
	state, err := GenerateOAuthState()
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "http://localhost/api/auth?action=google_callback", nil)
	w := httptest.NewRecorder()
	SetOAuthStateCookie(w, request, state)
	request.AddCookie(w.Result().Cookies()[0])
	if !VerifyOAuthState(request, state) {
		t.Fatal("valid state cookie was rejected")
	}
	if VerifyOAuthState(request, state+"x") {
		t.Fatal("mismatched state was accepted")
	}
}
