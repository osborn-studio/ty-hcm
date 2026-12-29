// 发单事务接在原有命令和身份锁内，登记、开户、密封引用和填写资格同成同败。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	root "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryIssue 已核权限、在办范围及组织依据的手工发单。
type EntryIssue struct {
	DraftSubject  string            `json:"-"` // 仅已核返聘从暂存登记键切换到本人档案
	Registration  EntryRegistration // 受理登记及核准账号
	Binding       int64             // 实际经办绑定
	Store         uint32            // 有权的门店
	Revision      int64             // 原未发稿修订号，直接发起时为空
	Expected      int64             // 该稿版本
	DocketVersion int64             // 已有办理稿的版本
	Start         string            // 核准入职日
	Mode          string            // 本人或代录
	Writable      []string          // 本单核定可写字段
}

// SealEntry 由资料和原单服务在同一事务密封安排、代录原因及证据，返回受控引用。
type SealEntry func(context.Context, *ent.Tx, int64) (EntryRefs, error)

// IssueEntry 在外层核权并取得企业锁后调用，重复登记先查原结果。
func IssueEntry(ctx context.Context, tx *ent.Tx, v EntryIssue, seal SealEntry) (int64, error) {
	if tx == nil || seal == nil || !v.valid() {
		return 0, roles.ErrInvalid
	}
	// 相同登记重放不重复生成原单或触发密封。
	if previous, err := v.prior(ctx, tx); err != nil || previous != 0 {
		return previous, err
	}
	if err := v.prepare(ctx, tx); err != nil {
		return 0, err
	}
	return v.register(ctx, tx, seal)
}

// register 共用同一开户链，任何后续错误均由命令事务回滚。
func (v EntryIssue) register(ctx context.Context, tx *ent.Tx, seal SealEntry) (int64, error) {
	id, err := RegisterEntry(ctx, tx, v.Registration)
	if err != nil {
		return 0, err
	}
	if id != v.Registration.Case {
		return 0, roles.ErrConflict
	}
	return v.publish(ctx, tx, seal)
}

// valid 草稿和直接发起两种参数不得混用。
func (v EntryIssue) valid() bool {
	a := v.Registration
	if !a.validScope() || v.Store == 0 || v.Binding <= 0 || v.Mode != "SELF" && v.Mode != "PROXY" {
		return false
	}
	// 新原单需在取得编号后再由 RegisterEntry 核全登记。
	if _, err := per.BusinessPeriod(v.Start, ""); err != nil {
		return false
	}
	return a.Case == 0 && v.Revision == 0 && v.Expected == 0 && v.DocketVersion == 0 ||
		a.Case > 0 && v.Revision > 0 && v.Expected > 0 && v.DocketVersion >= 0
}

// prior 按服务端核准的主体、内容及范围查重，异义或跨原单拒绝。
func (v EntryIssue) prior(ctx context.Context, tx *ent.Tx) (int64, error) {
	a := v.Registration
	r, err := tx.HcmPerRegistration.Query().Where(reg.TenantID(int64(a.Tenant)), reg.RegKey(a.Key)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	// 预发号和未受理的已核号可进入首次发起。
	if r.State == "ISSUED" || r.State == "VERIFIED" && r.CaseID == nil {
		return 0, nil
	}
	if a.Case != 0 && (r.CaseID == nil || a.Case != *r.CaseID) {
		return 0, roles.ErrConflict
	}
	return a.replay(r)
}

// prepare 有稿用当前原稿，无稿在本次事务创建，原单和修订不跨公司。
func (v *EntryIssue) prepare(ctx context.Context, tx *ent.Tx) error {
	a := &v.Registration
	if a.Case != 0 {
		return v.resume(ctx, tx)
	}
	// 原单标识取随机值，不借用招聘来源或工作编号。
	c, err := tx.HcmCase.Create().SetTenantID(int64(a.Tenant)).SetBookID(a.Book).SetBusinessCode("PER").
		SetCompanyKey(a.Company).SetObjectKey(rand.Text()).Save(ctx)
	if err != nil {
		return err
	}
	a.Case = c.ID
	return v.createRevision(ctx, tx, c)
}

// createRevision 由本次经办持有原单的第一版草稿。
func (v *EntryIssue) createRevision(ctx context.Context, tx *ent.Tx, c *ent.HcmCase) error {
	a := v.Registration
	r, err := tx.HcmRevision.Create().SetTenantID(c.TenantID).SetBookID(c.BookID).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).
		SetOwnerMemberID(int64(a.Issuer)).SetOwnerBindingID(v.Binding).SetSubjectKey(fmt.Sprint(v.Store)).SetFormKey("entry").
		SetFormVersion("1").SetPayload([]byte("{}")).SetApprovalState("DRAFT").Save(ctx)
	if err != nil {
		return err
	}
	v.Revision, v.Expected = r.ID, r.Version
	return nil
}

// resume 仅原单当前版本的未送审入职稿可继续。
func (v EntryIssue) resume(ctx context.Context, tx *ent.Tx) error {
	a := v.Registration
	c, err := tx.HcmCase.Query().Where(root.ID(a.Case), root.TenantID(int64(a.Tenant)), root.BookID(a.Book),
		root.BusinessCode("PER"), root.CompanyKey(a.Company)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	// 无权用另一份稿的所有者、旧修订或状态覆盖原记录。
	row, err := tx.HcmRevision.Query().Where(rev.ID(v.Revision), rev.TenantID(c.TenantID), rev.BookID(c.BookID), rev.CaseID(c.ID),
		rev.RevisionNo(c.CurrentNo), rev.Version(v.Expected), rev.ApprovalState("DRAFT"), rev.FormKey("entry"),
		rev.OwnerMemberID(int64(a.Issuer)), rev.OwnerBindingID(v.Binding)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	if !v.subjectMatches(row) {
		return roles.ErrConflict
	}
	return v.checkDraft(ctx, tx)
}

// subjectMatches 新稿以门店定位，旧版无来源登记兼容已核的原主体。
func (v EntryIssue) subjectMatches(r *ent.HcmRevision) bool {
	var source struct{ Store string } // 来源版本的门店，直接发起没有该字段
	if r.SubjectKey == nil || json.Unmarshal(r.Payload, &source) != nil {
		return false
	}
	if source.Store != "" {
		return source.Store == fmt.Sprint(v.Store) && *r.SubjectKey == source.Store
	}
	return *r.SubjectKey == fmt.Sprint(v.Store) || *r.SubjectKey == v.Registration.Subject
}

// publish 开户成功后取得受控引用并切换为待填写，审批仍保持草稿。
func (v EntryIssue) publish(ctx context.Context, tx *ent.Tx, seal SealEntry) (int64, error) {
	refs, err := seal(ctx, tx, v.Registration.Case)
	if err != nil {
		return 0, err
	}
	// 发单后旧草稿客户端不得继续编辑。
	err = tx.HcmRevision.UpdateOneID(v.Revision).Where(rev.Version(v.Expected), rev.ApprovalState("DRAFT")).
		AddVersion(1).SetUpdatedAt(v.Registration.At).Exec(ctx)
	if err != nil {
		return 0, err
	}
	date, err := time.Parse(time.DateOnly, v.Start)
	if err != nil {
		return 0, roles.ErrInvalid
	}
	// 开户核实需要指向本次填写稿，先建立原单再发起关联。
	if err = v.openDocket(ctx, tx, refs, date); err != nil {
		return 0, err
	}
	if err = v.verifyIssued(ctx, tx); err != nil {
		return 0, err
	}
	// 确认档案归属后才可带入本单可编辑副本。
	return v.Registration.Case, refs.Rehire.apply(ctx, tx, v)
}
