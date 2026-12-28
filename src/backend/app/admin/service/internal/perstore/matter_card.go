// 原单阶段不能代表独立核卡进度，按本次锁内读出的修订与核对代次判断。
package perstore

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/flow"
)

// cardStages 每张当前修订按代次从新到旧排列。
type cardStages map[int64][]*ent.HcmPerReview

// loadCardStages 批量加载相关换卡，其他类型无需查询核对表。
func loadCardStages(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket) (cardStages, error) {
	var ids []int64
	for _, doc := range docs {
		if doc.Kind == "CARD" {
			ids = append(ids, doc.RevisionID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// 只认本企业当前修订，核对账套在原单处复验。
	rows, err := tx.HcmPerReview.Query().Where(r.TenantID(docs[0].TenantID), r.Kind("CARD"), r.RevisionIDIn(ids...)).Order(ent.Desc(r.FieldGeneration)).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	byRev := cardStages{}
	for _, row := range rows {
		byRev[row.RevisionID] = append(byRev[row.RevisionID], row)
	}
	return byRev, nil
}

// stage 没有核对记录只能是尚未冻结整卡的材料草稿，旧代不得仍占用。
func (cards cardStages) stage(doc *ent.HcmPerDocket, rev *ent.HcmRevision) (string, error) {
	rows := cards[doc.RevisionID]
	if len(rows) == 0 {
		var form struct{ Card string } // 送核才写入密封整卡定位
		if json.Unmarshal(rev.Payload, &form) != nil || form.Card != "" || rev.ApprovalState != "DRAFT" {
			return "", flow.ErrConflict
		}
		return "DRAFT", nil
	}
	// 同代重复、旧代未关或未识别的状态均不能让出占用。
	for i, row := range rows {
		if row.BookID != doc.BookID || row.Generation < 1 || (i > 0 && (rows[i-1].Generation <= row.Generation || !closedCard(row.State))) {
			return "", flow.ErrConflict
		}
	}
	return activeCardStage(rows[0].State)
}

// activeCardStage 只把待核及受阻的本代核对转换为在办。
func activeCardStage(state string) (string, error) {
	if closedCard(state) {
		return "CLOSED", nil
	}
	if state == "PENDING" || state == "BLOCKED" {
		return state, nil
	}
	return "", flow.ErrConflict
}

// closedCard 原申请失效、明确退回及通过才算结案。
func closedCard(state string) bool {
	return state == "INVALID" || state == "RETURNED" || state == "PASSED"
}
