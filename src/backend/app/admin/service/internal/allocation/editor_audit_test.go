// 同批两角色的业务命令、回执和原分配引用必须可核对。
package allocation

import (
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
)

// TestEditorAudit 批量办理和撤销同事务记录角色事件，不额外增加企业版本。
func TestEditorAudit(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	inputs := f.inputs()
	if _, _, err := ApplyEditor(f.ctx, tx, f.q, inputs); err != nil {
		t.Fatal(err)
	}
	before := f.checkEvents(tx, "batch-request")
	// 在同一外层事务内检验下一次改配，原编号必须可追溯。
	f.q.NewIdentity = false
	f.q.At = f.q.At.Add(time.Second)
	inputs[0].Action, inputs[0].Until, inputs[0].Choices = "REVOKE", "", nil
	inputs[0].RequestKey, inputs[1].RequestKey = "next-request", "next-request"
	if _, _, err := ApplyEditor(f.ctx, tx, f.q, inputs); err != nil {
		t.Fatal(err)
	}
	after := f.checkEvents(tx, "next-request")
	f.checkReplaced(before, after)
}

// checkEvents 两个角色在同一个操作键下各有一条完整记录。
func (f *editorFixture) checkEvents(tx *ent.Tx, key string) map[uint32]history {
	f.t.Helper()
	cmds := tx.HcmCommand.Query().Where(hcmcommand.RequestKey(key)).AllX(f.ctx)
	if len(cmds) != 2 || cmds[0].ObjectKey == cmds[1].ObjectKey {
		f.t.Fatal("缺少按角色区分的批次命令")
	}
	events := tx.HcmEvent.Query().Where(hcmevent.CommandIDIn(cmds[0].ID, cmds[1].ID)).AllX(f.ctx)
	if len(events) != 2 {
		f.t.Fatal("缺少业务事件")
	}
	return f.reviewEvents(tx, key, events)
}

// reviewEvents 每一份回执均应绑定本次编辑的企业版本。
func (f *editorFixture) reviewEvents(tx *ent.Tx, key string, events []*ent.HcmEvent) map[uint32]history {
	f.t.Helper()
	// 总版本由外层统一递增。
	if tx.HcmTenantGuard.GetX(f.ctx, int64(f.q.Actor.TenantID)).Version != f.q.Guard {
		f.t.Fatal("子项不应修改企业版本")
	}
	out := make(map[uint32]history)
	for _, event := range events {
		h := f.readHistory(event, key)
		out[h.Input.RoleId] = h
	}
	if out[f.first].Result == nil || out[f.second].Result == nil {
		f.t.Fatal("角色与回执未一一对应")
	}
	return out
}

// readHistory 核对每个角色事件的版本与请求字段。
func (f *editorFixture) readHistory(e *ent.HcmEvent, key string) history {
	f.t.Helper()
	var h history
	if err := json.Unmarshal(e.Details, &h); err != nil {
		f.t.Fatal(err)
	}
	if h.Input == nil || h.Result == nil || h.Input.UserId != f.q.UserID || h.Input.RequestKey != key ||
		e.EventCode != "SCOPE_"+h.Input.Action || h.Result.Action != h.Input.Action || h.Result.GuardVersion != f.q.Guard+1 {
		f.t.Fatal("授权审计缺少原始依据或回执")
	}
	if e.PreviousVersion == nil || e.NewVersion == nil || *e.PreviousVersion != f.q.Guard || *e.NewVersion != f.q.Guard+1 {
		f.t.Fatal("批次版本不一致")
	}
	return h
}

// checkReplaced 撤销和重新分配正确回指原记录。
func (f *editorFixture) checkReplaced(before, after map[uint32]history) {
	f.t.Helper()
	for _, id := range []uint32{f.first, f.second} {
		old, next := before[id], after[id]
		if old.Result.RecordId <= 0 || len(next.Prior) != 1 || next.Prior[0] != old.Result.RecordId {
			f.t.Fatal("原分配记录不一致")
		}
	}
	if after[f.first].Result.RecordId != 0 || after[f.second].Result.RecordId <= 0 {
		f.t.Fatal("撤销或续配回执错误")
	}
}
