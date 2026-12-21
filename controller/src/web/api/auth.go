package api

import (
	"IpacPanel/controller/src/msg"
	"IpacPanel/controller/src/web/authz"
	"errors"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	cfg "IpacPanel/controller/src/config"
	web "IpacPanel/controller/src/web"
)

// loginFailureDelay sleeps a random duration between 20-100ms before returning
// login failures, preventing timing attacks that could distinguish valid
// usernames, password correctness, or PoW validity by response latency.
func loginFailureDelay() {
	ms := 20 + rand.IntN(81) // [20, 100]
	time.Sleep(time.Duration(ms) * time.Millisecond)
}

type loginRequest struct {
	User string               `json:"user"`
	Pass string               `json:"pass"`
	Pow  *authz.LoginPowProof `json:"pow"`
}

func HandleApiAuthPow(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	challenge := authz.GetLoginPowChallenge()
	if challenge == nil {
		web.WriteOK(w, map[string]any{"enabled": false})
		return
	}
	web.WriteOK(w, challenge)
}

func HandleApiAuthLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req loginRequest
	if !web.DecodeJSONBody(w, r, &req, 0) {
		return
	}
	username := authz.NormalizeUsername(req.User)
	password := req.Pass
	if err := cfg.ValidateUserName(username); err != nil {
		loginFailureDelay()
		web.WriteAPIError(w, http.StatusBadRequest, err.Error(), err)
		return
	}
	if err := cfg.ValidateUserPassword(password); err != nil {
		loginFailureDelay()
		web.WriteAPIError(w, http.StatusBadRequest, err.Error(), err)
		return
	}
	if username == "" || strings.TrimSpace(password) == "" {
		loginFailureDelay()
		web.WriteAPIError(w, http.StatusBadRequest, msg.UsernameOrPasswordRequired, nil)
		return
	}
	if err := authz.ValidateLoginPow(r.Context(), username, password, req.Pow); err != nil {
		loginFailureDelay()
		switch err.Error() {
		case msg.PoWTimestampExpired:
			web.WriteAPIError(w, http.StatusBadRequest, msg.PoWTimestampExpired, err)
		case msg.PoWVerificationFailed:
			web.WriteAPIError(w, http.StatusBadRequest, msg.PoWVerificationFailed, err)
		default:
			web.WriteAPIError(w, http.StatusBadRequest, msg.PoWParamsInvalid, err)
		}
		return
	}

	cfg.ManagerMu.RLock()
	u, ok := authz.FindAuthUserLocked(username)
	cfg.ManagerMu.RUnlock()

	if !ok {
		cfg.VerifyDummyPassword(password)
		loginFailureDelay()
		web.WriteAPIError(w, http.StatusUnauthorized, msg.InvalidUsernameOrPassword, nil)
		return
	}
	if passValid := cfg.CheckPassword(u.Pass, password); !passValid || u.Perm == 0 {
		if !cfg.IsStoredPasswordHash(u.Pass) {
			cfg.VerifyDummyPassword(password)
		}
		loginFailureDelay()
		web.WriteAPIError(w, http.StatusUnauthorized, msg.InvalidUsernameOrPassword, nil)
		return
	}

	web.MarkRequestUser(w, username)

	token, err := authz.Sessions.GetOrCreateUserToken(username)
	if writeError(w, http.StatusInternalServerError, msg.GenerateTokenFailed, err) {
		return
	}
	csrfToken, err := authz.Cookies.EnsureCSRFCookie(w, r)
	if err != nil || csrfToken == "" {
		if err == nil {
			err = errors.New(msg.GeneratedCSRFTokenEmpty)
		}
		web.WriteAPIError(w, http.StatusInternalServerError, msg.GenerateCSRFTokenFailed, err)
		return
	}

	authz.Cookies.WriteAuthCookie(w, r, token)
	web.WriteOK(w, map[string]bool{"ok": true})
}

func HandleApiAuthLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	authedUser := web.MustUser(r)

	username := authedUser.User
	disconnectUserWS(username)
	authz.Cookies.ClearAuthCookie(w, r)
	authz.Cookies.ClearCSRFCookie(w, r)

	web.WriteOK(w, map[string]bool{"ok": true})
}

func HandleApiAuthReset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	authedUser := web.MustUser(r)

	username := authedUser.User
	_, err := authz.Sessions.ResetUserToken(username, "")
	if writeError(w, http.StatusInternalServerError, msg.GenerateTokenFailed, err) {
		return
	}

	disconnectUserWS(username)
	authz.Cookies.ClearAuthCookie(w, r)
	authz.Cookies.ClearCSRFCookie(w, r)

	web.WriteOK(w, map[string]bool{"ok": true})
}
