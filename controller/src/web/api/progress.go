package api

import (
	"context"
	"errors"
	"time"

	web "IpacPanel/controller/src/web"
	"IpacPanel/controller/src/web/authz"
)

const (
	sseProgressThrottleInterval = 150 * time.Millisecond
	sseKeepaliveInterval        = 15 * time.Second
)

// startSSEKeepalive 定期发送 SSE 注释以保持连接; 返回的函数用于停止后台协程.
func startSSEKeepalive(sse *web.SSEWriter, ctx context.Context, onError func(error)) func() {
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(sseKeepaliveInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := sse.SendComment(); err != nil {
					if onError != nil {
						onError(err)
					}
					return
				}
			case <-ctx.Done():
				return
			case <-stop:
				return
			}
		}
	}()
	return func() { close(stop) }
}

// errUserStreamInactive 表示流式任务进行期间用户已被禁用或删除, 需要中止任务.
var errUserStreamInactive = errors.New("user stream inactive")

// userStreamActive 报告用户名对应的用户当前是否仍有效 (未被禁用或删除).
func userStreamActive(username string) bool {
	_, ok := authz.AuthUserByUsername(username)
	return ok
}
