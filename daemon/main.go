package main

import (
	"IpacPanel/daemon/version"
	"IpacPanel/internal/appdir"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"sync/atomic"
	"syscall"
)

var (
	appBaseDir     string
	instanceMgr    *InstanceManager
	ipcDebug       atomic.Bool
	daemonStopping atomic.Bool
)

func isDaemonStopping() bool {
	return daemonStopping.Load()
}

func markDaemonStopping() {
	daemonStopping.Store(true)
}
func PrintVersion() {
	fmt.Printf("version:\n  role: daemon\n  version: %s\n  daemon_protocol: %d\n", version.Version, version.DaemonProtocol)
}

func main() {
	versionFlag := flag.Bool("version", false, "print version and exit")
	debugFlag := flag.Bool("debug", false, "print daemon-controller stdio IPC frames to daemon logs")
	flag.Parse()
	ipcDebug.Store(*debugFlag)

	if *versionFlag {
		PrintVersion()
		return
	}

	appBaseDir = appdir.Detect()
	initProcessLogger("D")

	log.Printf("IpacPanel Daemon v%s [protocol=%d]", version.Version, version.DaemonProtocol)
	if runtime.GOOS == "windows" {
		log.Printf("platform: windows")
	} else {
		log.Printf("platform: %s", runtime.GOOS)
	}
	log.Printf("base directory: %s", appBaseDir)

	controllerPath, err := findControllerBinary()
	if err != nil {
		fmt.Fprintf(os.Stderr, "find controller binary: %v\n", err)
		os.Exit(1)
	}
	log.Printf("controller binary: %s", controllerPath)

	instanceMgr = NewInstanceManager()

	server, err := NewIPCServer(instanceMgr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "start IPC server: %v\n", err)
		os.Exit(1)
	}
	defer server.Close()
	log.Printf("IPC server using controller stdio pipes")

	// 捕获退出信号, 清理所有实例进程与管理进程
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("received signal %v, shutting down...", sig)
		markDaemonStopping()
		shutdownAllInstances()
		shutdownController()
		os.Exit(0)
	}()

	if err := controllerLoop(controllerPath, server); err != nil {
		log.Printf("controller loop error, shutting down: %v", err)
		markDaemonStopping()
		shutdownAllInstances()
		shutdownController()
		os.Exit(1)
	}
}
