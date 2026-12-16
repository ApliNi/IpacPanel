package api

import (
	"IpacPanel/controller/src/msg"
	web "IpacPanel/controller/src/web"
	"net/http"
)

// fail 在 err 非空时写出错误响应并返回 true, 便于写作 if fail(...) { return }.
func writeError(w http.ResponseWriter, status int, message string, err error) bool {
	if err == nil {
		return false
	}
	web.WriteAPIError(w, status, message, err)
	return true
}

func writeControllerUpdateSessionError(w http.ResponseWriter, err error) {
	switch err.Error() {
	case msg.UploadSessionNotFound:
		web.WriteAPIError(w, http.StatusNotFound, msg.UploadSessionNotFound, err)
	default:
		web.WriteAPIError(w, http.StatusForbidden, msg.UploadSessionForbidden, err)
	}
}
