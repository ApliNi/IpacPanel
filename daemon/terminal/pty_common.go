package terminal

import (
	"log"
	"os"
	"strings"
	"sync"
)

const (
	defaultPTYCols uint16 = 80
	defaultPTYRows uint16 = 24
)

func defaultTerminalEnv(env []string, caseInsensitive bool) []string {
	if env == nil {
		env = os.Environ()
	}
	values := append([]string(nil), env...)
	values = appendEnvIfMissing(values, "TERM", "xterm-256color", caseInsensitive)
	values = appendEnvIfMissing(values, "LANG", "C.UTF-8", caseInsensitive)
	values = appendEnvIfMissing(values, "LC_CTYPE", "C.UTF-8", caseInsensitive)
	return values
}

func appendEnvIfMissing(env []string, key string, value string, caseInsensitive bool) []string {
	for _, item := range env {
		name, _, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		if name == key || (caseInsensitive && strings.EqualFold(name, key)) {
			return env
		}
	}
	return append(env, key+"="+value)
}

func normalizePTYSize(cols uint16, rows uint16) (uint16, uint16) {
	if cols == 0 {
		cols = defaultPTYCols
	}
	if rows == 0 {
		rows = defaultPTYRows
	}
	return cols, rows
}

// beginOnce 标记一次性命名操作已执行, 返回 false 表示此前已执行过.
func beginOnce(mu *sync.Mutex, called *bool) bool {
	mu.Lock()
	defer mu.Unlock()
	if *called {
		return false
	}
	*called = true
	return true
}

// onceCalled 报告一次性命名操作是否已执行.
func onceCalled(mu *sync.Mutex, called *bool) bool {
	mu.Lock()
	defer mu.Unlock()
	return *called
}

// CleanupProcessTree 在主等待结果产生后做尽力而为的残留清理.
// 清理错误不并入等待结果, 以便调用方区分进程退出与残留清理失败.
func (p *Proxy) CleanupProcessTree() {
	if p == nil || p.processTree == nil {
		return
	}
	if err := p.processTree.CloseAndKillResidual(); err != nil {
		log.Printf("proxy best-effort residual process tree cleanup error: %v", err)
	}
}
