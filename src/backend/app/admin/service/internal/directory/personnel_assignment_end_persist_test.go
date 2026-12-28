// 提前结束持久化必须批量更新，数据库错误原样返回，不能伪装成业务冲突。
package directory

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// endEnsure 数据库夹具失败立即终止。
func endEnsure(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// endTestDB 暴露同一单连接，供用例安装真实更新失败的数据库触发器。
func endTestDB(t *testing.T) (context.Context, *ent.Client, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	endEnsure(t, err)
	db.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { endEnsure(t, client.Close()) })
	return viewer.NewSystemViewerContext(t.Context()), client, db
}

// endTestChange 构造只连接当前事务的最小提前结束上下文。
func endTestChange(ctx context.Context, tx *ent.Tx, segment int64) *termChange {
	ws := &workSession{ctx: ctx, Editor: roles.Editor{Tx: tx, AccountSnapshot: roles.AccountSnapshot{Now: time.Now()}}}
	t := &approvalTicket{ticket: &ticket{workSession: ws, row: &ent.HcmRevision{ID: 1, TenantID: 1, BookID: 1}}}
	t.body.Term = &perstore.TermProof{Axis: endPartAxis}
	return &termChange{approvalTicket: t, q: perstore.Lookup{Tenant: 1, Book: 1}, segment: &ent.HcmPerSegment{ID: segment, Version: 1}}
}

// endTestError 断言错误是数据库原文而不是业务冲突。
func endTestError(t *testing.T, err error, token string) {
	t.Helper()
	if err == nil || errors.Is(err, ErrConflict) || token != "" && !strings.Contains(err.Error(), token) {
		t.Fatal("系统错误被伪装或丢失", err)
	}
}

// endSegmentFailure45 回滚事务后关段失败必须返回原始数据库错误。
func endSegmentFailure45(t *testing.T, ctx context.Context, client *ent.Client) {
	t.Helper()
	tx, err := client.Tx(ctx)
	endEnsure(t, err)
	endEnsure(t, tx.Rollback())
	v := endTestChange(ctx, tx, 1)
	endTestError(t, v.closeEndSegment(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), &changeBatch{}), "")
}

// endBasisFailure45 依据更新触发器报错时不能伪装成业务冲突。
func endBasisFailure45(t *testing.T, ctx context.Context, client *ent.Client, db *sql.DB) {
	t.Helper()
	row := client.HcmPerBasis.Create().SetTenantID(1).SetValidFrom(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)).
		SetOriginBookID(1).SetRevisionID(1).SetSegmentID(1).SetKind("ORG").SetSourceKey("basis").SetObjectKey("org").
		SetSourceVersion(1).SetEvidence("proof").SetFacts(jsontext.Value("{}")).SetDigest("digest").SaveX(ctx)
	_, err := db.ExecContext(ctx, `CREATE TRIGGER fail_basis BEFORE UPDATE ON hcm_per_basis BEGIN SELECT RAISE(ABORT, 'basis-system-error'); END`)
	endEnsure(t, err)
	tx, err := client.Tx(ctx)
	endEnsure(t, err)
	defer func() { _ = tx.Rollback() }()
	v := endTestChange(ctx, tx, row.SegmentID)
	endTestError(t, v.closeEndBasis(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), &changeBatch{}), "basis-system-error")
}

// endSeatFailure45 实占更新触发器报错时不能伪装成业务冲突。
func endSeatFailure45(t *testing.T, ctx context.Context, client *ent.Client, db *sql.DB) {
	t.Helper()
	seat := client.HcmPerSeat.Create().SetTenantID(1).SetValidFrom(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)).
		SetOriginBookID(1).SetRevisionID(1).SetVersion(1).SetSegmentNo("seg").SetQuotaKey("q").SetUnitKey("u").
		SetOccupancyKey("occ").SetShareKey("share").SetAmount("1").SetState("USED").SetSegmentID(1).SetSliceNo(1).SaveX(ctx)
	_, err := db.ExecContext(ctx, `CREATE TRIGGER fail_seat BEFORE UPDATE ON hcm_per_seat BEGIN SELECT RAISE(ABORT, 'seat-system-error'); END`)
	endEnsure(t, err)
	tx, err := client.Tx(ctx)
	endEnsure(t, err)
	defer func() { _ = tx.Rollback() }()
	v := endTestChange(ctx, tx, *seat.SegmentID)
	v.end = &endFacts{plan: per.AdditionalEndPlan{Release: []per.SeatPart{{Quota: "q", Unit: 1,
		Period: orgfacts.Period{From: "2026-12-01", Until: "2026-12-02"}}}}}
	endTestError(t, v.releaseEndSeats(time.Time{}, &changeBatch{}), "seat-system-error")
}

// TestPER0045EndPersistenceSystemError 三类持久化失败都保留原始数据库错误。
func TestPER0045EndPersistenceSystemError(t *testing.T) {
	ctx, client, db := endTestDB(t)
	// 三类失败分别由回滚事务或数据库更新触发器产生。
	t.Run("segment", func(t *testing.T) { endSegmentFailure45(t, ctx, client) })
	t.Run("basis", func(t *testing.T) { endBasisFailure45(t, ctx, client, db) })
	t.Run("seat", func(t *testing.T) { endSeatFailure45(t, ctx, client, db) })
}

// endSubmitFailure45 提交装载遇回滚事务时必须保留原始数据库错误。
func endSubmitFailure45(t *testing.T, ctx context.Context, client *ent.Client) {
	t.Helper()
	tx, err := client.Tx(ctx)
	endEnsure(t, err)
	endEnsure(t, tx.Rollback())
	v := endTestChange(ctx, tx, 1)
	ticket := v.approvalTicket
	ticket.team.Book = &ent.HcmBook{TimeZone: "UTC"}
	ticket.Actor = roles.Actor{TenantID: 1, BookID: 1}
	day := "2026-12-02"
	ticket.body.Data = &api.PersonnelDraftData{ArrivalDate: &day}
	ticket.body.Version, ticket.body.Key, ticket.body.Store = "1", "end-key", "1"
	ticket.body.Term.Day, ticket.body.Term.Job, ticket.body.Term.Segment = day, "job", "seg"
	endTestError(t, ticket.submitEnd(), "sql:")
}

// endDispatchFailure45 派出读取遇回滚事务时不能转成业务冲突。
func endDispatchFailure45(t *testing.T, ctx context.Context, client *ent.Client) {
	t.Helper()
	tx, err := client.Tx(ctx)
	endEnsure(t, err)
	endEnsure(t, tx.Rollback())
	v := endTestChange(ctx, tx, 1)
	v.proof.Company, v.proof.Day, v.proof.Segment = "co", "2026-12-02", "seg"
	v.subject = "subject"
	v.job = &ent.HcmPerEmployment{ID: 1, PersonID: 1}
	v.segment = &ent.HcmPerSegment{ID: 1}
	_, _, err = v.endEvidence("2026-12-03")
	endTestError(t, err, "sql:")
}

// endTargetFailure45 目标段权限预检遇回滚事务时不得伪装成无权。
func endTargetFailure45(t *testing.T, ctx context.Context, client *ent.Client) {
	t.Helper()
	tx, err := client.Tx(ctx)
	endEnsure(t, err)
	endEnsure(t, tx.Rollback())
	v := endTestChange(ctx, tx, 1)
	v.body.Term.Job, v.body.Term.Segment = "job", "seg"
	site, ok := v.endTargetSite()
	if ok || site != nil {
		t.Fatal("故障事务返回了目标门店")
	}
	endTestError(t, v.endErr, "sql:")
}

// TestPER0045EndReadSystemError 提交装载、派出读取和目标段预检均保留原始系统错误。
func TestPER0045EndReadSystemError(t *testing.T) {
	ctx, client, _ := endTestDB(t)
	t.Run("submit", func(t *testing.T) { endSubmitFailure45(t, ctx, client) })
	t.Run("dispatch", func(t *testing.T) { endDispatchFailure45(t, ctx, client) })
	t.Run("target", func(t *testing.T) { endTargetFailure45(t, ctx, client) })
}
