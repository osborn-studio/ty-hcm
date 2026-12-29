// 经办详情仅投影已退回给本人的受控说明。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"strings"
)

// ReviewReasons 使用与本人相同的说明绑定，记录实际经办人。
func (e SelfEntry) ReviewReasons(ctx context.Context, tx *ent.Tx, store SecretRepo, binding int64) (map[string]string, error) {
	texts, err := e.Reasons(ctx, tx, store)
	if err != nil {
		return nil, err
	}
	ids := map[int64]string{}
	for id := range texts {
		ids[id] = "REASON"
	}
	q := EntryUnsealQuery{Docket: e.Row}
	err = q.logReview(ctx, tx, ids, reviewReader{int64(store.Session.UserID), binding})
	if err != nil {
		return nil, err
	}
	return e.groupReasons(texts), nil
}

// groupReasons 不读取未退回的内部意见，按退回顺序拼接。
func (e SelfEntry) groupReasons(texts map[int64]string) map[string]string {
	out := map[string]string{}
	for key, item := range e.Form.Content.Returns {
		var lines []string
		for _, id := range append([]int64{item.Reason}, item.More...) {
			if texts[id] != "" {
				lines = append(lines, texts[id])
			}
		}
		if len(lines) > 0 {
			out[key] = strings.Join(lines, "\n")
		}
	}
	return out
}
