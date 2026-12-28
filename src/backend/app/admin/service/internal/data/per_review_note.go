// 逐项核验说明只在已锁原单内密封，调用方只拿到受控引用。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryReviewNote 一次逐项核验的说明密封上下文。
type EntryReviewNote struct {
	Store   SecretRepo        // 企业资料仓储
	Doc     *ent.HcmPerDocket // 已锁当前原单
	Command int64             // 本次核验命令
	Item    string            // 核验项目键
	Note    string            // 人工说明原文
}

// SealEntryReviewNote 按当前命令和字段用途密封说明，原文用毕即清除。
func SealEntryReviewNote(ctx context.Context, tx *ent.Tx, q EntryReviewNote) (int64, error) {
	text, ok := per.ProfileText(q.Note, 500)
	if tx == nil || q.Doc == nil || q.Command <= 0 || q.Item == "" || !ok {
		return 0, roles.ErrInvalid
	}
	raw, err := json.Marshal(struct {
		Reason string `json:"reason"` // 已核准的逐项说明
	}{text})
	if err != nil {
		return 0, errSecret
	}
	// 原文用毕即清除，只保留受控密文引用。
	defer clear(raw)
	ref, err := q.Store.Write(ctx, tx, SecretWrite{Use: entryUse(q.Doc, q.Command, "reason/"+q.Item), Item: "REASON", Plain: raw})
	if err != nil {
		return 0, roles.ErrConflict
	}
	return ref.ID, nil
}

// EntryDecisionDigest 复用企业核验凭据，避免说明以普通摘要进入请求重放依据。
func (k *SecretKeys) EntryDecisionDigest(raw []byte) (string, error) {
	if k == nil {
		return "", errSecret
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	return envelope.PhotoReviewDigest(k.versions["REASON"][k.active["REASON"]], raw)
}
