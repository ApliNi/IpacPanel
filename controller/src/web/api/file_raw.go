package api

import (
	"IpacPanel/controller/src/instancefs"
	"IpacPanel/controller/src/msg"
	web "IpacPanel/controller/src/web"

	"fmt"
	"mime"
	"net/http"
	"path/filepath"
)

func HandleApiFileRaw(w http.ResponseWriter, r *http.Request) {
	authedUser := web.MustUser(r)
	sp, _, ok := web.RequireInstanceProcessFromQuery(w, r, authedUser)
	if !ok {
		return
	}

	fs, err := instancefs.NewFromProcess(sp)
	if writeError(w, http.StatusBadRequest, msg.FilePathInvalid, err) {
		return
	}
	targetSafePath, _, err := fs.ResolveRequiredExistingFile(r.URL.Query().Get("path"))
	if err != nil {
		writeRequiredFileAccessError(w, err)
		return
	}

	targetPath := targetSafePath.AbsPath()
	file, info, err := instancefs.OpenExistingFileSafe(fs.RootPath(), targetPath)
	if writeError(w, http.StatusBadRequest, msg.FilePathInvalid, err) {
		return
	}
	defer file.Close()

	// Raw file responses are always served as downloads.
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(targetPath)})
	if disposition == "" {
		disposition = fmt.Sprintf("attachment; filename=%q", filepath.Base(targetPath))
	}
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filepath.Base(targetPath), info.ModTime(), file)
}
