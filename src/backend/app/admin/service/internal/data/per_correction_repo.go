// 现值按人和字段换版，跨公司工作仅切换各自可用区间。调用方持有人员锁并写审计。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProfileUse 一份在职工作在真实核准时刻取得的资料用途。
type ProfileUse struct {
	Book    int64      // 所属账套
	Company string     // 实际公司
	Work    int64      // 在职工作
	Until   *time.Time // 已知的实际使用截止
	Due     *time.Time // 独立清除期限
}

// ProfileAdoption 不含原文，调用方须先核定权限、审批或核对结果、密文及全部用途。
type ProfileAdoption struct {
	Keys     *SecretKeys  `json:"-"` // 受控资料库，仅在本事务核实采用的密文。
	Tenant   int64        // 企业
	Person   int64        // 已核根档案
	Field    string       // 整项类别
	Previous int64        // 当前资料标识，首版为零
	Expected int64        // 期望资料版本
	Secret   int64        // 上游已密封新值
	Revision *int64       // 独立修订，手机直改可空
	Command  int64        // 变更命令
	At       time.Time    // 实际办理时刻
	Uses     []ProfileUse // 全部受影响的在职工作
}

// AdoptProfile 旧资料、授权区间与新值在同一事务切换，任一失败调用方必须回滚。
func AdoptProfile(ctx context.Context, tx *ent.Tx, a ProfileAdoption) (*ent.HcmPerProfile, error) {
	if tx == nil || !a.valid() {
		return nil, roles.ErrInvalid
	}
	edition, err := a.closeCurrent(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 已归并到本档的旧档案同时停用同项旧版，否则原公司仍会读到旧值。
	if err = a.closeAliases(ctx, tx); err != nil {
		return nil, err
	}
	return a.install(ctx, tx, edition)
}

// install 新值必须是同一企业、人员和资料项的未清除密文。
func (a ProfileAdoption) install(ctx context.Context, tx *ent.Tx, edition int64) (*ent.HcmPerProfile, error) {
	value, err := tx.HcmPerSecret.Query().Where(s.ID(a.Secret), s.TenantID(a.Tenant), s.PersonID(a.Person), s.Item(a.Field),
		s.CipherNotNil(), s.PurgedAtIsNil(), s.EraseState("OPEN")).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	// 姓名查重与资料现值必须同时可见，写用途失败也一并回滚。
	if a.Field == "NAME" {
		if err = a.applyName(ctx, tx, value); err != nil {
			return nil, err
		}
	}
	row, err := tx.HcmPerProfile.Create().SetTenantID(a.Tenant).SetPersonID(a.Person).SetFieldCode(a.Field).
		SetActiveFrom(a.At).SetEdition(edition).SetSecretID(a.Secret).SetCommandID(a.Command).SetNillableRevisionID(a.Revision).Save(ctx)
	if err != nil {
		return nil, err
	}
	return row, a.addUses(ctx, tx, row.ID)
}

// valid 拒绝重复用途和未经独立修订的身份、工资卡修改。
func (a ProfileAdoption) valid() bool {
	if a.Tenant <= 0 || a.Person <= 0 || a.Secret <= 0 || a.Command <= 0 || a.At.IsZero() || len(a.Uses) == 0 {
		return false
	}
	switch a.Field {
	case "NAME", "ID", "CARD":
		if a.Revision == nil || *a.Revision <= 0 {
			return false
		}
	case "PHONE":
	default:
		return false
	}
	return a.validUses()
}

// validUses 排除重复工作及已过期用途。
func (a ProfileAdoption) validUses() bool {
	seen := map[int64]bool{}
	// 恢复时只从真实生效时刻开始，不追溯补权。
	for _, u := range a.Uses {
		if seen[u.Work] || u.Work <= 0 || u.Book <= 0 || u.Company == "" || u.Until != nil && !a.At.Before(*u.Until) || u.Due != nil && !a.At.Before(*u.Due) {
			return false
		}
		seen[u.Work] = true
	}
	return true
}

// closeCurrent 按版关闭唯一现行记录。已关闭的历史也不回用旧版号。
func (a ProfileAdoption) closeCurrent(ctx context.Context, tx *ent.Tx) (int64, error) {
	old, err := tx.HcmPerProfile.Query().Where(p.TenantID(a.Tenant), p.PersonID(a.Person), p.FieldCode(a.Field)).
		Order(ent.Desc(p.FieldEdition)).ForUpdate().First(ctx)
	if ent.IsNotFound(err) && a.Previous == 0 && a.Expected == 0 {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	// 已经没有现值时只允许明确补缺。
	if old.ActiveUntil != nil && !old.ActiveUntil.After(a.At) && a.Previous == 0 && a.Expected == 0 {
		return old.Edition + 1, nil
	}
	return a.endEdition(ctx, tx, old)
}

// endEdition 当前版本须命中且时间不得倒置。
func (a ProfileAdoption) endEdition(ctx context.Context, tx *ent.Tx, old *ent.HcmPerProfile) (int64, error) {
	if old.ID != a.Previous || old.Version != a.Expected || !old.ActiveFrom.Before(a.At) || old.ActiveUntil != nil {
		return 0, roles.ErrConflict
	}
	err := tx.HcmPerProfile.UpdateOne(old).Where(p.Version(a.Expected), p.ActiveUntilIsNil()).SetActiveUntil(a.At).AddVersion(1).Exec(ctx)
	if err != nil {
		return 0, err
	}
	return old.Edition + 1, a.closeUses(ctx, tx, old.ID)
}

// closeUses 只结束所列版本的工作用途，原单、历史和其他事项分别保留。
func (a ProfileAdoption) closeUses(ctx context.Context, tx *ent.Tx, ids ...int64) error {
	return tx.HcmPerRetention.Update().Where(r.TenantID(a.Tenant), r.ProfileIDIn(ids...), r.EmploymentIDNotNil(), r.CaseIDIsNil(),
		r.ScopeKeyHasPrefix("profile:"), r.FromAtLT(a.At), r.State("OPEN"), r.Or(r.UseUntilIsNil(), r.UseUntilGT(a.At))).
		SetUseUntil(a.At).AddVersion(1).Exec(ctx)
}

// addUses 一次批量建立本次资料的每份合法工作用途。
func (a ProfileAdoption) addUses(ctx context.Context, tx *ent.Tx, id int64) error {
	subject, err := profileSubject(ctx, tx, a.Tenant, a.Person)
	if err != nil {
		return err
	}
	bulk := make([]*ent.HcmPerRetentionCreate, 0, len(a.Uses))
	for _, u := range a.Uses {
		bulk = append(bulk, a.profileUse(tx, id, u).SetSubjectKey(subject))
	}
	return tx.HcmPerRetention.CreateBulk(bulk...).Exec(ctx)
}

// profileUse 资料换版与新工作开始共用工作用途键，截止与清除日均由对应的工作决定。
func (a ProfileAdoption) profileUse(tx *ent.Tx, id int64, u ProfileUse) *ent.HcmPerRetentionCreate {
	key := fmt.Sprintf("profile:%d:%s", u.Work, a.Field)
	return tx.HcmPerRetention.Create().SetTenantID(a.Tenant).SetBookID(u.Book).SetCompanyKey(u.Company).
		SetSecretID(a.Secret).SetProfileID(id).SetEmploymentID(u.Work).SetScopeKey(key).SetState("OPEN").
		SetFromAt(a.At).SetNillableUseUntil(u.Until).SetNillableDueAt(u.Due)
}

// profileSubject 工作用途和原单用途共用企业内已核实的人员主体。
func profileSubject(ctx context.Context, tx *ent.Tx, tenant, id int64) (string, error) {
	row, err := tx.HcmPerPerson.Query().Where(person.TenantID(tenant), person.ID(id)).Only(ctx)
	if err != nil {
		return "", err
	}
	if row.PersonKey == "" {
		return "", roles.ErrConflict
	}
	return row.PersonKey, nil
}
