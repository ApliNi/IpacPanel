package ipc

import (
	"bytes"
	"testing"
)

func TestWriteAndReadInstanceStream(t *testing.T) {
	var buf bytes.Buffer
	conn := NewConn(&buf, &buf, nil)

	data := []byte("hello world")
	resp := Response{
		Type:     "o",
		Instance: "test-instance",
		Body:     data,
	}
	if err := conn.WriteInstanceOutputResponse(resp, true); err != nil {
		t.Fatalf("WriteInstanceOutputResponse failed: %v", err)
	}

	header, err := conn.ReadHeader()
	if err != nil {
		t.Fatalf("ReadHeader failed: %v", err)
	}
	if header.Type != FrameTypeInstanceOut {
		t.Fatalf("unexpected frame type: %d", header.Type)
	}

	instance, payload, err := conn.ReadInstancePayload(header.PayloadLen, nil, nil)
	if err != nil {
		t.Fatalf("ReadInstancePayload failed: %v", err)
	}
	if instance != "test-instance" {
		t.Fatalf("expected test-instance, got %s", instance)
	}
	if string(payload) != "hello world" {
		t.Fatalf("expected hello world, got %s", string(payload))
	}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) {
	return len(p), nil
}

func BenchmarkWriteInstanceOutputZeroAllocs(b *testing.B) {
	conn := NewConn(nil, discardWriter{}, nil)
	data := []byte("benchmark test output log data")
	instance := "bench-instance"

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		resp := Response{
			Type:     "o",
			Instance: instance,
			Body:     data,
		}
		if err := conn.WriteInstanceOutputResponse(resp, false); err != nil {
			b.Fatalf("WriteInstanceOutputResponse failed: %v", err)
		}
	}
}

func BenchmarkHeaderEncodeZeroAllocs(b *testing.B) {
	conn := NewConn(nil, discardWriter{}, nil)
	h := Header{
		Magic:      MagicByte,
		Type:       FrameTypeInstanceOut,
		PayloadLen: 128,
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		conn.writeHeaderBuf(h)
	}
}
func TestControlFrameRoundTrip(t *testing.T) {
	var fromClient, fromServer bytes.Buffer
	serverConn := NewConn(&fromClient, &fromServer, nil)
	clientConn := NewConn(&fromServer, &fromClient, nil)

	if err := clientConn.WriteControlRequest(&Request{Type: "list_instances", Instance: "demo"}); err != nil {
		t.Fatal(err)
	}
	req, err := serverConn.ReadRequest()
	if err != nil {
		t.Fatal(err)
	}
	if req.Type != "list_instances" || req.Instance != "demo" {
		t.Fatalf("unexpected request: %+v", req)
	}

	resp := NewResponse("ok", "demo", []byte("body"), "")
	if err := serverConn.WriteControlResponse(resp, true); err != nil {
		t.Fatal(err)
	}
	header, err := clientConn.ReadHeader()
	if err != nil {
		t.Fatal(err)
	}
	got, err := clientConn.ReadResponse(header.PayloadLen)
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != "ok" || got.Instance != "demo" || got.Error != "" || string(got.Body) != "body" {
		t.Fatalf("unexpected response: %+v body=%q", got, got.Body)
	}

	event := NewResponse("instance_exited", "demo", nil, "")
	if err := serverConn.WriteEvent(event, true); err != nil {
		t.Fatal(err)
	}
	header, err = clientConn.ReadHeader()
	if err != nil {
		t.Fatal(err)
	}
	gotEvent, err := clientConn.ReadResponse(header.PayloadLen)
	if err != nil {
		t.Fatal(err)
	}
	if gotEvent.Type != "instance_exited" {
		t.Fatalf("unexpected event: %+v", gotEvent)
	}

	var stdinWire bytes.Buffer
	stdinReader := NewConn(&stdinWire, nil, nil)
	stdinWriter := NewConn(nil, &stdinWire, nil)
	if err := stdinWriter.WriteInstanceInput("demo", []byte("ls\n")); err != nil {
		t.Fatal(err)
	}
	stdinReq, err := stdinReader.ReadRequest()
	if err != nil {
		t.Fatal(err)
	}
	if stdinReq.Type != RequestInputStdin || stdinReq.Instance != "demo" || string(stdinReq.Body) != "ls\n" || stdinReq.BodyLen != 3 {
		t.Fatalf("unexpected stdin request: %+v body=%q", stdinReq, stdinReq.Body)
	}
}
