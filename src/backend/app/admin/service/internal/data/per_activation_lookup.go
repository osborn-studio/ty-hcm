// 激活预查只按单次摘要定位账号，完整代次和登记核对仍在人事锁内重做。
package data

import (
	"context"
	"sort"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	entry "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
)

// activationTTL 单次凭据自当面核实起的有效时间。
const activationTTL = 24 * time.Hour

// ActivationAccount 锁内发现的待激活账号及本次命令。
type ActivationAccount struct {
	Tenant   uint32    // 企业
	User     uint32    // 待激活账号
	Operator uint32    // 当面核实人
	Command  int64     // 本次命令
	At       time.Time // 锁内办理时刻
}

// valid 核实人、命令、时刻和被激活账号缺一不可。
func (in ActivationAccount) valid() bool {
	return in.Tenant != 0 && in.User != 0 && in.Operator != 0 && in.Command > 0 && !in.At.IsZero()
}

// LocateActivation 只按当前未消费票据定位账号，用于页面不携带账号的本人入口。
func LocateActivation(ctx context.Context, c *ent.Client, number int64, token string) (Activation, error) {
	if c == nil || number <= 0 || token == "" {
		return Activation{}, accountwrite.ErrForbidden
	}
	row, err := c.UserCredential.Query().Where(cred.ActivateTokenHash(ticketDigest(token)), cred.IssueNo(number),
		cred.ActivateTokenUsedAtIsNil(), cred.DeletedAtIsNil(), cred.IsPrimary(true)).Only(ctx)
	// 不存在、已用或摘要不符都不暴露额外信息。
	if ent.IsNotFound(err) {
		return Activation{}, accountwrite.ErrForbidden
	}
	if err != nil {
		return Activation{}, err
	}
	if row.TenantID == nil || *row.TenantID == 0 || row.UserID == nil || *row.UserID == 0 || row.IssueEpoch == nil || *row.IssueEpoch <= 0 {
		return Activation{}, accountwrite.ErrForbidden
	}
	return Activation{Tenant: *row.TenantID, User: *row.UserID, Epoch: *row.IssueEpoch}, nil
}

// PendingActivation 在锁内重核待激活账号、当前代次、全部未失效入口及同一已核主体。
func PendingActivation(ctx context.Context, tx *ent.Tx, in ActivationAccount) (Activation, error) {
	// 命令事务、账号、核实人和时刻缺一不可。
	if tx == nil || !in.valid() {
		return Activation{}, accountwrite.ErrInvalid
	}
	// 账号代次和全部未失效入口须在同一锁内复核。
	version, err := pendingEpoch(ctx, tx, in.Tenant, in.User)
	if err != nil {
		return Activation{}, err
	}
	rows, err := pendingAccess(ctx, tx, in)
	if err != nil {
		return Activation{}, err
	}
	if err = pendingShape(rows, version, in.At); err != nil {
		return Activation{}, err
	}
	// 所有原登记必须指向同一已核主体。
	subject, proof, err := pendingSubject(ctx, tx, in, rows)
	if err != nil {
		return Activation{}, err
	}
	return pendingBuild(ctx, tx, in, pendingProof{Version: version, Member: rows[0].MemberID, Subject: subject, Proof: proof})
}

// pendingProof 锁内核实的代次、主成员、主体和当面核实引用。
type pendingProof struct {
	Version int64  // 账号当前代次
	Member  int64  // 主成员
	Subject string // 已核主体
	Proof   string // 当面核实引用
}

// pendingBuild 组装锁内核实结果，并复核主成员仍是同一有效本人。
func pendingBuild(ctx context.Context, tx *ent.Tx, in ActivationAccount, p pendingProof) (Activation, error) {
	a := Activation{Tenant: in.Tenant, User: in.User, Operator: in.Operator, Command: in.Command, Epoch: p.Version,
		Subject: p.Subject, Proof: p.Proof, At: in.At, Expires: in.At.Add(activationTTL)}
	if err := a.checkMember(ctx, tx, p.Member); err != nil {
		return Activation{}, err
	}
	return a, nil
}

// pendingEpoch 账号必须是本企业的待激活状态，且代次控制行与入口一致。
func pendingEpoch(ctx context.Context, tx *ent.Tx, tenant, id uint32) (int64, error) {
	// 账号必须在当前企业且仍是待激活状态。
	_, err := tx.User.Query().Where(user.ID(id), user.TenantID(tenant), user.StatusEQ(user.StatusPending), user.DeletedAtIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return 0, accountwrite.ErrForbidden
		}
		return 0, err
	}
	// 代次控制行必须在锁内回读并保持正代次。
	e, err := tx.HcmAccountEpoch.Query().Where(epoch.ID(int64(id))).ForUpdate().Only(ctx)
	if err != nil {
		return 0, err
	}
	if e.Version <= 0 {
		return 0, accountwrite.ErrForbidden
	}
	return e.Version, nil
}

// pendingAccess 只取同企业、同账号且未失效的入口，歧义时整体拒绝。
func pendingAccess(ctx context.Context, tx *ent.Tx, in ActivationAccount) ([]*ent.HcmPerEntryAccess, error) {
	rows, err := tx.HcmPerEntryAccess.Query().Where(entry.TenantID(int64(in.Tenant)), entry.UserID(int64(in.User)),
		entry.StateNEQ("INVALID")).Order(ent.Asc(entry.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, accountwrite.ErrForbidden
	}
	return rows, nil
}

// pendingShape 每张入口都须是当前代次、专号、未绑定且未到期。
func pendingShape(rows []*ent.HcmPerEntryAccess, version int64, at time.Time) error {
	member := rows[0].MemberID
	for _, row := range rows {
		if row.Epoch != version || !row.Dedicated || row.BindingID != nil || row.State != "PENDING" || row.MemberID != member ||
			row.ExpiresAt != nil && !at.Before(*row.ExpiresAt) {
			return accountwrite.ErrForbidden
		}
	}
	return nil
}

// pendingSubject 所有原登记必须是同一已核主体，并保留当面核实引用。
func pendingSubject(ctx context.Context, tx *ent.Tx, in ActivationAccount, rows []*ent.HcmPerEntryAccess) (string, string, error) {
	list, err := pendingRegistrations(ctx, tx, in, rows)
	if err != nil {
		return "", "", err
	}
	key, err := pendingSubjectKey(rows, list)
	if err != nil {
		return "", "", err
	}
	return key, *list[0].VerifiedRef, nil
}

// pendingRegistrations 按入口逐张核对有效登记，缺单或未核不得放行。
func pendingRegistrations(ctx context.Context, tx *ent.Tx, in ActivationAccount, rows []*ent.HcmPerEntryAccess) ([]*ent.HcmPerRegistration, error) {
	// 收集本次全部入口的登记号，保持锁内顺序。
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.RegistrationID)
	}
	list, err := tx.HcmPerRegistration.Query().Where(reg.IDIn(ids...), reg.TenantID(int64(in.Tenant)),
		reg.StateIn("ACCEPTED", "VERIFIED"), reg.VerifiedRefNotNil(), reg.CaseIDNotNil()).Order(ent.Asc(reg.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	// 登记数量必须与入口一一对应，缺单时不得沿用其余。
	if len(list) != len(rows) {
		return nil, accountwrite.ErrForbidden
	}
	return list, nil
}

// pendingSubjectKey 只保留唯一主体，并核对入口与登记的原单归属。
func pendingSubjectKey(rows []*ent.HcmPerEntryAccess, list []*ent.HcmPerRegistration) (string, error) {
	subjects := map[string]bool{}
	for _, row := range list {
		// 每张已核登记必须有主体和核实引用。
		if strings.TrimSpace(row.SubjectKey) == "" || row.VerifiedRef == nil || strings.TrimSpace(*row.VerifiedRef) == "" {
			return "", accountwrite.ErrForbidden
		}
		subjects[row.SubjectKey] = true
	}
	// 多主体或入口归属不符都按整体拒绝。
	if len(subjects) != 1 || verifyEntryCases(rows, list) != nil {
		return "", accountwrite.ErrForbidden
	}
	keys := make([]string, 0, 1)
	for key := range subjects {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys[0], nil
}
