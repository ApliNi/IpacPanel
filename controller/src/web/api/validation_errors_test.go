package api

import (
	"IpacPanel/controller/src/msg"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteErrorWritesOnlyOnFailure(t *testing.T) {
	recorder := httptest.NewRecorder()
	if writeError(recorder, http.StatusBadRequest, msg.FilePathInvalid, nil) {
		t.Fatal("writeError reported failure for nil error")
	}
	if recorder.Body.Len() != 0 || recorder.Code != http.StatusOK {
		t.Fatalf("unexpected response for nil error: status %d body %q", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	if !writeError(recorder, http.StatusBadRequest, msg.FilePathInvalid, errors.New("boom")) {
		t.Fatal("writeError did not report failure for non-nil error")
	}
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unexpected status: %d", recorder.Code)
	}
	var payload map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload["error"] != msg.FilePathInvalid {
		t.Fatalf("unexpected error message: %q", payload["error"])
	}
}
