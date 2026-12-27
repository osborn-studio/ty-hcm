// 0064 原批清单不保存号码，授权、资料版和当前用途必须在每次生成与下载时同时有效。
package directory

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	event "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// finish64 模拟提交后由原账号领取，锁定原批再调用正式组装路径。
func (f *file64) finish64() error {
	if e := f.job.readOriginal(); e != nil {
		return e
	}
	return f.work(func(x *rosterSession) error { return x.finishExport(f.access(), f.job) })
}

// TestPER0064PhoneGuard 撤回其中一行的独立生成资格，不得交付半份或审计未读的手机。
func TestPER0064PhoneGuard(t *testing.T) {
	f := newFile64(t)
	src := f.trial.grant.phones
	key := dailyIdentity(f.trial.grant.Basis.Works[1])
	row := src.source[key]
	row.access.Grants[1].Enabled = false
	if e := f.finish64(); !errors.Is(e, ErrDailyPhoneScope) {
		t.Fatal("缺生成资格", e)
	}
	// 改为仅有文件权也不能通过。
	row.access.Grants[1].Enabled = true
	delete(row.access.Grants[0].Fields, "phone")
	if e := f.finish64(); !errors.Is(e, ErrDailyPhoneScope) {
		t.Fatal("缺手机号原文权限", e)
	}
	if f.db.HcmPerArtifact.Query().CountX(f.ctx) != 1 {
		t.Fatal("生成了不完整文件")
	}
}

// TestPER0064PhoneSwapped 另一获权人员的有效手机也不得放入本工作，受理前须核对实际归属。
func TestPER0064PhoneSwapped(t *testing.T) {
	f := newFile64(t)
	p := f.trial.grant
	first, other := dailyIdentity(p.Basis.Works[0]), dailyIdentity(p.Basis.Works[1])
	a := p.phones.source[first]
	a.row = p.phones.source[other].row
	p.phones.source[first] = a
	// 两行都在原授权内，不能靠后续版本冲突代替首次核对。
	e := f.work(func(x *rosterSession) error {
		_, err := f.trial.request.Freeze(x.Now, x.dailyCheck(f.access()))
		return err
	})
	if !errors.Is(e, ErrDailyPhoneScope) {
		t.Fatal("接受了其他人员的手机", e)
	}
}

// TestPER0064PhoneMissing 真实无号、未核准列和原号版本漂移必须可区分。
func TestPER0064PhoneMissing(t *testing.T) {
	f := newFile64(t)
	p := f.trial.grant
	k := dailyIdentity(p.Basis.Works[0])
	original := p.phones.source[k]
	missing := original
	missing.absent = true
	missing.row = data.ExportPhoneRow{Person: original.row.Person, Work: original.row.Work, Company: original.row.Company}
	p.phones.source[k] = missing
	// 已授权但无当前号码，受理前提示减列。
	if _, e := f.trial.request.Freeze(f.trial.now, f.trial.check); !errors.Is(e, ErrDailyPhoneMissing) {
		t.Fatal("未标出无号", e)
	}
	delete(p.phones.source, k)
	if _, e := f.trial.request.Freeze(f.trial.now, f.trial.check); !errors.Is(e, ErrDailyPhoneScope) {
		t.Fatal("漏行未拒绝", e)
	}
	original.row.Version++
	p.phones.source[k] = original
	if e := f.finish64(); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("号码换版重签", e)
	}
}

// TestPER0064PhoneExpired 版本一致但使用期已失效，不能为漏行填空值或直接取用旧手机。
func TestPER0064PhoneExpired(t *testing.T) {
	f := newFile64(t)
	p := f.trial.grant
	r := p.phones.source[dailyIdentity(p.Basis.Works[1])]
	f.db.HcmPerProfile.UpdateOneID(r.row.Profile).AddVersion(1).ExecX(f.ctx)
	if e := f.finish64(); !errors.Is(e, ErrDailyPhoneScope) {
		t.Fatal("绕过原版核对", e)
	}
	if f.db.HcmPerArtifact.Query().CountX(f.ctx) != 1 {
		t.Fatal("留有成品")
	}
}

// TestPER0064PhoneReceipt 本批只读一次整批手机号。领取缺单独权限时，已生成文件仍不可得。
func TestPER0064PhoneReceipt(t *testing.T) {
	f := newFile64(t)
	if e := f.finish64(); e != nil {
		t.Fatal("生成失败", e)
	}
	if n := f.db.HcmEvent.Query().Where(event.EventCode("PER_EXPORT_READ")).CountX(f.ctx); n != 1 {
		t.Fatal("查阅凭证数量", n)
	}
	// 独立撤销下载资格，保留其他导出授权。
	p := f.trial.grant
	r := p.phones.source[dailyIdentity(p.Basis.Works[0])]
	r.access.Grants[2].Enabled = false
	raw, e := f.retrieve()
	if len(raw) > 0 || !errors.Is(e, ErrDailyPhoneScope) {
		t.Fatal("撤权未拒绝", e)
	}
}
