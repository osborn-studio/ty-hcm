// 激活预查只按单次摘要定位账号，完整代次和登记核对仍在人事锁内重做。
package data

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	event "go-wind-admin/app/admin/service/internal/data/ent/hcmperactivation"
	entry "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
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

// receiptKey 属于主凭据的已消费请求回执，不能作为平台激活依据。
const receiptKey = "perActivationReceipt"

// LocateActivation 仅供锁内核验尚未消费的完整票据。
func LocateActivation(ctx context.Context, c *ent.Client, number int64, token string) (Activation, error) {
	out, err := LocateActivationRequest(ctx, c, ActivationTicket{Number: number, Token: token}, "")
	if err != nil {
		return Activation{}, err
	}
	return withActivationRoute(ctx, c, out)
}

// LocateActivationRequest 先验主凭据，再返回可信企业与账号。已用凭据只允许原请求回查。
func LocateActivationRequest(ctx context.Context, c *ent.Client, ticket ActivationTicket, digest string) (Activation, error) {
	if c == nil || ticket.Number <= 0 || ticket.Token == "" {
		return Activation{}, accountwrite.ErrForbidden
	}
	row, err := locateCredential(ctx, c, ticket, digest)
	if err != nil {
		return Activation{}, err
	}
	// 只有未消费的主凭据能启动首次设密。
	out := Activation{Tenant: *row.TenantID, User: *row.UserID, Epoch: *row.IssueEpoch}
	if row.ActivateTokenUsedAt == nil {
		return out, nil
	}
	return usedActivationTarget(ctx, c, out, ticket.Number)
}

// locateCredential 票据摘要或原请求回执须唯一匹配同序号主凭据。
func locateCredential(ctx context.Context, c *ent.Client, ticket ActivationTicket, digest string) (*ent.UserCredential, error) {
	match := cred.And(cred.ActivateTokenHash(ticketDigest(ticket.Token)), cred.ActivateTokenUsedAtIsNil())
	// 锁内首次激活不提供回执摘要，因此不能匹配已消费凭据。
	if digest != "" {
		match = cred.Or(match, usedReceipt(digest))
	}
	row, err := c.UserCredential.Query().Where(match, cred.IssueNo(ticket.Number), cred.DeletedAtIsNil(), cred.IsPrimary(true)).
		Select(cred.FieldTenantID, cred.FieldUserID, cred.FieldIssueEpoch, cred.FieldActivateTokenUsedAt).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, accountwrite.ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	// 缺失企业、账号或代次时统一拒绝，不查询任何命令。
	if row.TenantID == nil || *row.TenantID == 0 || row.UserID == nil || *row.UserID == 0 || row.IssueEpoch == nil || *row.IssueEpoch <= 0 {
		return nil, accountwrite.ErrForbidden
	}
	return row, nil
}

// usedReceipt 只在票据已清空并记录使用时间后按同请求标记回查。
func usedReceipt(digest string) predicate.UserCredential {
	return cred.And(cred.ActivateTokenHashIsNil(), cred.ActivateTokenUsedAtNotNil(), func(s *sql.Selector) {
		s.Where(sqljson.ValueEQ(s.C(cred.FieldExtraInfo), receiptMarker(digest), sqljson.Path(receiptKey)))
	})
}

// withActivationRoute 补齐当前待入职入口的主人成员和账套。
func withActivationRoute(ctx context.Context, c *ent.Client, out Activation) (Activation, error) {
	rows, err := c.HcmPerEntryAccess.Query().Where(entry.TenantID(int64(out.Tenant)), entry.UserID(int64(out.User)),
		entry.StateNEQ("INVALID")).Order(ent.Asc(entry.FieldID)).All(ctx)
	if err != nil {
		return Activation{}, err
	}
	if len(rows) == 0 {
		return out, nil
	}
	// 只从待入职入口读取，不按全局账套猜测。
	out.Member, out.Book, err = activationRoute(rows)
	return out, err
}

// activationRoute 只从待入职入口取本代主成员与首个待入职单账套，不按全局最早启用账套猜测。
func activationRoute(rows []*ent.HcmPerEntryAccess) (uint32, int64, error) {
	member, book := rows[0].MemberID, rows[0].BookID
	// 主成员与账套必须有效。
	if member <= 0 || int64(uint32(member)) != member || book <= 0 {
		return 0, 0, accountwrite.ErrForbidden
	}
	// 多个入口只能属于同一主成员。
	for _, row := range rows {
		if row.MemberID != member {
			return 0, 0, accountwrite.ErrConflict
		}
	}
	return uint32(member), book, nil
}

// ActivationRoute 锁内读取当前待入职入口的主成员和账套，供命令域定位。
func ActivationRoute(ctx context.Context, tx *ent.Tx, tenant, user uint32) (Activation, error) {
	if tx == nil || tenant == 0 || user == 0 {
		return Activation{}, accountwrite.ErrForbidden
	}
	// 只查询未失效入口并按固定顺序取账套。
	rows, err := tx.HcmPerEntryAccess.Query().Where(entry.TenantID(int64(tenant)), entry.UserID(int64(user)),
		entry.StateNEQ("INVALID")).Order(ent.Asc(entry.FieldID)).All(ctx)
	if err != nil {
		return Activation{}, err
	}
	if len(rows) == 0 {
		return Activation{}, accountwrite.ErrForbidden
	}
	// 主成员和账套由同一批入口校验。
	member, book, err := activationRoute(rows)
	if err != nil {
		return Activation{}, err
	}
	return Activation{Tenant: tenant, User: user, Member: member, Book: book}, nil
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
	// 形状不一致时直接拒绝，不补选其他入口。
	if err = pendingShape(rows, version, in.At); err != nil {
		return Activation{}, err
	}
	return pendingVerified(ctx, tx, pendingState{in: in, version: version, rows: rows})
}

// pendingState 保存同一锁内已通过的账号、代次和入口快照。
type pendingState struct {
	in      ActivationAccount        // 锁内账号输入
	version int64                    // 账号当前代次
	rows    []*ent.HcmPerEntryAccess // 本代全部未失效入口
}

// pendingVerified 核对唯一已核主体并组装锁内激活依据。
func pendingVerified(ctx context.Context, tx *ent.Tx, state pendingState) (Activation, error) {
	// 所有原登记必须指向同一已核主体。
	subject, proof, err := pendingSubject(ctx, tx, state.in, state.rows)
	if err != nil {
		return Activation{}, err
	}
	// 账套和成员从同一批待入职入口读取。
	member, book, err := activationRoute(state.rows)
	if err != nil {
		return Activation{}, err
	}
	return pendingBuild(ctx, tx, state.in, pendingProof{Version: state.version, Member: member, Book: book, Subject: subject, Proof: proof})
}

// pendingProof 锁内核实的代次、主成员、主体和当面核实引用。
type pendingProof struct {
	Version int64  // 账号当前代次
	Member  uint32 // 主成员
	Book    int64  // 待入职单账套
	Subject string // 已核主体
	Proof   string // 当面核实引用
}

// pendingBuild 组装锁内核实结果，并复核主成员仍是同一有效本人。
func pendingBuild(ctx context.Context, tx *ent.Tx, in ActivationAccount, p pendingProof) (Activation, error) {
	a := Activation{Tenant: in.Tenant, User: in.User, Operator: in.Operator, Command: in.Command, Epoch: p.Version,
		Member: p.Member, Book: p.Book, Subject: p.Subject, Proof: p.Proof, At: in.At, Expires: in.At.Add(activationTTL)}
	if err := a.checkMember(ctx, tx, int64(p.Member)); err != nil {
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
	// 账号绑定只容纳 64 字节。超长核实引用原样保存在已核登记，绑定沿用登记编号回查。
	if len(*list[0].VerifiedRef) > 64 {
		return key, fmt.Sprintf("registration:%d", list[0].ID), nil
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

// usedActivationTarget 已用回执限定到本人、发行代次和序号对应的唯一消费事件。
func usedActivationTarget(ctx context.Context, c *ent.Client, a Activation, no int64) (Activation, error) {
	row, err := c.HcmPerActivation.Query().Where(event.TenantID(int64(a.Tenant)), event.UserID(int64(a.User)), event.OperatorID(int64(a.User)),
		event.Epoch(a.Epoch), event.IssueNo(no), event.Kind("USED")).Only(ctx)
	if ent.IsNotFound(err) {
		return Activation{}, accountwrite.ErrForbidden
	}
	if err != nil {
		return Activation{}, err
	}
	// 回执缺少有效命令时不得退回首次激活路径。
	if row.CommandID <= 0 {
		return Activation{}, accountwrite.ErrForbidden
	}
	a.Command = row.CommandID
	return a, nil
}
