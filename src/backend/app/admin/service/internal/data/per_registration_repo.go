// Package data 在发单调用方持有的身份、企业与原单锁内写入受限账号和投递意图。
package data

import (
	"context"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
)

// EntryRegistration 仅由复验发单授权、主体和历史账号后的内部命令构造。
type EntryRegistration struct {
	PendingSource int64            `json:"-"` // 重开时尚未激活的原本人入口，仅限同一核实登记
	AfterVerified EntryAssociation `json:"-"` // 已核正式档案的同事务关联入口
	Tenant        uint32           // 受理企业
	Book          int64            // 目的账套
	Case          int64            // 同事务原单
	Command       int64            // 本次发单命令
	Issuer        uint32           // 签发成员
	Company       string           // 真实公司
	Key           string           // 企业内登记号
	Subject       string           // 已核本人键，无正式人时为登记键
	VerifiedRef   string           // 核实凭据引用
	BodyDigest    string           // 服务端计算的规范正文摘要，含账号选择
	ScopeDigest   string           // 本次核实的范围摘要
	Login         string           // 平台登录名
	Name          string           // 新人姓名
	At            time.Time        // 办理时间
	Owner         *EntryOwner      // 既有本人账号，空值表示新开户
}

// RegisterEntry 手工、代录、导入均在原单事务调用，任何错误须整体回滚。
func RegisterEntry(ctx context.Context, tx *ent.Tx, in EntryRegistration) (int64, error) {
	// 调用方在重放前也必须复核权限，登记只返回原单号。
	if tx == nil || !in.valid() {
		return 0, accountwrite.ErrInvalid
	}
	row, err := tx.HcmPerRegistration.Query().Where(reg.TenantID(int64(in.Tenant)), reg.RegKey(in.Key)).ForUpdate().Only(ctx)
	// 已经受理的同号登记只允许查询。
	if err == nil && row.State != "ISSUED" && (row.State != "VERIFIED" || row.CaseID != nil) {
		return in.replay(row)
	}
	// 存储故障不能当作新登记。
	if err != nil && !ent.IsNotFound(err) {
		return 0, err
	}
	return in.accept(ctx, tx, row)
}

// accept 按原单及预发范围受理首次提交。
func (in EntryRegistration) accept(ctx context.Context, tx *ent.Tx, row *ent.HcmPerRegistration) (int64, error) {
	if err := in.checkCase(ctx, tx); err != nil {
		return 0, err
	}
	row, err := in.claim(ctx, tx, row)
	if err != nil {
		return 0, err
	}
	// 失败必须连同新建原单一起回滚。
	if err = in.attach(ctx, tx, row); err != nil {
		return 0, err
	}
	return in.Case, nil
}

// valid 校验原单与核实依据完整性。
func (in EntryRegistration) valid() bool {
	return in.Case > 0 && in.validScope()
}

// validScope 直接发起尚未得到原单号，查重前也必须核全登记及办理上下文。
func (in EntryRegistration) validScope() bool {
	return in.Tenant > 0 && in.Issuer > 0 && in.Book > 0 && in.Command > 0 && !in.At.IsZero() &&
		strings.TrimSpace(in.VerifiedRef) != "" && strings.TrimSpace(in.Key) != "" && strings.TrimSpace(in.Subject) != "" &&
		strings.TrimSpace(in.Company) != "" && digestOK(in.BodyDigest) && digestOK(in.ScopeDigest)
}

// digestOK 摘要只接受固定长度十六进制。
func digestOK(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// replay 企业内相同登记号不可转给另一主体或原单。
func (in EntryRegistration) replay(row *ent.HcmPerRegistration) (int64, error) {
	if row.IssueBookID != in.Book || row.ScopeDigest != in.ScopeDigest || row.SubjectKey != in.Subject || row.CompanyKey == nil || *row.CompanyKey != in.Company {
		return 0, accountwrite.ErrForbidden
	}
	// 已受理内容变化须按原单核对，禁止再发单。
	if (row.State != "ACCEPTED" && row.State != "VERIFIED") || row.BodyDigest == nil || *row.BodyDigest != in.BodyDigest || row.CaseID == nil {
		return 0, accountwrite.ErrConflict
	}
	return *row.CaseID, nil
}

// checkCase 拒绝把其他企业、账套、公司或业务的单据当作入职原单。
func (in EntryRegistration) checkCase(ctx context.Context, tx *ent.Tx) error {
	_, err := tx.HcmCase.Query().Where(hcmcase.ID(in.Case), hcmcase.TenantID(int64(in.Tenant)), hcmcase.BookID(in.Book),
		hcmcase.CompanyKey(in.Company), hcmcase.BusinessCode("PER")).ForUpdate().Only(ctx)
	// 不暴露该单是否存在。
	if ent.IsNotFound(err) {
		return accountwrite.ErrForbidden
	}
	return err
}

// claim 预发号按版受理，竞争失败交调用方回滚并查原命令。
func (in EntryRegistration) claim(ctx context.Context, tx *ent.Tx, row *ent.HcmPerRegistration) (*ent.HcmPerRegistration, error) {
	if row != nil {
		// 已核主体或已归属的登记不得被重传替换；合并旧档只接受核准归并链。
		if row.IssueBookID != in.Book || row.ScopeDigest != in.ScopeDigest || row.IssuerMember != int64(in.Issuer) ||
			(row.CompanyKey != nil && *row.CompanyKey != in.Company) || row.CaseID != nil || row.AliasID != nil {
			return nil, accountwrite.ErrForbidden
		}
		if err := in.claimSubject(ctx, tx, row); err != nil {
			return nil, err
		}
		return tx.HcmPerRegistration.UpdateOne(row).Where(reg.Version(row.Version)).AddVersion(1).SetCompanyKey(in.Company).
			SetSubjectKey(in.Subject).SetVerifiedRef(in.VerifiedRef).SetBodyDigest(in.BodyDigest).SetCaseID(in.Case).SetState("ACCEPTED").Save(ctx)
	}
	// 手工发单可以在同一事务内新建登记。
	return tx.HcmPerRegistration.Create().SetTenantID(int64(in.Tenant)).SetIssueBookID(in.Book).SetIssuerMember(int64(in.Issuer)).
		SetCompanyKey(in.Company).SetRegKey(in.Key).SetSubjectKey(in.Subject).SetVerifiedRef(in.VerifiedRef).
		SetBodyDigest(in.BodyDigest).SetScopeDigest(in.ScopeDigest).SetState("ACCEPTED").SetCaseID(in.Case).Save(ctx)
}

// claimSubject 同一登记只能由原主体或已核准归并到的保留人领取。
func (in EntryRegistration) claimSubject(ctx context.Context, tx *ent.Tx, row *ent.HcmPerRegistration) error {
	if row.SubjectKey == in.Key || row.SubjectKey == in.Subject {
		return nil
	}
	ok, err := mergedSubject(ctx, tx, subjectMerge{Tenant: in.Tenant, OldKey: row.SubjectKey, NewKey: in.Subject})
	if err != nil {
		return err
	}
	if !ok {
		return accountwrite.ErrForbidden
	}
	return nil
}

// attach 禁登开户、本人关联和通知意图不单独提交。
func (in EntryRegistration) attach(ctx context.Context, tx *ent.Tx, row *ent.HcmPerRegistration) error {
	access := tx.HcmPerEntryAccess.Create().SetTenantID(row.TenantID).SetBookID(in.Book).SetRegistrationID(row.ID).SetCaseID(in.Case)
	// 原账号逐项核对成员与绑定，无权改密。
	if in.Owner != nil {
		if err := in.reuseAccount(ctx, tx, access, row.TenantID); err != nil {
			return err
		}
	} else if err := in.pending(ctx, tx, access); err != nil {
		return err
	}
	// 只在本人关联已写入后创建通知。
	saved, err := access.Save(ctx)
	if err != nil {
		return err
	}
	return in.notify(ctx, tx, saved)
}

// reuseAccount 核对原账号及所有公司的在职状态，避免误作专号。
func (in EntryRegistration) reuseAccount(ctx context.Context, tx *ent.Tx, access *ent.HcmPerEntryAccessCreate, tenant int64) error {
	if in.PendingSource != 0 {
		return in.pendingAgain(ctx, tx, access)
	}
	employment := entryEmployment{tenant: tenant, key: in.Subject, at: in.At}
	employed, err := employment.employed(ctx, tx)
	if err != nil {
		return err
	}
	// 已有本人绑定只按锁内工作重新核实可用状态。
	epoch, err := in.ownerEpoch(ctx, tx, employed)
	if err != nil {
		return err
	}
	access.SetUserID(int64(in.Owner.User)).SetMemberID(int64(in.Owner.Member)).SetEpoch(epoch).
		SetState("WRITABLE").SetDedicated(!employed).SetBindingID(in.Owner.Binding)
	return nil
}

// pending 新账号不绑定正式人员。
func (in EntryRegistration) pending(ctx context.Context, tx *ent.Tx, access *ent.HcmPerEntryAccessCreate) error {
	uid, err := accountwrite.CreatePending(ctx, tx, accountwrite.EntryAccount{Tenant: in.Tenant, Login: in.Login, Name: in.Name, At: in.At})
	if err != nil {
		return err
	}
	// 新建主成员没有授权，无正式绑定前不得读写。
	member, err := tx.Membership.Query().Where(membership.UserID(uid), membership.TenantID(in.Tenant), membership.IsPrimary(true)).OnlyID(ctx)
	if err != nil {
		return err
	}
	access.SetUserID(int64(uid)).SetMemberID(int64(member)).SetEpoch(1).SetState("PENDING").SetDedicated(true)
	return nil
}

// notify 只投递受控引用，通知不携带激活票据或资料。
func (in EntryRegistration) notify(ctx context.Context, tx *ent.Tx, access *ent.HcmPerEntryAccess) error {
	ref := "entry:" + strconv.FormatInt(access.ID, 10)
	return tx.HcmPerDelivery.Create().SetTenantID(access.TenantID).SetBookID(in.Book).SetCommandID(in.Command).
		SetKind("NOTIFY").SetInstructionKey(ref).SetTargetRef(ref).SetPayloadDigest(in.BodyDigest).
		SetState("PENDING").SetNextAt(in.At).Exec(ctx)
}
