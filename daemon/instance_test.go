package main

import (
	"IpacPanel/daemon/ipc"
	"IpacPanel/daemon/terminal"
	"os"
	"testing"
	"time"
)

func BenchmarkDaemonBufferPoolZeroAllocs(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		bufObj, buf := getDaemonOutputBuffer()
		if len(buf) == 0 {
			b.Fatal("empty buf")
		}
		resp := ipc.Response{
			Type:        "o",
			Instance:    "bench",
			Body:        buf[:100],
			ReleaseBuf:  bufObj,
			ReleasePool: &daemonOutputBufferPool,
		}
		resp.Release()
	}
}

func TestDaemonBufferPoolAcquireAndRelease(t *testing.T) {
	bufObj, buf := getDaemonOutputBuffer()
	if len(buf) != daemonOutputReadBufferSize {
		t.Fatalf("expected buffer size %d, got %d", daemonOutputReadBufferSize, len(buf))
	}
	resp := ipc.Response{
		Type:        "o",
		Instance:    "test",
		Body:        buf[:10],
		ReleaseBuf:  bufObj,
		ReleasePool: &daemonOutputBufferPool,
	}
	resp.Release()
	if resp.ReleaseBuf != nil || resp.ReleasePool != nil {
		t.Fatalf("expected release cleanup, got non-nil pointers")
	}
}

func TestWriteStdinDoesNotBlockOnIdleProcess(t *testing.T) {
	if os.Getenv("IPAC_TEST_STDIN_IDLE") == "1" {
		time.Sleep(30 * time.Second)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("IPAC_TEST_STDIN_IDLE", "1")
	proxy, err := terminal.Start("", []string{exe, "-test.run=^TestWriteStdinDoesNotBlockOnIdleProcess$"}, false, "UTF-8", "UTF-8", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = proxy.Kill()
		_ = proxy.Wait()
	}()
	ins := &DaemonInstance{
		Name:     "stdin-probe",
		Terminal: ipc.Terminal,
		State:    instanceRunning,
		Proxy:    proxy,
		proxySeq: 1,
	}

	start := time.Now()
	queueFull := false
	for range daemonInputQueueSize * 4 {
		err := ins.WriteStdin(make([]byte, 16*1024))
		if err == nil {
			continue
		}
		if err.Error() != daemonInputQueueFull {
			t.Fatalf("WriteStdin failed: %v", err)
		}
		queueFull = true
	}
	elapsed := time.Since(start)

	if elapsed > 2*time.Second {
		t.Fatalf("WriteStdin blocked for %v on a process that does not read stdin", elapsed)
	}
	if !queueFull {
		t.Fatal("input queue never saturated, queue-full path was not exercised")
	}
}
