package web

import (
	"IpacPanel/controller/src/msg"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

const sseWriteTimeout = 10 * time.Second

type SSEWriter struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	flusher http.Flusher
}

func BeginSSE(w http.ResponseWriter) (*SSEWriter, bool) {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(sseWriteTimeout)); err != nil {
		WriteAPIError(w, http.StatusInternalServerError, msg.StreamingFlushUnsupported, err)
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, ok := w.(http.Flusher)
	if !ok {
		WriteAPIError(w, http.StatusInternalServerError, msg.StreamingUnsupported, fmt.Errorf(msg.ResponseWriterFlusherUnsupported))
		return nil, false
	}
	sse := &SSEWriter{w: w, flusher: flusher}
	if err := sse.SendComment(); err != nil {
		MarkAPIError(w, http.StatusInternalServerError, msg.SSEWriteFailed, err)
		return nil, false
	}
	return sse, true
}

func BeginSSELimited(w http.ResponseWriter, r *http.Request) (*SSEWriter, func(), bool) {
	release, ok := AcquireSSESlot(r)
	if !ok {
		WriteAPIError(w, http.StatusTooManyRequests, msg.TooManyStreams, nil)
		return nil, nil, false
	}
	sse, ok := BeginSSE(w)
	if !ok {
		release()
		return nil, nil, false
	}
	LogWebAccess(w, r, http.StatusOK)
	return sse, release, true
}

func (s *SSEWriter) SendEvent(eventName string, payload interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = http.NewResponseController(s.w).SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	if eventName == "" {
		eventName = "message"
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\n", eventName); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.w, "data: %s\n\n", string(data)); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}

func (s *SSEWriter) SendComment() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = http.NewResponseController(s.w).SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	if _, err := fmt.Fprint(s.w, ":\n\n"); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}
