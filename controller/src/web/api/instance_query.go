package api

import (
	web "IpacPanel/controller/src/web"

	cfg "IpacPanel/controller/src/config"

	"net/http"
)

type instanceGetRequest struct {
	Instance string `json:"instance"`
}

func HandleApiInstanceGet(w http.ResponseWriter, r *http.Request) {
	var req instanceGetRequest
	if !web.DecodeJSONBody(w, r, &req, 0) {
		return
	}
	authedUser := web.MustUser(r)
	sp, ok := web.RequireInstanceProcessByName(w, authedUser, req.Instance)
	if !ok {
		return
	}

	status := sp.StatusProjection()
	ins := sp.InstanceSnapshot()
	web.WriteOK(w, instanceDetailResponse{
		instanceListItem:         newInstanceListItem(status),
		Path:                     ins.Path,
		Command:                  ins.Command,
		AccessLinks:              ins.AccessLinks,
		Notes:                    ins.Notes,
		Terminal:                 cfg.NormalizeTerminalMode(ins.Terminal),
		ActiveTerminal:           status.ActiveTerminal,
		InputEncoding:            ins.InputEncoding,
		OutputEncoding:           ins.OutputEncoding,
		StopCommand:              ins.StopCommand,
		CleanupCommand:           ins.CleanupCommand,
		AutoStart:                ins.AutoStart,
		StartPriority:            ins.StartPriority,
		AutoRestart:              ins.AutoRestart,
		RestartInterval:          ins.RestartInterval,
		Tasks:                    append([]cfg.Task(nil), ins.Tasks...),
		HistorySize:              cfg.GetHistoryLimit(),
		InstanceUpdateStagingDir: cfg.GetInstanceUpdateStagingDir(),
	})
}
