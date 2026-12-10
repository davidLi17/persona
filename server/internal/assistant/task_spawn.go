package assistant

import (
	"context"
	"encoding/json"
	"errors"
)

// Keep the old tool entry callable so existing task sessions receive an actionable refusal.
const workerTaskSpawnRefusal = "Worker 不能再派 Worker，请在本会话里自己做完；需要别的型号或另开一路，请用 report_to_supervisor 报告给主对话。" // i18n-ignore: exact local policy requested for Agent tool output

func (s *Service) taskSpawn(context.Context, string, string, json.RawMessage) (string, error) {
	return "", errors.New(workerTaskSpawnRefusal)
}
