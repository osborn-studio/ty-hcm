// 受控重开只免再次填写声明，不继承本人确认；确认与当面核对复用代录的同版证据。
package perstore

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// ReissueBasis 新单受控来源，确认摘要仅在资料齐全且不需重填时冻结。
type ReissueBasis struct {
	Source       int64   // 原单
	Revision     int64   // 原结束修订
	Version      int64   // 原结束版本
	Episode      string  // 原报到键
	Day          string  // 核准日期
	Unsettled    []int64 // 未结事项
	Confirmation string  `json:",omitempty"` // 新单未变资料摘要，不是本人确认
}

// NeedsEntryConfirmation 代录和受控未变重开共用确认门槛，不改变实际填写来源。
func NeedsEntryConfirmation(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) (bool, error) {
	if row.FillMode == "PROXY" {
		return true, nil
	}
	return ReopenedEntry(ctx, tx, row)
}

// ReopenedEntry 普通本人单或修改后的重开稿不能绕过真实性声明。
func ReopenedEntry(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) (bool, error) {
	v, err := reopenedBasis(ctx, tx, row)
	return v.Edition > 0, err
}

// reopenedBasis 只从本修订的受控来源产生未确认状态，绝不复制旧本人结论。
func reopenedBasis(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) (proxyBasis, error) {
	if row == nil || row.Kind != "ENTRY" || row.FillMode != "SELF" {
		return proxyBasis{}, nil
	}
	// 只认本修订的重开来源凭据，没有凭据即普通本人单。
	proof, err := tx.HcmPerEvidence.Query().Where(e.TenantID(row.TenantID), e.BookID(row.BookID), e.RevisionID(row.RevisionID), e.EventKey("ENTRY_REISSUE")).Only(ctx)
	if ent.IsNotFound(err) {
		return proxyBasis{}, nil
	}
	if err != nil {
		return proxyBasis{}, err
	}
	// 没有冻结摘要的不取得例外。
	v, err := readReissueBasis(proof, row)
	if err != nil || v.Confirmation == "" {
		return proxyBasis{}, err
	}
	return v.confirmation(ctx, tx, row, proof)
}

// readReissueBasis 保留旧重开凭据的格式兼容，但没有冻结摘要的不取得例外。
func readReissueBasis(proof *ent.HcmPerEvidence, row *ent.HcmPerDocket) (ReissueBasis, error) {
	var v ReissueBasis
	if json.Unmarshal(proof.Basis, &v) != nil {
		return v, flow.ErrConflict
	}
	raw, err := json.Marshal(v)
	if err != nil || digest(raw) != proof.Digest {
		return v, flow.ErrConflict
	}
	// 资料改过以后不再享有重开例外，回到普通本人声明的规则。
	if v.Confirmation != "" && v.Confirmation != digest(row.Form) {
		v.Confirmation = ""
	}
	return v, nil
}

// confirmation 新单、来源结束版、登记与受理命令必须同属一个核准的重开关系。
func (v ReissueBasis) confirmation(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, proof *ent.HcmPerEvidence) (proxyBasis, error) {
	// 新单必须登记为来源单的更正。
	ok, err := tx.HcmCase.Query().Where(c.ID(row.CaseID), c.TenantID(row.TenantID), c.BookID(row.BookID), c.CorrectionOfID(v.Source)).Exist(ctx)
	if err != nil || !ok {
		return proxyBasis{}, flow.ErrConflict
	}
	// 来源结束版须在同一企业、主体下已经取消或终止。
	ok, err = tx.HcmPerDocket.Query().Where(d.TenantID(row.TenantID), d.BookID(row.BookID), d.CaseID(v.Source), d.RevisionID(v.Revision), d.Version(v.Version),
		d.CompanyKey(row.CompanyKey), d.OrgID(row.OrgID), d.SubjectKey(row.SubjectKey), d.StageIn("CANCELLED", "TERMINATED")).Exist(ctx)
	if err != nil || !ok || v.Source <= 0 || v.Version <= 0 {
		return proxyBasis{}, flow.ErrConflict
	}
	// 授权例外的命令须与本单登记一致。
	if err = v.registration(ctx, tx, row, proof); err != nil {
		return proxyBasis{}, err
	}
	record := per.ProxyRecord{Subject: row.SubjectKey, Clerk: proof.ActorKey, Recorded: proof.CreatedAt, Reopened: true,
		OwnerEpoch: row.OwnerEpoch, FillEpoch: row.FillEpoch, Edition: 1, Response: "UNCONFIRMED"}
	return proxyBasis{Record: record, Form: digest(row.Form), Kind: "REISSUE", Edition: 1}, nil
}

// registration 只有发单和重开来源共用的完成命令可授权本次例外。
func (v ReissueBasis) registration(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, proof *ent.HcmPerEvidence) error {
	reg, err := tx.HcmPerRegistration.Query().Where(g.TenantID(row.TenantID), g.CaseID(row.CaseID), g.IssueBookID(row.BookID), g.CompanyKey(row.CompanyKey), g.SubjectKey(row.SubjectKey)).Only(ctx)
	if err != nil {
		return err
	}
	cmd, err := tx.HcmCommand.Query().Where(m.ID(proof.CommandID), m.TenantID(row.TenantID), m.BookID(row.BookID)).Only(ctx)
	if err != nil {
		return err
	}
	if cmd.ActionCode != "PER_REISSUE" || cmd.Outcome != "COMPLETED" || cmd.ResultRef != reg.RegKey || cmd.ObjectKey != fmt.Sprintf("case:%d", v.Source) {
		return flow.ErrConflict
	}
	return nil
}

// EntryConfirmationAllowed 用于已核权的只读提示，任何来源错误都不开放当面核对。
func EntryConfirmationAllowed(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) bool {
	ok, err := NeedsEntryConfirmation(ctx, tx, row)
	return err == nil && ok
}

// ReopenedFormDigest 在新单已入库后冻结格式稳定的内容引用，不纳入办理状态。
func ReopenedFormDigest(row *ent.HcmPerDocket) string { return digest(row.Form) }
