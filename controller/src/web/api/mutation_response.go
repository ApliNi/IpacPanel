package api

import (
	"IpacPanel/controller/src/msg"
	web "IpacPanel/controller/src/web"

	cfg "IpacPanel/controller/src/config"

	"errors"
	"log"
	"net/http"
	"strings"
)

type mutationResponseMeta struct {
	RuntimeSynced bool                           `json:"runtime_synced"`
	Results       []cfg.MutationPostCommitResult `json:"results,omitempty"`
}

type mutationErrorResponse struct {
	Error    string               `json:"error"`
	Mutation mutationResponseMeta `json:"mutation"`
}

// reportMutationResult 处理 mutation 提交后步骤, 运行时同步失败时写出错误响应并返回 false.
func reportMutationResult(w http.ResponseWriter, result cfg.MutationRunResult) bool {
	if result.RuntimeSynced {
		return true
	}
	writeMutationRuntimeSyncError(w, http.StatusInternalServerError, msg.ConfigSavedRuntimeSyncFailed, result)
	return false
}

func commitAndReport(w http.ResponseWriter, plan cfg.MutationPlan) bool {
	if err := cfg.CommitMutationPlan(plan); err != nil {
		web.WriteAPIError(w, http.StatusInternalServerError, msg.SaveConfigFailed, err)
		return false
	}
	return reportMutationResult(w, cfg.RunMutationPostCommit(plan))
}

func writeMutationRuntimeSyncError(w http.ResponseWriter, statusCode int, userMessage string, result cfg.MutationRunResult) {
	message := strings.TrimSpace(userMessage)
	web.MarkAPIError(w, statusCode, message, result.Error())

	results := make([]cfg.MutationPostCommitResult, 0, len(result.Results))
	for _, r := range result.Results {
		if r.Error != "" {
			log.Printf("mutation post-commit step %q failed: %s", r.Name, r.Error)
			r.Error = batchFailureReason(errors.New(r.Error))
		}
		results = append(results, r)
	}

	web.WriteJSONStatus(w, statusCode, mutationErrorResponse{
		Error: message,
		Mutation: mutationResponseMeta{
			RuntimeSynced: result.RuntimeSynced,
			Results:       results,
		},
	})
}
