// 各受影响节点产生目录版本，企业审计另保留对应的组织批准编号。
package orgactivation

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// record 用原办理人标识追溯到生效审批，不把触发读取的人登记为审批人。
func (b *batch) record(items []change, guard int64) error {
	changes := make([]*ent.DirectoryChangeCreate, 0, len(items))
	events := make([]*ent.HcmEventCreate, 0, len(items))
	for _, item := range items {
		raw, err := json.Marshal(map[string]any{"approval": item.source.ApprovalID, "version": item.source.ID,
			"effective": item.source.EffectiveAt, "sourceOrg": item.source.OrgID, "object": item.node.ID, "applied": b.At})
		if err != nil {
			return err
		}
		changes = append(changes, b.directoryRecord(item, raw))
		events = append(events, b.event(item, raw, guard))
	}
	// 使用同一事务批量写入，避免逐组织重复受理。
	if err := b.tx.DirectoryChange.CreateBulk(changes...).Exec(b.ctx); err != nil {
		return err
	}
	return b.tx.HcmEvent.CreateBulk(events...).Exec(b.ctx)
}

// directoryRecord 目录版本以受影响节点为粒度，原审批号与版本同时绑定在摘要中。
func (b *batch) directoryRecord(c change, raw []byte) *ent.DirectoryChangeCreate {
	key := fmt.Sprintf("org-activate-%d-%d", c.source.ID, c.node.ID)
	return b.tx.DirectoryChange.Create().SetTenantID(b.TenantID).SetActorID(uint32(c.source.ActorID)).
		SetObjectID(c.node.ID).SetResource("org").SetAction("activate").SetCreatedAt(b.At).
		SetRequestKey(key).SetDigest(fmt.Sprintf("%x", sha256.Sum256(raw)))
}

// event 组织投影在企业层生效，不凭当前读取者推断账套归属。
func (b *batch) event(c change, raw []byte, guard int64) *ent.HcmEventCreate {
	return b.tx.HcmEvent.Create().SetTenantID(int64(b.TenantID)).SetActorKey(fmt.Sprintf("account:%d", c.source.ActorID)).
		SetTraceID(rand.Text()).SetEventCode("ORG_ACTIVATED").SetObjectKey(fmt.Sprintf("org:%d", c.node.ID)).
		SetPreviousVersion(guard - 1).SetNewVersion(guard).SetOutcome("COMPLETED").SetDetails(raw)
}
