// 已有密封和验读使用真实事务。日期结论由可替换的 0055 接口提供。
package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/testdata/purgefixture"
)

// trial56 手动给定按用途核定的结论，用于模拟暂缓和副本水位变化。
type trial56 struct {
	ctx     context.Context // 独立测试模式
	repo    PurgeRepo       // 真实事务
	q       SecretRead      // 已核用途
	scope   per.PurgeScope  // 最新核对清单
	keep    int64           // 尚有合法使用权的用途
	pending int64           // 待核事项
	miss    bool            // 模拟 0055 返回过期结论
	fail    string          // 指定事件提交失败
}

// fixture56 每例一件合成资料，封闭前仍可正常验读。
func fixture56(t *testing.T) *trial56 {
	ctx, r, _ := editions19(t)
	f := &trial56{ctx: ctx, q: write19(t, ctx, r, []byte("synthetic-private"))}
	f.scope = per.PurgeScope{Certificate: true, Verified: true, Locations: per.AllPurgeLocations}
	f.repo = PurgeRepo{Journal: &batchJournal56{latest: 1}, Inventory: purgefixture.Inventory{}, Store: r, Clock: f, Record: f.record, Guard: func(context.Context, *ent.Tx, per.PurgeKey) (per.PurgeScope, error) {
		return f.scope, nil
	}}
	// 清除和读取使用同一份业务判据。
	f.repo.Store.Uses = UseGuard{Clock: f, Scopes: f.scopes}
	return f
}

// scopes 只对本次夹具的实际资料返回混件核实结果。
func (f *trial56) scopes(_ context.Context, _ *ent.Tx, _ []SecretLink) (map[SecretLink]per.PurgeScope, error) {
	return map[SecretLink]per.PurgeScope{f.q.Ref.Freeze(): f.scope}, nil
}

// Classify 模拟 0055 按每份用途和版本核对后的结论，无日期计算。
func (f *trial56) Classify(_ context.Context, _ *ent.Tx, uses []PurgeUse) (map[PurgeUse]PurgeDecision, error) {
	out := make(map[PurgeUse]PurgeDecision, len(uses))
	for _, v := range uses {
		action := PurgeExpired
		if v.ID == f.keep {
			action = PurgeKeep
		}
		if v.ID == f.pending {
			action = PurgePending
		}
		// 故意传出错误版本，模拟读到旧的计期结论。
		if f.miss {
			v.Version++
		}
		out[v] = action
	}
	return out, nil
}

// record 在真实事务提交边界验证失败不会产生半份回执。
func (f *trial56) record(ctx context.Context, tx *ent.Tx, event PurgeEvent) error {
	if event.Stage == f.fail {
		return errors.New("synthetic-event")
	}
	return purgeRecordWith(f.repo.Journal)(ctx, tx, event)
}

// second 独立用途在同一载体上登记，不靠新件延寿。
func (f *trial56) second(t *testing.T) SecretRead {
	other := f.q
	other.Scope = "synthetic-second"
	use := use19()
	use.Scope = other.Scope
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil || use.retain(f.ctx, tx, other.Ref.ID, time.Now().UTC()) != nil || tx.Commit() != nil {
		t.Fatal("第二用途登记失败")
	}
	f.keep = f.repo.Store.DB.HcmPerRetention.Query().Where(u.ScopeKey(other.Scope)).OnlyX(f.ctx).ID
	return other
}

// row 按本例唯一定位核实际状态。
func (f *trial56) row() *ent.HcmPerSecret {
	return f.repo.Store.DB.HcmPerSecret.GetX(f.ctx, f.q.Ref.ID)
}

// TestPER0056LastUse 撤本份不影响另一份，最后用途封读后才清原文，标记不动。
func TestPER0056LastUse(t *testing.T) {
	f := fixture56(t)
	other := f.second(t)
	original := f.row()
	key, err := f.repo.Seal(f.ctx, f.q.Ref)
	if err != nil || key.Epoch != 0 || f.row().EraseState != "OPEN" {
		t.Fatal("误清其他用途")
	}
	denied19(t, f.ctx, f.repo.Store, f.q)
	got, err := f.repo.Store.Read(f.ctx, other)
	if err != nil || string(got) != "synthetic-private" {
		t.Fatal("合法用途已不可读")
	}
	clear(got)
	// 最后一份用途也到期。
	f.keep = 0
	key = f.seal(t)
	f.finishInline(t, key, original)
}

// seal 封闭提交后尝试用最新行版本重读，排除单纯版本不匹配。
func (f *trial56) seal(t *testing.T) per.PurgeKey {
	t.Helper()
	key, err := f.repo.Seal(f.ctx, f.q.Ref)
	row := f.row()
	if err != nil || key.Epoch != 1 || row.EraseState != "SEALED" || row.EraseEpoch != 1 || row.Version != f.q.Ref.Version+1 {
		t.Fatal("原件未先封读")
	}
	latest := f.q
	latest.Ref = reference(row)
	denied19(t, f.ctx, f.repo.Store, latest)
	return key
}

// hasCipher 直接核实数据库非空条件，避免可空字节切片的指针歧义。
func (f *trial56) hasCipher() bool {
	return f.repo.Store.DB.HcmPerSecret.Query().Where(s.ID(f.q.Ref.ID), s.CipherNotNil()).ExistX(f.ctx)
}

// finishInline 库内密文清除与回执同事务，保留匹配标记和版号，重复执行不得升版。
func (f *trial56) finishInline(t *testing.T, key per.PurgeKey, original *ent.HcmPerSecret) {
	before := f.row()
	if !f.hasCipher() || before.PurgedAt != nil {
		t.Fatal("封读时已物理清除")
	}
	for range 2 {
		order, err := f.repo.Prepare(f.ctx, key)
		if err != nil || order.Action != per.PurgeDone {
			t.Fatal("密文清除或重试失败")
		}
	}
	f.checkInline(t, original, before.Version)
}

// checkInline 确认库内密文列实际置空。
func (f *trial56) checkInline(t *testing.T, original *ent.HcmPerSecret, previous int64) {
	row := f.row()
	empty := f.repo.Store.DB.HcmPerSecret.Query().Where(s.ID(row.ID), s.CipherIsNil()).ExistX(f.ctx)
	if row.EraseState != "PURGED" || row.PurgedAt == nil || !empty || row.ObjectKey != nil || row.Version != previous+1 {
		t.Fatal("未准确登记一次清除")
	}
	// 旧版判重和退钥依据仍在。
	if row.Marker == nil || *row.Marker != *original.Marker || row.KeyVersion != original.KeyVersion {
		t.Fatal("标记或版号丢失")
	}
}

// TestPER0056MaskOnly 即便自定义守卫给了全量掩码，也不能代替逐去向盘点。
func TestPER0056MaskOnly(t *testing.T) {
	f := fixture56(t)
	r := PurgeRepo{Store: f.repo.Store, Clock: f, Journal: struct{ PurgeJournal }{f.repo.Journal}, Record: f.record, Guard: f.repo.Guard}
	if _, err := r.Seal(f.ctx, f.q.Ref); !errors.Is(err, ErrPurgePending) || f.row().EraseEpoch != 0 || !f.hasCipher() {
		t.Fatal("只凭掩码仍能封底或没有标为待处理", err)
	}
}

// TestPER0056NoJournal 独立盘点及自定义记录器不能替代历史回读。
func TestPER0056NoJournal(t *testing.T) {
	f := fixture56(t)
	f.repo.Journal = nil
	if _, err := f.repo.Seal(f.ctx, f.q.Ref); !errors.Is(err, ErrPurgePending) || f.row().EraseEpoch != 0 {
		t.Fatal("无副本仍封底", err)
	}
}

// TestPER0056CustomNoJournal 即使自定义守卫和记录器都通过，也不能无凭核销已封件。
func TestPER0056CustomNoJournal(t *testing.T) {
	f := fixture56(t)
	key := f.seal(t)
	f.repo.Journal = nil
	f.repo.Record = func(context.Context, *ent.Tx, PurgeEvent) error { return nil }
	order, err := f.repo.Prepare(f.ctx, key)
	if !errors.Is(err, ErrPurgePending) || order.Action == per.PurgeDone || !f.hasCipher() || f.row().EraseState != "SEALED" {
		t.Fatal("缺少独立流水仍擦除或报完成", order, err)
	}
}

// TestPER0056UnrecordedSeal 自定义记录器返回成功也须独立读回封底内容。
func TestPER0056UnrecordedSeal(t *testing.T) {
	f := fixture56(t)
	f.repo.Journal = &batchJournal56{latest: 1}
	f.repo.Record = func(context.Context, *ent.Tx, PurgeEvent) error { return nil }
	if _, err := f.repo.Seal(f.ctx, f.q.Ref); !errors.Is(err, ErrPurgePending) || f.row().EraseState != "OPEN" || !f.hasCipher() {
		t.Fatal("假成功没有回滚封底", err)
	}
}

// TestPER0056InventoryConflict 盘点与库内实际载体矛盾时，封底、擦除、已清重放均应停止。
func TestPER0056InventoryConflict(t *testing.T) {
	f := fixture56(t)
	f.repo.Inventory = purgefixture.Inventory{Original: "CLEARED"}
	if _, err := f.repo.Seal(f.ctx, f.q.Ref); !errors.Is(err, ErrPurgePending) || !f.hasCipher() || f.row().EraseState != "OPEN" {
		t.Fatal("仍有密文却通过已清盘点", err)
	}
	f.repo.Inventory = purgefixture.Inventory{}
	key := f.seal(t)
	f.repo.Inventory = purgefixture.Inventory{Original: "CLEARED"}
	if _, err := f.repo.Prepare(f.ctx, key); !errors.Is(err, ErrPurgePending) || !f.hasCipher() {
		t.Fatal("封底后矛盾盘点仍擦除", err)
	}
	// 正确盘点恢复后清除；再次回读出现矛盾必须告警。
	f.repo.Inventory = purgefixture.Inventory{}
	f.finishInline(t, key, f.row())
	f.repo.Inventory = purgefixture.Inventory{Original: "ORIGINAL"}
	if o, err := f.repo.Prepare(f.ctx, key); !errors.Is(err, ErrPurgePending) || o.Action == per.PurgeDone {
		t.Fatal("仍有原件却认可清除回执", err)
	}
}

// TestPER0056InventoryProbe 盘点外置对象已清只允许查证，不再外发删除或按拒绝回封。
func TestPER0056InventoryProbe(t *testing.T) {
	f := fixture56(t)
	key := f.external(t)
	order, err := f.repo.Prepare(f.ctx, key)
	if err != nil || order.Action != per.PurgeSend {
		t.Fatal("缺投递意图", err)
	}
	f.repo.Inventory = purgefixture.Inventory{Original: "CLEARED"}
	if err = f.repo.BeforeSend(f.ctx, order); !errors.Is(err, ErrPurgePending) {
		t.Fatal("盘点已清仍发送", err)
	}
	// 定位在库中用于查证，不能代替查证结论。
	probe, err := f.repo.Prepare(f.ctx, key)
	if err != nil || probe.Action != per.PurgeCheck || f.row().ObjectKey == nil {
		t.Fatal("丢失查证定位", err)
	}
	if err = f.repo.Confirm(f.ctx, probe, per.PurgeRefused); !errors.Is(err, ErrPurgePending) {
		t.Fatal("盘点已清却回封", err)
	}
	f.checkReceipt(t, probe)
}
