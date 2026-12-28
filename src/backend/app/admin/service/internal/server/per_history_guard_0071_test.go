// 直接从隔离测试模式写数据库，确认正式入口以外也不能挪用整段退占许可。
package server_test

import (
	"database/sql"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// rejectHistory71 每次都让延迟约束真正执行，失败后回滚，再核查没有写入。
func rejectHistory71(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	result, err := tx.ExecContext(t.Context(), statement, args...)
	if err == nil {
		n, e := result.RowsAffected()
		require.NoError(t, e)
		require.EqualValues(t, 1, n)
		_, err = tx.ExecContext(t.Context(), "SET CONSTRAINTS ALL IMMEDIATE")
	}
	var pg *pq.Error
	require.ErrorAs(t, err, &pg)
	require.Equal(t, pq.ErrorCode("23514"), pg.Code)
}

// beforeReturn71 真实申请尚未获批，不能用它、另一张已经办成的单或无凭据的改动退占。
func (a *formalMove7) beforeReturn71(t *testing.T, sent object, old *ent.HcmPerSeat) {
	db, _ := guardDB14(t, a.fixture)
	rev := a.lockDocket45(t, sent["caseId"].(string)).RevisionID
	before := a.history71(t)
	const mark = "UPDATE hcm_per_seat SET version=version+1,superseded_by=$2 WHERE id=$1"
	rejectHistory71(t, db, mark, old.ID, rev)
	rejectHistory71(t, db, mark, old.ID, a.job.RevisionID)
	rejectHistory71(t, db, "UPDATE hcm_per_segment SET seat_exempt=true,version=version+1 WHERE id=$1", *old.SegmentID)
	// 已释放的历史不能再用整段退占；释放和非法替代一并回滚。
	rejectHistory71(t, db, `WITH released AS (UPDATE hcm_per_seat SET state='RELEASED',release_ref='test',
 released_at=now(),version=version+1 WHERE id=$1 RETURNING segment_id)
 UPDATE hcm_per_segment SET seat_exempt=true,exempt_ref=(SELECT min(id) FROM hcm_per_secret WHERE item='EXEMPT_REASON'),version=version+1 WHERE id=(SELECT segment_id FROM released)`, old.ID)
	require.True(t, before == a.history71(t))
}

// afterReturn71 独立核准后原片和原岗仍不可被二次退占或改挂。
func (a *formalMove7) afterReturn71(t *testing.T, db *sql.DB, old *ent.HcmPerSeat) {
	t.Helper()
	prior := a.db.Client.HcmPerSeat.GetX(a.ctx, old.ID)
	require.Equal(t, old.Version+1, prior.Version)
	const mark = "UPDATE hcm_per_seat SET version=version+1,superseded_by=$2 WHERE id=$1"
	rejectHistory71(t, db, mark, old.ID, *prior.SupersededBy)
	rejectHistory71(t, db, mark, a.seat44(t, a.segment7("PRIMARY").ID).ID, *prior.SupersededBy)
	// 改挂到另一工作、另一岗位、改为支援、撤回原批准原因及越出交集都不得成功。
	for name, stmt := range map[string]string{
		"其他工作": "UPDATE hcm_per_segment SET employment_id=(SELECT employment_id FROM hcm_per_segment WHERE id=$2) WHERE id=$1",
		"其他岗位": "UPDATE hcm_per_segment SET position_key='other' WHERE id=$1 AND id<>$2",
		"支援":   "UPDATE hcm_per_segment SET kind='SECONDMENT',parent_id=(SELECT id FROM hcm_per_segment p WHERE p.employment_id=hcm_per_segment.employment_id AND p.kind='PRIMARY') WHERE id=$1 AND id<>$2",
		"替换凭据": "UPDATE hcm_per_segment SET exempt_ref=(SELECT min(id) FROM hcm_per_secret WHERE item<>'EXEMPT_REASON') WHERE id=$1 AND id<>$2",
		"不重叠":  "UPDATE hcm_per_segment SET valid_from=valid_from-10,valid_until=valid_until-10 WHERE id=$1 AND id<>$2",
	} {
		t.Run(name, func(t *testing.T) { rejectHistory71(t, db, stmt, *old.SegmentID, a.primary) })
	}
}

// TestPER0071ReturnLocked 送审批准都正常，直接在生效事务写入交集锁，延迟保护必须使退占回滚。
func TestPER0071ReturnLocked(t *testing.T) {
	a := occupiedHistory71(t)
	part := a.segment7("PART_TIME")
	sent := a.send7(t, relationChange46, a.exempt71(1))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 原锁在变更日前结束；注入的直写只发生在服务已做完最后一次核对之后。
	a.lockEnd45(t, sent["caseId"].(string), a.date7(0))
	db, _ := guardDB14(t, a.fixture)
	_, err := db.ExecContext(a.ctx, lockReturn71)
	require.NoError(t, err)
	old := a.seat44(t, part.ID)
	out := approvalConfirm(t, a.officer, entryAction(ready, "DISPATCH"))
	require.Equal(t, "CHECKING", out["execution"])
	var seen bool
	require.NoError(t, db.QueryRowContext(a.ctx, "SELECT is_called FROM witnessed_lock71").Scan(&seen))
	require.True(t, seen)
	require.False(t, a.segment7("PART_TIME").SeatExempt)
	require.Nil(t, a.db.Client.HcmPerSeat.GetX(a.ctx, old.ID).SupersededBy)
	require.Equal(t, []int{1, 1, 0}, a.used71(t, old))
}

// lockReturn71 仅本例的独立模式安装；序列回滚后仍能证明锁已实际插入。
const lockReturn71 = `
CREATE SEQUENCE witnessed_lock71;
CREATE FUNCTION insert_lock71() RETURNS trigger LANGUAGE plpgsql AS $body$
BEGIN
 INSERT INTO hcm_per_period_lock(tenant_id,book_id,company_key,business_code,policy_id,activated_at,proof_key,valid_from,valid_until)
 SELECT tenant_id,book_id,company_key,business_code,policy_id,activated_at,proof_key,valid_from+2,valid_until+2
 FROM hcm_per_period_lock WHERE business_code='MOVE';
 IF FOUND THEN PERFORM nextval('witnessed_lock71'); END IF;
 RETURN NEW;
END
$body$;
CREATE TRIGGER inject_lock71 AFTER INSERT ON hcm_per_effect FOR EACH ROW
 WHEN (NEW.source_kind='RELATION') EXECUTE FUNCTION insert_lock71();`
