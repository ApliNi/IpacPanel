package authz

import (
	"net/http"
	"strings"
	"unicode"

	cfg "IpacPanel/controller/src/config"
)

var (
	Sessions   = NewMemorySessionStore()
	Origins    = NewOriginResolver()
	Cookies    = NewCookieManager(Origins)
	CSRF       = NewCSRFValidator(Cookies)
	Authorizer = &authorizer{}
)

func NewGuardConfig(policy RoutePolicy, errorWriter ErrorWriter, userMarker UserMarker) GuardConfig {
	return GuardConfig{
		Policy:         policy,
		SessionStore:   Sessions,
		CookieManager:  Cookies,
		CSRFValidator:  CSRF,
		OriginResolver: Origins,
		ErrorWriter:    errorWriter,
		UserMarker:     userMarker,
	}
}

func CurrentAuthUser(r *http.Request) (*cfg.AuthUser, bool) {
	username, ok := UsernameFromRequest(r)
	if !ok {
		return nil, false
	}
	return AuthUserByUsername(username)
}

func CanAccessInstance(user *cfg.AuthUser, instanceName string) bool {
	principal, ok := PrincipalFromAuthUser(user)
	if !ok {
		return false
	}
	return Authorizer.CanAccessInstance(principal, instanceName)
}

func MustUser(r *http.Request) *cfg.AuthUser {
	user, ok := CurrentAuthUser(r)
	if !ok {
		panic("authz: authenticated user missing from request context")
	}
	return user
}

func AuthUserByUsername(username string) (*cfg.AuthUser, bool) {
	cfg.ManagerMu.RLock()
	user, ok := FindAuthUserLocked(username)
	cfg.ManagerMu.RUnlock()
	if !ok || user == nil || user.Perm == 0 {
		return nil, false
	}
	return user, true
}

func FindAuthUserLocked(username string) (*cfg.AuthUser, bool) {
	for i := range cfg.CurrentConfig.Auth {
		if cfg.CurrentConfig.Auth[i].User == username {
			return cfg.CloneAuthUser(&cfg.CurrentConfig.Auth[i]), true
		}
	}
	return nil, false
}

func NormalizeUsername(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	if strings.IndexFunc(u, unicode.IsSpace) >= 0 {
		return ""
	}
	return u
}
