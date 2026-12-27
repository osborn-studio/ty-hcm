// 同批中被拒行不可影响仍获权的行，不能借其他类型、用途或历史版本恢复正文。
package data

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// expectRows 以顺序和可用性核对，禁止将任一号码写入错误信息。
func (f *export19) expectRows(t *testing.T, tx *ent.Tx, first, second bool) {
	t.Helper()
	out, err := f.repo.ExportPhones(f.ctx, tx, f.batch, f.rows)
	if err != nil || len(out) != 2 || (out[0].Bytes() != nil) != first || (out[1].Bytes() != nil) != second {
		t.Fatal("应拒行或同批可用行判定错误")
	}
	if second && !bytes.Equal(out[1].Bytes(), []byte("00000001012")) {
		t.Fatal("另一行未返回本工作号码")
	}
}

// TestPER0019ExportAuthorization 已有普通详情与复制许可，也必须另验导出。撤权后在新事务再核。
func TestPER0019ExportAuthorization(t *testing.T) {
	f := phones19(t)
	tx := f.tx(t)
	defer cleanup.Finish(tx.Rollback)
	if _, err := roles.LockPersonnel(f.ctx, tx, f.repo.Session, roles.AccountOperation{}); err != nil {
		t.Fatal(err)
	}
	f.repo.AuthorizeExport = nil
	f.expectRows(t, tx, false, false)
	// 恢复批量导出资格后才能使用，复核不能沿用前次判断。
	f.repo.AuthorizeExport = f.authorize
	f.expectRows(t, tx, true, true)
	if tx.Commit() != nil {
		t.Fatal("前台读取提交失败")
	}
	delete(f.allowed, f.rows[0])
	next := f.locked(t)
	defer cleanup.Finish(next.Rollback)
	f.expectRows(t, next, false, true)
	if f.checks != 2 {
		t.Fatal("没有按本次范围独立核对导出权")
	}
}

// TestPER0019ExportOnlyPhone 即便上游对传入的全部行放行，卡证、金额、照片、未知用途和外企业仍不可读。
func TestPER0019ExportOnlyPhone(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	row := f.rows[0]
	for _, item := range []string{"ID", "CARD", "ASSET", "PAY", "UNKNOWN"} {
		changed := row
		changed.Ref.Item = item
		f.rows = append(f.rows, changed)
		f.allowed[changed] = true
	}
	// 其他企业或资料版本不能借用同一编号。
	row.Ref.Tenant++
	f.allowed[row] = true
	f.rows = append(f.rows, row)
	out, err := f.repo.ExportPhones(f.ctx, tx, f.batch, f.rows)
	if err != nil || len(out) != len(f.rows) || out[0].Bytes() == nil || out[1].Bytes() == nil {
		t.Fatal("合法行未完整交付")
	}
	unavailable19(t, out[2:], "禁用类别或跨企业获得正文")
}

// unavailable19 对每一个不合格的引用检查是否仍能取得正文。
func unavailable19(t *testing.T, out []ExportPhoneValue, reason string) {
	t.Helper()
	for _, v := range out {
		if v.Bytes() != nil {
			t.Fatal(reason)
		}
	}
}

// TestPER0019ExportVersions 当前资料、工作、公司和密文行都须精确命中，不能按相同人回退。
func TestPER0019ExportVersions(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	changed := mismatched19(f.rows[0])
	// 故意放行所有改造过的行，资料仓储必须独立拒绝。
	for _, v := range changed {
		f.allowed[v] = true
	}
	out, err := f.repo.ExportPhones(f.ctx, tx, f.batch, changed)
	if err != nil || len(out) != len(changed) {
		t.Fatal("未按行处理资料错配")
	}
	unavailable19(t, out, "过版资料被返回")
}

// mismatched19 每次只变化一个字段，逐一验证这些条件不能互相替代。
func mismatched19(row ExportPhoneRow) []ExportPhoneRow {
	changed := []ExportPhoneRow{row, row, row, row, row, row, row, row}
	changed[0].Profile++
	changed[1].Edition--
	changed[2].Version++
	changed[3].Ref.Version++
	changed[4].Ref.UID += "x"
	changed[5].Work++
	changed[6].Person++
	changed[7].Company = "other"
	return changed
}

// TestPER0019ExportReplacement 新号码已经生效时旧密文即使仍可回读，也不能用于原导出。
func TestPER0019ExportReplacement(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	r := f.rows[0]
	tx.HcmPerProfile.UpdateOneID(r.Profile).SetActiveUntil(time.Now().Add(-time.Second)).AddVersion(1).ExecX(f.ctx)
	use := use19()
	use.Case, use.Person, use.Scope = 0, r.Person, "next-phone"
	next, err := f.repo.Write(f.ctx, tx, SecretWrite{Use: use, Item: "PHONE", Plain: []byte("00000009017")})
	if err != nil {
		t.Fatal(err)
	}
	// 旧用途依然开放，现值切换也必须让原批此行失效。
	tx.HcmPerProfile.Create().SetTenantID(1).SetPersonID(r.Person).SetFieldCode("PHONE").SetEdition(r.Edition + 1).
		SetCommandID(3).SetSecretID(next.ID).SetActiveFrom(time.Now()).ExecX(f.ctx)
	f.expectRows(t, tx, false, true)
}

// TestPER0019ExportRetention 逐行验证真实截止、封闭、密钥版本与资料进入清除流程。
func TestPER0019ExportRetention(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	r := f.rows[0]
	use := tx.HcmPerRetention.Query().Where(u.SecretID(r.Ref.ID)).OnlyX(f.ctx)
	now := time.Now()
	tx.HcmPerRetention.UpdateOne(use).SetUseUntil(now).ExecX(f.ctx)
	f.expectRows(t, tx, false, true)
	tx.HcmPerRetention.UpdateOne(use).ClearUseUntil().SetState("CLOSED").SetClosedAt(now).ExecX(f.ctx)
	f.expectRows(t, tx, false, true)
	// 另一行仍可解密，缺失历史版不得尝试其他键。
	tx.HcmPerRetention.UpdateOne(use).ClearClosedAt().SetState("OPEN").ExecX(f.ctx)
	tx.HcmPerSecret.UpdateOneID(r.Ref.ID).SetKeyVersion(99).ExecX(f.ctx)
	f.expectRows(t, tx, false, true)
	tx.HcmPerSecret.UpdateOneID(r.Ref.ID).SetKeyVersion(1).SetEraseState("SEALED").SetEraseEpoch(1).ExecX(f.ctx)
	f.expectRows(t, tx, false, true)
	tx.HcmPerSecret.UpdateOneID(r.Ref.ID).SetEraseState("DELETING").ExecX(f.ctx)
	f.expectRows(t, tx, false, true)
}

// TestPER0019ExportVault 未注入或仅有其他用途密封器时返回服务不可用。
func TestPER0019ExportVault(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	keys := keys19("CARD")
	defer clear(keys)
	for _, v := range []*SecretKeys{nil, repo19(t, f.repo.DB, keys).Keys} {
		f.repo.Keys = v
		out, err := f.repo.ExportPhones(f.ctx, tx, f.batch, f.rows)
		if len(out) != 0 || !errors.Is(err, perstore.ErrVaultUnavailable) || tx.HcmEvent.Query().ExistX(f.ctx) {
			t.Fatal("缺少手机密封器未按依赖故障停办")
		}
	}
}

// TestPER0019ExportAuditFailure 汇总写入失败，不能把缓冲区或原始错误交给调用方。
func TestPER0019ExportAuditFailure(t *testing.T) {
	f := phones19(t)
	f.repo.DB.HcmEvent.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			return nil, errors.New("synthetic-00000001017")
		})
	})
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	// 同时核对审计失败路径的日志与对外错误。
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	out, err := f.repo.ExportPhones(f.ctx, tx, f.batch, f.rows)
	if len(out) != 0 || err == nil || strings.Contains(err.Error()+logs.String(), "000000010") || f.checks != 1 {
		t.Fatal("查阅记录失败却交出正文或泄露内部信息")
	}
}

// TestPER0019ExportDenied 整批导出权被拒时忽略残留的允许集合，所有行均不可用。
func TestPER0019ExportDenied(t *testing.T) {
	f := phones19(t)
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	f.repo.AuthorizeExport = func(context.Context, *ent.Tx, PhoneExportCheck) (map[ExportPhoneRow]bool, error) {
		return f.allowed, roles.ErrForbidden
	}
	f.expectRows(t, tx, false, false)
	// 依赖故障不能被误当作正常的空集合，也不得转述原始错误。
	f.repo.AuthorizeExport = func(context.Context, *ent.Tx, PhoneExportCheck) (map[ExportPhoneRow]bool, error) {
		return f.allowed, errors.New("synthetic-00000001017")
	}
	out, err := f.repo.ExportPhones(f.ctx, tx, f.batch, f.rows)
	if len(out) != 0 || err == nil || strings.Contains(err.Error(), "000000010") {
		t.Fatal("导出授权故障仍返回号码或暴露依赖错误")
	}
}
