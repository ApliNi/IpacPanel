package web

import (
	"IpacPanel/controller/src/msg"
	"IpacPanel/controller/src/web/authz"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	cfg "IpacPanel/controller/src/config"
	process "IpacPanel/controller/src/process"
)

const defaultJSONBodyLimit int64 = 1 << 20

func writeInstanceNotFound(w http.ResponseWriter) {
	WriteAPIError(w, http.StatusNotFound, msg.InstanceNotFound, nil)
}

func WriteInstanceNameRequired(w http.ResponseWriter) {
	WriteAPIError(w, http.StatusBadRequest, msg.InstanceNameMissing, nil)
}

func MustUser(r *http.Request) *cfg.AuthUser {
	return authz.MustUser(r)
}

func requireInstance(w http.ResponseWriter, authedUser *cfg.AuthUser, name string, exact bool, needProcess bool) (*process.InstanceProcess, string, bool) {
	if name == "" {
		WriteInstanceNameRequired(w)
		return nil, "", false
	}
	principal, _ := authz.PrincipalFromAuthUser(authedUser)
	if !needProcess {
		accessibleName, err := authz.Authorizer.RequireAccessibleInstanceName(principal, name)
		if err != nil {
			writeInstanceNotFound(w)
			return nil, "", false
		}
		MarkRequestInstance(w, accessibleName)
		return nil, accessibleName, true
	}
	var sp *process.InstanceProcess
	var err error
	if exact {
		sp, err = authz.Authorizer.RequireInstanceProcessExact(principal, name)
	} else {
		sp, err = authz.Authorizer.RequireInstanceProcess(principal, name)
	}
	if err != nil {
		writeInstanceNotFound(w)
		return nil, "", false
	}
	MarkRequestInstance(w, name)
	return sp, name, true
}

func RequireAccessibleInstanceNameByName(w http.ResponseWriter, authedUser *cfg.AuthUser, instance string) (string, bool) {
	_, name, ok := requireInstance(w, authedUser, strings.TrimSpace(instance), false, false)
	return name, ok
}

func DecodeJSONBody(w http.ResponseWriter, r *http.Request, dst interface{}, limit int64) bool {
	if dst == nil {
		WriteAPIError(w, http.StatusBadRequest, msg.InvalidRequestBody, errors.New(msg.JSONDecodeDestinationNil))
		return false
	}
	if r == nil || r.Body == nil {
		WriteAPIError(w, http.StatusBadRequest, msg.InvalidRequestBody, errors.New(msg.RequestBodyNil))
		return false
	}
	if limit <= 0 {
		limit = defaultJSONBodyLimit
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		WriteAPIError(w, http.StatusBadRequest, msg.InvalidRequestBody, err)
		return false
	}
	var extra struct{}
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			err = errors.New(msg.RequestBodyMultipleJSONValues)
		}
		WriteAPIError(w, http.StatusBadRequest, msg.InvalidRequestBody, err)
		return false
	}
	return true
}

func RequireInstanceProcessFromQuery(w http.ResponseWriter, r *http.Request, authedUser *cfg.AuthUser) (*process.InstanceProcess, string, bool) {
	if r == nil || r.URL == nil {
		WriteInstanceNameRequired(w)
		return nil, "", false
	}
	return requireInstance(w, authedUser, strings.TrimSpace(r.URL.Query().Get("instance")), false, true)
}

func RequireInstanceProcessByName(w http.ResponseWriter, authedUser *cfg.AuthUser, name string) (*process.InstanceProcess, bool) {
	sp, _, ok := requireInstance(w, authedUser, strings.TrimSpace(name), false, true)
	return sp, ok
}

func RequireInstanceProcessByExactName(w http.ResponseWriter, authedUser *cfg.AuthUser, name string) (*process.InstanceProcess, bool) {
	sp, _, ok := requireInstance(w, authedUser, name, true, true)
	return sp, ok
}

type instanceControlRequest struct {
	Instance string `json:"instance"`
	Action   string `json:"action"`
}

func ParseInstanceControlParams(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	var req instanceControlRequest
	if !DecodeJSONBody(w, r, &req, 0) {
		return "", "", false
	}
	name := strings.TrimSpace(req.Instance)
	action := strings.TrimSpace(req.Action)
	if name == "" {
		WriteInstanceNameRequired(w)
		return "", "", false
	}
	if action == "" {
		WriteAPIError(w, http.StatusBadRequest, msg.ActionRequired, nil)
		return "", "", false
	}
	switch action {
	case "start", "stop", "kill", "restart":
	default:
		WriteAPIError(w, http.StatusBadRequest, msg.InvalidOperation, nil)
		return "", "", false
	}
	return name, action, true
}
