package config

import (
	"IpacPanel/controller/src/msg"
	"errors"
	"fmt"
	"strings"
)

// MutationPostCommitStep 是配置落盘后需要执行的运行时同步步骤.
// 步骤失败不回滚已写入的配置, 而是通过 MutationRunResult 报告给客户端.
type MutationPostCommitStep struct {
	Name string
	Run  func() error
}

type MutationPostCommitResult struct {
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type MutationRunResult struct {
	RuntimeSynced bool                       `json:"runtime_synced"`
	Results       []MutationPostCommitResult `json:"results,omitempty"`
}

type MutationPlan struct {
	NextCfg    Config
	Publish    func()
	PostCommit []MutationPostCommitStep
}

// AddPostCommit 登记一个在配置落盘后执行的运行时同步步骤; run 为 nil 时忽略.
func (p *MutationPlan) AddPostCommit(name string, run func() error) {
	if run == nil {
		return
	}
	p.PostCommit = append(p.PostCommit, MutationPostCommitStep{Name: name, Run: run})
}

func PublishCurrentConfig(next Config) func() {
	return func() {
		ManagerMu.Lock()
		CurrentConfig = next
		ManagerMu.Unlock()
	}
}

func CommitMutationPlan(plan MutationPlan) error {
	if err := SaveConfigSnapshot(plan.NextCfg); err != nil {
		return err
	}
	if plan.Publish != nil {
		plan.Publish()
	}
	return nil
}

func RunMutationPostCommit(plan MutationPlan) MutationRunResult {
	result := MutationRunResult{RuntimeSynced: true}
	if len(plan.PostCommit) == 0 {
		return result
	}
	result.Results = make([]MutationPostCommitResult, 0, len(plan.PostCommit))
	for _, step := range plan.PostCommit {
		if step.Run == nil {
			continue
		}
		name := strings.TrimSpace(step.Name)
		stepResult := MutationPostCommitResult{Name: name, OK: true}
		if err := step.Run(); err != nil {
			stepResult.OK = false
			if name == "" {
				stepResult.Error = err.Error()
			} else {
				stepResult.Error = fmt.Sprintf("%s: %v", name, err)
			}
			result.RuntimeSynced = false
		}
		result.Results = append(result.Results, stepResult)
	}
	return result
}

func (r MutationRunResult) Error() error {
	if r.RuntimeSynced {
		return nil
	}
	errParts := make([]string, 0, len(r.Results))
	for _, item := range r.Results {
		if item.OK {
			continue
		}
		message := strings.TrimSpace(item.Error)
		if message == "" {
			message = strings.TrimSpace(item.Name)
		}
		if message == "" {
			message = msg.RuntimeSyncFailed
		}
		errParts = append(errParts, message)
	}
	if len(errParts) == 0 {
		return errors.New(msg.RuntimeSyncFailed)
	}
	return errors.New(strings.Join(errParts, "; "))
}
