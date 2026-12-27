// 逐项核验说明只在已锁原单内密封，调用方只拿到受控引用。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SealEntryReviewNote 按当前命令和字段用途密封说明，原文用毕即清除。
func SealEntryReviewNote(ctx context.Context, tx *ent.Tx, store SecretRepo, doc *ent.HcmPerDocket, command int64, item, note string) (int64, error) {
	text, ok := per.ProfileText(note, 500)
	if tx == nil || doc == nil || command <= 0 || item == "" || !ok {
		return 0, roles.ErrInvalid
	}
	raw, err := json.Marshal(struct {
		Reason string `json:"reason"` // 已核准的逐项说明
	}{text})
	if err != nil {
		return 0, errSecret
	}
	defer clear(raw)
	ref, err := store.Write(ctx, tx, SecretWrite{Use: entryUse(doc, command, "reason/"+item), Item: "REASON", Plain: raw})
	if err != nil {
		return 0, roles.ErrConflict
	}
	return ref.ID, nil
}
