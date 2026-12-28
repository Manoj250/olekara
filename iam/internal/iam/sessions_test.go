package iam_test

import (
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/iam/iamtest"
	"github.com/Manoj250/olekara/iam/internal/internalapi"
	"github.com/Manoj250/olekara/iam/internal/publicapi"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/httpserver/apitest"
)

func (w *world) logInCode(name, secret string) string {
	w.t.Helper()
	body := logInBody(name, secret, uuid.NewV7())
	_, failure := apitest.Do(w.t, w.Public, "POST", "/v1/sessions", body)

	return failure.Code
}

func (w *world) verifyCode(token string) string {
	w.t.Helper()
	_, failure := apitest.Do(w.t, w.Internal, "POST", "/svc/v1/sessions/verify",
		fmt.Sprintf(`{"token":%q}`, token), httpserver.KeyHeader, iamtest.ServiceKey)

	return failure.Code
}

func TestATokenResolvesToItsSession(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice := w.person("alice")
	got := internal[internalapi.VerifiedSession](
		w, "POST", "/svc/v1/sessions/verify", fmt.Sprintf(`{"token":%q}`, alice.token),
	)

	if got.UserId != alice.id || got.SessionId != alice.session {
		t.Errorf("got %+v, want alice's session", got)
	}
}

func TestAWrongPasswordLooksLikeAnUnknownUser(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.person("alice")
	wrong := w.logInCode("alice", "not the right password")
	unknown := w.logInCode("nobody", iamtest.Password)

	if wrong != "AUTH_CREDENTIALS_INVALID" || unknown != wrong {
		t.Errorf("wrong password = %s, unknown user = %s", wrong, unknown)
	}
}

func TestGuessingIsLimitedPerUsername(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for try := range 5 {
		got := w.logInCode("alice", "not the right password")
		if got != "AUTH_CREDENTIALS_INVALID" {
			t.Errorf("try %d = %s, want no limit yet", try+1, got)
		}
	}
	if got := w.logInCode("alice", iamtest.Password); got != "AUTH_LOGIN_LIMITED" {
		t.Errorf("sixth try = %s, want limited", got)
	}
	if got := w.logInCode("bob", iamtest.Password); got != "AUTH_CREDENTIALS_INVALID" {
		t.Errorf("another user = %s, want no limit", got)
	}
	w.Clock.Advance(time.Hour)
	if got := w.logInCode("alice", iamtest.Password); got != "AUTH_CREDENTIALS_INVALID" {
		t.Errorf("next window = %s, want no limit", got)
	}
}

func TestATakenUsernameIsRefused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.person("alice")
	body := fmt.Sprintf(`{"username":"alice","password":%q}`, iamtest.Password)

	_, failure := apitest.Do(w.t, w.Public, "POST", "/v1/users", body)
	if failure.Code != "USER_NAME_TAKEN" {
		t.Errorf("code = %s, want taken", failure.Code)
	}
}

func TestLoggingInAgainReplacesTheDevicesSession(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice := w.person("alice")
	device := uuid.NewV7()
	alice.logIn(device)
	oldToken, oldSession := alice.token, alice.session
	alice.logIn(device)

	if got := w.verifyCode(oldToken); got != "AUTH_TOKEN_INVALID" {
		t.Errorf("old token = %q, want invalid", got)
	}
	if got := alice.event().GetSessionRevoked().GetSessionId(); got != oldSession.String() {
		t.Errorf("revoked %q, want %q", got, oldSession)
	}
}

func TestLoggingOutOneDeviceKeepsTheOthers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice := w.person("alice")
	phone, phoneToken := alice.session, alice.token
	alice.logIn(uuid.NewV7())
	alice.must("DELETE", "/v1/sessions/"+phone.String(), "")

	if got := w.verifyCode(phoneToken); got != "AUTH_TOKEN_INVALID" {
		t.Errorf("phone = %q, want logged out", got)
	}
	list := get[publicapi.SessionList](alice, "GET", "/v1/sessions", "")
	if len(list.Sessions) != 1 || !list.Sessions[0].Current {
		t.Errorf("sessions = %+v, want only the current one", list.Sessions)
	}
	if got := alice.event().GetSessionRevoked().GetSessionId(); got != phone.String() {
		t.Errorf("revoked %q, want the phone", got)
	}
}

func TestLoggingOutEverywhereEndsEverySession(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice := w.person("alice")
	first := alice.token
	alice.logIn(uuid.NewV7())
	alice.must("DELETE", "/v1/sessions", "")

	if w.verifyCode(first) == "" || w.verifyCode(alice.token) == "" {
		t.Error("a session survived")
	}
	for range 2 {
		if alice.event().GetSessionRevoked() == nil {
			t.Error("want one event per session")
		}
	}
}

func TestSomeoneElsesSessionCannotBeEnded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob := w.person("alice"), w.person("bob")

	got := bob.do("DELETE", "/v1/sessions/"+alice.session.String(), "")
	if got != "SESSION_NOT_FOUND" {
		t.Errorf("code = %q, want not found", got)
	}
}

func TestSessionsExpire(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice := w.person("alice")
	body := fmt.Sprintf(`{"session_ids":[%q,%q]}`, alice.session, uuid.NewV7())
	live := internal[internalapi.SessionIds](w, "POST", "/svc/v1/sessions/live", body)
	if len(live.SessionIds) != 1 {
		t.Errorf("live = %v, want one", live.SessionIds)
	}
	w.Clock.Advance(24 * time.Hour)

	live = internal[internalapi.SessionIds](w, "POST", "/svc/v1/sessions/live", body)
	if len(live.SessionIds) != 0 || w.verifyCode(alice.token) != "AUTH_TOKEN_INVALID" {
		t.Errorf("live = %v, want none", live.SessionIds)
	}
}

func TestInternalEndpointsNeedTheServiceKey(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, failure := apitest.Do(t, w.Internal, "POST", "/svc/v1/sessions/verify", `{"token":"x"}`)

	if failure.Code != "AUTH_SERVICE_KEY_INVALID" {
		t.Errorf("code = %q, want a key error", failure.Code)
	}
}

func TestPasswordsNeedEightCharacters(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for password, want := range map[string]int{"q7#mZp2": 400, "q7#mZp2x": 201} {
		body := fmt.Sprintf(`{"username":"user%d","password":%q}`, want, password)
		if status, _ := apitest.Do(t, w.Public, "POST", "/v1/users", body); status != want {
			t.Errorf("%d characters = %d, want %d", len(password), status, want)
		}
	}
}

func TestGuessablePasswordsAreRefused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	firstListed, lastListed := "!@#$%^&*", "ятебялюблю"
	for password, want := range map[string]string{
		"password": "AUTH_PASSWORD_COMMON", "PassWord1": "AUTH_PASSWORD_COMMON",
		firstListed: "AUTH_PASSWORD_COMMON", lastListed: "AUTH_PASSWORD_COMMON",
		"Boat_Owner": "AUTH_PASSWORD_COMMON", "password for my boat": "",
	} {
		body := fmt.Sprintf(`{"username":"boat_owner","password":%q}`, password)
		if _, failure := apitest.Do(t, w.Public, "POST", "/v1/users", body); failure.Code != want {
			t.Errorf("%s = %q, want %q", password, failure.Code, want)
		}
	}
}
