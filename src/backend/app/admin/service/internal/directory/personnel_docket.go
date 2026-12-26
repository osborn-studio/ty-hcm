// 人事原单的办理指针与冻结修订分开。只从数据库中按原单号查得当前登记。
package directory

import (
	"fmt"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// matchesDocket 双重核对当前修订关联。接手只能改新稿责任人，不能改写已送审的原始身份。
func (t *approvalTicket) matchesDocket(d *ent.HcmPerDocket) bool {
	c, r := t.record, t.row
	if d == nil || c == nil || r == nil || c.BusinessCode != "PER" || d.ID <= 0 || d.RootCaseID <= 0 || d.Version <= 0 {
		return false
	}
	if c.ID != r.CaseID || c.CurrentNo != r.RevisionNo || d.RevisionID != r.ID || d.CaseID != c.ID ||
		d.TenantID != r.TenantID || c.TenantID != r.TenantID || d.BookID != r.BookID || c.BookID != r.BookID {
		return false
	}
	// 门店来自原单，不从申请参数取。未建档时允许登记键，没有正式人员编号。
	if d.Kind != strings.ToUpper(r.FormKey) || d.CompanyKey != c.CompanyKey || d.OrgID <= 0 || fmt.Sprint(d.OrgID) != t.body.Store ||
		d.SubjectKey == "" || d.SubjectKey != strings.TrimSpace(d.SubjectKey) || d.OwnerEpoch <= 0 || d.FillEpoch <= 0 || d.MatchEpoch <= 0 {
		return false
	}
	if (d.RootCaseID == c.ID) != (d.ParentRevisionID == nil) {
		return false
	}
	if d.OwnerEpoch > 1 {
		// 已获准接手的原单保留最初提交身份，重送时按实际指派重验。
		return t.owners != nil && d.ID == t.owners.docket.ID && t.owners.forRevision(r) == t.Value.Owner && t.Value.Owner.BindingID > 0
	}
	return r.ApprovalState != "DRAFT" || d.OwnerBindingID == r.OwnerBindingID && d.OwnerMember == r.OwnerMemberID
}

// docketSnapshot 仅冻结版本、稳定引用和授权依据摘要，不把新的明文抄入原件。
type docketSnapshot struct {
	ID           int64  // 原办理记录。
	Root         int64  // 最初原单。
	Parent       int64  // 关联改动的原始修订。
	Version      int64  // 办理版本。
	OwnerEpoch   int64  // 经办代次。
	MatchEpoch   int64  // 查重代次。
	FillEpoch    int64  // 填写代次。
	Company      int64  // 经办公司资料版。
	Store        int64  // 经办门店资料版。
	OtherCompany int64  // 接收公司资料版。
	OtherStore   int64  // 接收门店资料版。
	Basis        string // 发起时的原始依据。
	Scope        string // 当前动作授权范围。
	Source       string // 申请根、修订与业务明细。
	Form         string // 本人、核实和原件的受控引用摘要。
}

// prepareDocket 仅在有办理登记的原单追加核验，旧审批不伪造登记。
func (t *approvalTicket) prepareDocket(action string) error {
	if t.owners == nil {
		return nil
	}
	d := t.owners.docket
	if !t.matchesDocket(d) || t.pool != nil && (t.pool.docket.ID != d.ID || t.pool.docket.Version != d.Version) {
		return ErrConflict
	}
	if action != "SUBMIT" {
		return nil
	}
	// 送审前读取实际版本，门店恢复沿用公司版也有独立的门店版号。
	basis, err := t.docketVersions(d)
	if err != nil {
		return err
	}
	t.docketBasis = basis
	return nil
}

// docketVersions 调动、支援须同一次查询中复核两侧公司与门店，不按当前选中账套替代。
func (t *approvalTicket) docketVersions(d *ent.HcmPerDocket) (*docketSnapshot, error) {
	companies := []string{d.CompanyKey}
	if p := t.body.Term; p != nil && p.Target != nil {
		if d.OtherOrgID == nil || fmt.Sprint(*d.OtherOrgID) != p.Target.Store {
			return nil, ErrConflict
		}
		companies = append(companies, p.Target.Company)
	} else if d.OtherOrgID != nil {
		return nil, ErrConflict
	}
	// 一笔读取覆盖全部已获授权的目标公司。
	versions, err := perstore.LoadFieldVersions(t.ctx, t.Tx.Client(), d.TenantID, companies)
	if err != nil {
		return nil, err
	}
	return t.resolveDocketVersions(d, versions, companies)
}

// resolveDocketVersions 缺任何一侧的生效配置即阻止提交。
func (t *approvalTicket) resolveDocketVersions(d *ent.HcmPerDocket, versions perstore.FieldVersions, companies []string) (*docketSnapshot, error) {
	v, ok := versions.Resolve(d.CompanyKey, d.OrgID)
	if !ok {
		return nil, ErrConflict
	}
	// 原件和版本一起进入本次凭据。
	s := t.docketProof(d)
	s.Company, s.Store = v.Company, v.Store
	if d.OtherOrgID != nil {
		o, found := versions.Resolve(companies[1], *d.OtherOrgID)
		if !found {
			return nil, ErrConflict
		}
		s.OtherCompany, s.OtherStore = o.Company, o.Store
	}
	return s, nil
}

// docketProof 时间只用来核实时效，凭据绑定真实授权及其范围，不能把每次预览时钟当作版本。
func (t *approvalTicket) docketProof(d *ent.HcmPerDocket) *docketSnapshot {
	q := t.approvalRequest(t.me, "entry", "submit", "DRAFT")
	q.At = time.Time{}
	return &docketSnapshot{ID: d.ID, Root: d.RootCaseID, Parent: valueOf(d.ParentRevisionID), Version: d.Version,
		OwnerEpoch: d.OwnerEpoch, FillEpoch: d.FillEpoch, MatchEpoch: d.MatchEpoch, Basis: d.BasisDigest,
		Scope:  orgDigest(q, d.CompanyKey, d.OrgID, d.OtherOrgID, t.me.Rows),
		Source: orgDigest(d.RootCaseID, d.CaseID, d.RevisionID, t.sourceKind(), t.body.Key, t.body.Version, t.body.Digest),
		Form:   orgDigest(d.SubjectKey, d.PersonID, d.EmploymentID, d.Stage, d.AllowedFields, d.Form)}
}
