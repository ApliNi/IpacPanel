package api

import (
	"IpacPanel/controller/src/logbuf"
	"IpacPanel/controller/src/msg"
	web "IpacPanel/controller/src/web"
	"IpacPanel/controller/src/web/authz"
	"net/http"
	"strings"
)

type logGetRequest struct {
	BeforeSeq uint64   `json:"before_seq"`
	Limit     int      `json:"limit"`
	Instance  string   `json:"instance"`
	Levels    []string `json:"levels"`
}

type logGetResponse struct {
	Entries    []logbuf.Entry `json:"entries"`
	TotalCount int            `json:"total_count"`
	ErrorCount int            `json:"error_count"`
}

func HandleApiLogGet(w http.ResponseWriter, r *http.Request) {
	authedUser := web.MustUser(r)
	var req logGetRequest
	if !web.DecodeJSONBody(w, r, &req, 0) {
		return
	}

	filter := logbufVisibleFilter(authedUser)
	if instance := strings.TrimSpace(req.Instance); instance != "" {
		if !authz.CanAccessInstance(authedUser, instance) {
			web.WriteAPIError(w, http.StatusForbidden, msg.Forbidden, nil)
			return
		}
		// 指定实例查询时收窄到该实例; 可见性集合仍然生效.
		filter.Instance = instance
	}
	levelSet, err := logbuf.NormalizeLevelSet(req.Levels)
	if writeError(w, http.StatusBadRequest, msg.LogQueryFailed, err) {
		return
	}
	filter.Levels = levelSet

	entries, total, err := logbuf.Snapshot(req.BeforeSeq, req.Limit, filter)
	if err != nil {
		web.WriteAPIError(w, http.StatusBadRequest, err.Error(), err)
		return
	}
	web.WriteOK(w, logGetResponse{
		Entries:    entries,
		TotalCount: total,
		ErrorCount: logbuf.ErrorCount(filter),
	})
}

func HandleApiLogClear(w http.ResponseWriter, _ *http.Request) {
	count := logbuf.Clear()
	web.WriteOK(w, map[string]int{"cleared": count})
}
