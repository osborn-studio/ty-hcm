// 离职清除仅模拟上游核结结果，命令摘要、办结键和证据正文采用正式写方格式。
package purgefixture

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// Settlement 一条人工事项的核结输入，Version 为提交前的并发版。
type Settlement struct {
	Row     *ent.HcmPerFollowup // 办理前事项
	Member  int64               // 当时责任成员
	Binding int64               // 核定绑定
	Actor   string              // 责任自然人
	Proof   string              // 受控办结依据
}

// digest56 对照正式写方的原始 JSON 字节计算摘要。
func digest56(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// Command 绑定原案、原修订、事项、证据、业务版和提交前版本。
func (v Settlement) Command(t *testing.T, tx *ent.Tx) *ent.HcmCommandCreate {
	t.Helper()
	r := v.Row
	const action = "PER_FOLLOWUP_CLOSE"
	id := fmt.Sprint(r.ID)
	raw, err := json.Marshal([]any{action, r.TenantID, r.BookID, r.CaseID, r.ID, r.RevisionID, id, fmt.Sprint(r.Edition), fmt.Sprint(r.Version), v.Proof})
	if err != nil {
		t.Fatal(err)
	}
	actor := fmt.Sprintf("u:7:m:%d:b:%d", v.Member, v.Binding)
	return tx.HcmCommand.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetActionCode(action).SetActorKey(actor).
		SetObjectKey(fmt.Sprintf("case:%d", r.CaseID)).SetRequestKey("close-" + id).SetRequestDigest(digest56(raw)).
		SetTraceID("synthetic-close").SetOutcome("COMPLETED").SetResultRef(id)
}

// Evidence 按实际 MANUAL_CHECK 的 CLOSE 形态写本版办结依据，不造外部投递。
func (v Settlement) Evidence(t *testing.T, tx *ent.Tx, cmd int64) *ent.HcmPerEvidenceCreate {
	t.Helper()
	r := v.Row
	raw, err := json.Marshal(map[string]any{"action": "CLOSE", "proof": v.Proof, "edition": fmt.Sprint(r.Edition)})
	if err != nil {
		t.Fatal(err)
	}
	key := digest56([]byte(fmt.Sprintf("%d\x00%d\x00%s", r.ID, r.Edition, v.Proof)))
	event := digest56([]byte(fmt.Sprintf("%d/MANUAL_CHECK/%s", r.ID, key)))
	return tx.HcmPerEvidence.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetMemberID(v.Member).SetBindingID(v.Binding).
		SetActorKey(v.Actor).SetCommandID(cmd).SetRevisionID(r.RevisionID).SetEventKey(event).SetEdition(r.Edition).
		SetFollowupID(r.ID).SetProofKind("MANUAL_CHECK").SetProofKey(key).SetBasis(raw).SetDigest(digest56(raw))
}
