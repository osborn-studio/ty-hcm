// 仅有历史工作的无图候选从待办到详情和提交都按真实历史期间核权。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"testing"
	"time"
)

// oldArchive28 给正式启用的无图员工补充不可逆证件比对标记。
func oldArchive28(t *testing.T, x *formal0037, old *ent.HcmPerEmployment) {
	marker, err := x.store.Keys.DocumentMarker("CN_ID", []byte("11010519491231002X"))
	require.NoError(t, err)
	x.db.Client.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(old.OriginBookID).SetRevisionID(old.RevisionID).
		SetPersonID(old.PersonID).SetKind("VERIFIED").SetNamespace("CN_ID").SetSourceKey("verify").SetValueKey(marker).
		SetValidFrom(old.ValidFrom).SetProofRef(old.RelationProof).ExecX(x.ctx)
}

// TestPER0028HistoricalQueue 仅同名权限不能补历史名册权，补足后只显示获准交集。
func TestPER0028HistoricalQueue(t *testing.T) {
	x := openingNameEnv60(t)
	x.prepareApplicant0037(t, formalApplicant0037{Name: "合成上级"})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	end, from := endedArchive28(t, x)
	// 截止后在新业务日按最新在职范围重建候选组。
	approvalConfirm(t, v.reader, approvalAction(v.draft, "REDISPATCH"))
	// 没有历史名册权时不能取得同名详情。
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Empty(t, page.Items)
	perDirect(t, x.fixture, x.account, "roster")
	task := openSingleNameTask28(t, x)
	require.Len(t, task.GetRoster().GetHistory(), 1)
	require.Equal(t, end.Format(time.DateOnly), task.Roster.History[0].ValidUntil)
	require.NotEqual(t, from.Format(time.DateOnly), task.Roster.History[0].ValidFrom)
	verifyEntryArchive28(t, x, task)
}

// endedArchive28 按已批准的离职日截止历史工作和占用，业务日移至截止日。
func endedArchive28(t *testing.T, x *formal0037) (time.Time, time.Time) {
	old := x.db.Client.HcmPerEmployment.Query().OnlyX(x.ctx)
	end := old.ValidFrom.AddDate(0, 0, 1)
	from := end.AddDate(0, 0, -6)
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	// 同一事务更新主职与编制，保持时间约束。
	tx.HcmPerSeat.Update().SetValidUntil(end).AddVersion(1).SetState("RELEASED").SetReleaseRef("approved-exit").SetReleasedAt(time.Now()).ExecX(x.ctx)
	old = tx.HcmPerEmployment.UpdateOne(old).SetValidFrom(from).SetValidUntil(end).SaveX(x.ctx)
	tx.HcmPerSegment.Update().Where(s.EmploymentID(old.ID)).SetValidFrom(from).SetValidUntil(end).ExecX(x.ctx)
	require.NoError(t, tx.Commit())
	oldArchive28(t, x, old)
	midnight, err := time.ParseInLocation(time.DateOnly, end.Format(time.DateOnly), x.zone)
	require.NoError(t, err)
	x.offset.Store(int64(time.Until(midnight)))
	return end, from
}
