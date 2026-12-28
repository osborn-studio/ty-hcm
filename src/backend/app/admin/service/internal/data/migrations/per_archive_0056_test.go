// 用真实迁出、保护切换和保存期事务验证封存件不会永久滞留。
package migrations

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/testdata/purgefixture"
	"go-wind-admin/pkg/entgo/viewer"
)

// archiveTrial56 迁出和清除共用同一份合成原件及专库。
type archiveTrial56 struct {
	db      *sql.DB            // 保护库
	piece   PERPiece           // 已签发原件
	vault   *envelope.Envelope // 合成迁出验读设施
	file    archiveFile8       // 隔离目录
	repo    data.PurgeRepo     // 实际清除事务
	ref     data.SecretRef     // 封存定位
	journal archiveJournal56   // 独立按水位保存的迁出回执
	events  data.RestoreProof  // 已成功提交的测试事件
	fail    string             // 模拟清单落账失败
}

// moved56 从兼容库迁出，安装保护后才允许保存期任务接手。
func moved56(t *testing.T, raw []byte) *archiveTrial56 {
	t.Helper()
	a := &archiveTrial56{db: batchDB(t)}
	a.piece = fileRef8(t, a.db, raw)
	return a.transfer(t, raw)
}

// transfer 旧附件和含证件材料的原册共用同一受控迁出。
func (a *archiveTrial56) transfer(t *testing.T, raw []byte) *archiveTrial56 {
	t.Helper()
	a.file = legacyFile8(t, a.db, a.piece, raw)
	t.Setenv("PLAT_PER_MATERIAL_DIR", a.file.root)
	c, key := a.conversion(t)
	approval := signConversion8(t, c, key)
	a.configure(t, &approval)
	checkOK(t, c.Transfer(t.Context(), a.db, approval))
	requireMoved8(t, a.db, a.piece, a.file)
	checkOK(t, applyPERGuard(t.Context(), a.db))
	// 读取旧迁出程序实际写入的零代次。
	r := &a.ref
	const q = "SELECT tenant_id,id,uid,item,version FROM hcm_per_secret WHERE erase_state='SEALED' AND erase_epoch=0"
	checkOK(t, a.db.QueryRowContext(t.Context(), q).Scan(&r.Tenant, &r.ID, &r.UID, &r.Item, &r.Version))
	return a
}

// configure 使用同一组合成密钥和正式计期，仅模拟库外水位及回执写入。
func (a *archiveTrial56) configure(t *testing.T, approval *PERApproval) {
	t.Helper()
	k := envelope.EnvelopeKeys{Tenant: 1, Version: 3}
	rand.Read(k.SealKey[:])
	rand.Read(k.MatchKey[:])
	k.SealCheck, k.MatchCheck = k.Checks()
	vault, err := envelope.NewEnvelope(k)
	checkOK(t, err)
	approval.Vault = vault
	a.vault = vault
	ring, err := data.NewSecretKeys([]data.SecretKey{{Item: a.piece.Field, Keys: k}})
	checkOK(t, err)
	// 共享已由测试框架管理生命周期的专库连接。
	db := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, a.db)))
	a.repo = data.PurgeRepo{Journal: &a.journal, Inventory: purgefixture.Inventory{}, Store: data.SecretRepo{DB: db, Keys: ring}, Clock: data.RetentionRepo{}, Record: a.record,
		Guard: func(context.Context, *ent.Tx, per.PurgeKey) (per.PurgeScope, error) {
			return per.PurgeScope{Certificate: true, Verified: true, Locations: per.AllPurgeLocations}, nil
		}}
}

// record 验证只有成功封闭与清除事件能够提交。
func (a *archiveTrial56) record(ctx context.Context, tx *ent.Tx, event data.PurgeEvent) error {
	if a.fail == event.Stage {
		return errPERGate
	}
	// 迁出已封闭的唯一用途无新增撤权，实际流水只需一批。
	event.Part, event.Total, event.Through = 1, 1, int64(len(a.journal.events))+2
	if _, err := a.journal.Append(ctx, tx, event); err != nil {
		return err
	}
	// 分别保留两次原始事件用于签名清单。
	switch event.Stage {
	case "SEALED":
		a.events.Seal = event
	case "PURGED":
		a.events.Receipt = event
	default:
		return errPERGate
	}
	return nil
}

// expire 模拟原核准期限已过，不改代次、映射或密文。
func (a *archiveTrial56) expire(t *testing.T) {
	t.Helper()
	a.piece.Due = time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	const q = "UPDATE hcm_per_retention SET due_at=$1,from_at=$1::timestamptz-interval '1 day',closed_at=$1::timestamptz-interval '1 day' WHERE secret_id=$2"
	checkOK(t, execPER0004(t, a.db, q, a.piece.Due, a.ref.ID))
}

// TestPER0056Archive 到期的零代封存件应能按原用途升代，回执失败不得单独清掉映射。
func TestPER0056Archive(t *testing.T) {
	a := moved56(t, []byte("synthetic-old-photo"))
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.expire(t)
	k, err := a.repo.Seal(ctx, a.ref)
	checkOK(t, err)
	if k.Epoch != 1 || a.events.Seal.Key != k || len(a.events.Seal.Revoked) != 0 {
		t.Fatal("没有取得唯一清除代次或重复撤权")
	}
	// 回执写入失败，迁出和密文必须同时保持原状。
	a.fail = "PURGED"
	if _, err = a.repo.Prepare(ctx, k); err == nil {
		t.Fatal("清除事件失败仍提交")
	}
	requireMoved8(t, a.db, a.piece, a.file)
	a.fail = ""
	a.finish(t, k)
}

// finish 同代重试只清一次，映射、原件和用途均不再开放。
func (a *archiveTrial56) finish(t *testing.T, k per.PurgeKey) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	for range 2 {
		order, err := a.repo.Prepare(ctx, k)
		if err != nil || order.Action != per.PurgeDone || a.events.Receipt.Key != k || a.events.Receipt.Version != a.ref.Version+2 {
			t.Fatal("未完成原代清除", err)
		}
	}
	// 用数据库直接确认载体列置空且原用途不升版。
	const q = `SELECT m.state='CLEARED' AND s.erase_state='PURGED' AND s.cipher IS NULL AND s.erase_epoch=1
 AND s.purged_at IS NOT NULL AND u.state='CLOSED' AND u.version=1 AND m.original_digest=s.digest
 FROM hcm_per_archive_map m JOIN hcm_per_secret s ON s.id=m.secret_id AND s.tenant_id=m.tenant_id
 JOIN hcm_per_retention u ON u.secret_id=s.id AND u.tenant_id=s.tenant_id WHERE s.id=$1`
	var ok bool
	checkOK(t, a.db.QueryRowContext(ctx, q, a.ref.ID).Scan(&ok))
	if !ok {
		t.Fatal("清除后映射、载体或用途不符")
	}
}

// TestPER0056ArchiveGuard 未到期、映射隔离或新增暂缓一律不能擦除。
func TestPER0056ArchiveGuard(t *testing.T) {
	a := moved56(t, []byte("synthetic-paused"))
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.blocked(t)
	a.expire(t)
	mustExec(t, a.db, "UPDATE hcm_per_archive_map SET state='ISOLATED'")
	a.blocked(t)
	mustExec(t, a.db, "UPDATE hcm_per_archive_map SET state='MOVED'")
	a.fail = "SEALED"
	a.blocked(t)
	a.fail = ""
	k, err := a.repo.Seal(ctx, a.ref)
	checkOK(t, err)
	a.hold(t, k)
}

// blocked 不能凭来源密文的封存状态直接取得清除资格。
func (a *archiveTrial56) blocked(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	k, _ := a.repo.Seal(ctx, a.ref)
	row := a.repo.Store.DB.HcmPerSecret.GetX(ctx, a.ref.ID)
	if k.Epoch != 0 || row.EraseEpoch != 0 || row.Version != a.ref.Version || row.EraseState != "SEALED" || row.Cipher == nil {
		t.Fatal("未获核准即升代或重开")
	}
}

// hold 升代后新增的暂缓仍要阻止清除。
func (a *archiveTrial56) hold(t *testing.T, k per.PurgeKey) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	seed0004Memberships(t, a.db)
	item := dayItem7(77, nil, 1, nil)
	checkOK(t, execPER0004(t, a.db, followup7, item...))
	db := a.repo.Store.DB
	id := db.HcmPerRetention.Query().OnlyX(ctx).ID
	h := db.HcmPerHold.Create().SetTenantID(1).SetRetentionID(id).SetFollowupID(77).SetReasonCode("SYNTHETIC").SaveX(ctx)
	if _, err := a.repo.Prepare(ctx, k); err == nil {
		t.Fatal("无视升代后暂缓")
	}
	requireMoved8(t, a.db, a.piece, a.file)
	h.Update().SetEndedAt(time.Now().UTC()).ExecX(ctx)
	a.finish(t, k)
}

// conversion 使用本专库已有的无登录系统角色模拟已停写的旧身份，不创建任何角色。
func (a *archiveTrial56) conversion(t *testing.T) (PERConversion, ed25519.PrivateKey) {
	t.Helper()
	c := PERConversion{Piece: a.piece, Expires: time.Now().Add(10 * time.Minute).Unix()}
	c.Fence = PERFence{Version: "0010", Frozen: true, Retired: []string{"pg_monitor"}}
	checkOK(t, a.db.QueryRowContext(t.Context(), "SELECT current_database(),current_schema(),session_user").Scan(&c.Database, &c.Schema, &c.Fence.Installer))
	_, key, err := ed25519.GenerateKey(rand.Reader)
	checkOK(t, err)
	return c, key
}

// TestPER0056ArchiveReplay 封存件从未开放，隔离库回放清单时没有普通用途撤权事件。
func TestPER0056ArchiveReplay(t *testing.T) {
	a := moved56(t, []byte("synthetic-archive-snapshot"))
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.expire(t)
	old := a.repo.Store.DB.HcmPerSecret.GetX(ctx, a.ref.ID)
	k, err := a.repo.Seal(ctx, a.ref)
	checkOK(t, err)
	a.finish(t, k)
	// 恢复本次试验前拍下的库内合成快照。
	mustExec(t, a.db, "UPDATE hcm_per_archive_map SET state='MOVED'")
	checkOK(t, execPER0004(t, a.db, `UPDATE hcm_per_secret SET erase_epoch=0,erase_state='SEALED',version=$1,cipher=$2,purged_at=NULL WHERE id=$3`, old.Version, *old.Cipher, old.ID))
	a.replay(t, k)
}

// replay 缺清单、错水位先拒绝，原样追平后重复回放不重复清除。
func (a *archiveTrial56) replay(t *testing.T, k per.PurgeKey) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	proof := a.events
	proof.Through = 2
	// 外部水位先高于清单，追平后才允许复清。
	latest := int64(3)
	job := data.PurgeRecovery{Repo: a.repo, Latest: func(context.Context, *ent.Tx, per.PurgeKey) (data.RestoreProof, error) {
		if proof.Through != latest {
			return data.RestoreProof{}, context.DeadlineExceeded
		}
		return proof, nil
	}}
	if job.Reclean(ctx, k) == nil {
		t.Fatal("水位未齐仍回放")
	}
	requireMoved8(t, a.db, a.piece, a.file)
	proof.Through = latest
	// 追平后复清与重复回放均成功且不重复清除。
	checkOK(t, job.Reclean(ctx, k))
	checkOK(t, job.Reclean(ctx, k))
	a.finish(t, k)
}

// TestPER0056ArchiveReport 待回执的已迁出报告只准隔离验读，已销毁后不再验读。
func TestPER0056ArchiveReport(t *testing.T) {
	raw := []byte("synthetic-archive-report")
	a := &archiveTrial56{db: batchDB(t)}
	a.piece = archivePiece8(t, a.db, raw)
	a.piece.Field = "REPORT"
	// 迁出后等原期限结束，再进入清除代次。
	a.transfer(t, raw)
	a.expire(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	k, err := a.repo.Seal(ctx, a.ref)
	checkOK(t, err)
	if k.Epoch != 1 || !a.verify(t) {
		t.Fatal("已核迁出件升代后不能隔离验读")
	}
	a.finish(t, k)
	if a.verify(t) {
		t.Fatal("已清除报告仍可验读")
	}
}

// verify 使用迁出端持有的原密钥回读实际封存版本，不交付正文。
func (a *archiveTrial56) verify(t *testing.T) bool {
	t.Helper()
	tx, err := a.db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	return a.piece.verified(t.Context(), tx, a.vault, a.ref.ID)
}

// archiveJournal56 迁出件每次重新开库仍从独立流水回读，不从清除状态推断。
type archiveJournal56 struct {
	events []data.PurgeEvent // 从初始水位一之后逐批接收
}

// Current 本例仅有企业一。
func (j *archiveJournal56) Current(_ context.Context, _ *ent.Tx, tenant int64) (int64, error) {
	if tenant != 1 {
		return 0, errPERGate
	}
	return int64(len(j.events)) + 1, nil
}

// Append 对照实际迁出事件形态及连续水位。
func (j *archiveJournal56) Append(ctx context.Context, tx *ent.Tx, e data.PurgeEvent) (int64, error) {
	n, err := j.Current(ctx, tx, e.Key.Tenant)
	if err != nil || e.Through != n+1 || e.Part != 1 || e.Total != 1 || len(e.Revoked) != 0 {
		return 0, errPERGate
	}
	j.events = append(j.events, e)
	return e.Through, nil
}

// Confirm 按实际写入的对象、代次、行版和水位回读。
func (j *archiveJournal56) Confirm(_ context.Context, _ *ent.Tx, q data.PurgeReceipt) ([]data.PurgeEvent, error) {
	var out []data.PurgeEvent
	for _, e := range j.events {
		if q.Key == e.Key && (q.Version == 0 || q.Version == e.Version) && (q.Stage == "" || q.Stage == e.Stage) && (q.Through == 0 || q.Through == e.Through) {
			out = append(out, e)
		}
	}
	return out, nil
}
