// 永久号仅允许在已经批准的建档事务内使用。没有独立的人员写入 HTTP 路由。
package perstore

import (
	"context"
	"encoding/json"
	"strconv"

	// 共用平台的事务和身份模型。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ConfirmNew 按企业锁、原单、来源、序列的顺序复核。调用方遇错必须回滚。
func (q Lookup) ConfirmNew(ctx context.Context, tx *ent.Tx, revision int64) (*ent.HcmPerPerson, error) {
	if tx == nil || q.Tenant < 1 || q.Book < 1 || q.Day.IsZero() || revision < 1 || q.Version < 1 || !keys(q.Key, q.Store) {
		return nil, roles.ErrInvalid
	}
	// 锁定企业后才允许判断是否已有同源结果，跨账套共用同一个锁。
	if _, err := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(q.Tenant)).ForUpdate().Only(ctx); err != nil {
		return nil, err
	}
	s, err := q.loadSource(ctx, tx.Client())
	if err != nil {
		return nil, err
	}
	if err = s.checkRevision(ctx, tx, revision); err != nil {
		return nil, err
	}
	return s.confirm(ctx, tx, revision)
}

// confirm 只接受无候选新人、独立核准同名异人或完全一致的本次事务重放。
func (s sourceSnapshot) confirm(ctx context.Context, tx *ent.Tx, revision int64) (*ent.HcmPerPerson, error) {
	hits, err := s.lookup(ctx, tx.Client())
	if err != nil {
		return nil, err
	}
	// 同名弱候选须在企业锁内重新核验独立批准，再按新人取号。
	if hits.outcome == "CANDIDATES" {
		if err = s.distinctAllowed(ctx, tx.Client(), hits); err != nil {
			return nil, err
		}
		return s.create(ctx, tx, revision)
	}
	if hits.outcome != "NONE" {
		return s.replay(hits, revision)
	}
	return s.create(ctx, tx, revision)
}

// checkRevision 只能使用同企业同账套当前已批准的建档版本，不能挪用别人的审批。
func (s sourceSnapshot) checkRevision(ctx context.Context, tx *ent.Tx, revision int64) error {
	r, err := tx.HcmRevision.Query().Where(hcmrevision.TenantID(s.Tenant), hcmrevision.BookID(s.Book),
		hcmrevision.ID(revision), hcmrevision.ApprovalState("APPROVED"), hcmrevision.FormKey("entry")).ForShare().Only(ctx)
	if err != nil {
		return err
	}
	// 以冻结快照为准，不使用客户端提供的公司和门店。
	var snap map[string]json.RawMessage
	if r.BusinessDate == nil || !r.BusinessDate.Equal(s.Day) || json.Unmarshal(r.Snapshot, &snap) != nil || !sameText(snap["fileDigest"], s.scope.FileDigest) || !sameText(snap["sourceKey"], s.Key) ||
		!sameText(snap["sourceVersion"], strconv.FormatInt(s.Version, 10)) || !sameText(snap["company"], s.scope.Company) ||
		!sameText(snap["store"], s.Store) {
		return roles.ErrConflict
	}
	_, err = tx.HcmCase.Query().Where(hcmcase.ID(r.CaseID), hcmcase.TenantID(s.Tenant), hcmcase.BookID(s.Book),
		hcmcase.BusinessCode("PER"), hcmcase.CompanyKey(s.scope.Company), hcmcase.CurrentNo(r.RevisionNo)).ForShare().Only(ctx)
	return err
}

// replay 只有原修订及两份完全相同的证据同时命中才回读已落库人员。
func (s sourceSnapshot) replay(h matches, rev int64) (*ent.HcmPerPerson, error) {
	if h.outcome != "UNIQUE" || len(h.people) != 1 {
		return nil, roles.ErrConflict
	}
	p := h.people[0]
	if p.OriginBookID != s.Book || p.RevisionID != rev || p.ProofRef != s.proof || p.State != "ACTIVE" || p.DisplayName != s.row.Name {
		return nil, roles.ErrConflict
	}
	// 仅重名、单个外部号命中或其他核验来源均不得认领。
	found := map[string]bool{}
	for _, v := range h.identifiers {
		if v.PersonID == p.ID && v.RevisionID == rev && v.ProofRef == s.proof {
			found[v.Kind] = true
		}
	}
	if !found["VERIFIED"] || !found["EXTERNAL"] {
		return nil, roles.ErrConflict
	}
	return p, nil
}

// takePersonNo 永久号只按当前企业有效的批准序列取用。
func (s sourceSnapshot) takePersonNo(ctx context.Context, tx *ent.Tx) (string, error) {
	rule, err := s.numberRule(ctx, tx.Client())
	if err != nil {
		return "", err
	}
	return NextNumber(ctx, tx, rule)
}

// create 在现有事务中取号、写档案及两条归属，不做外部调用。
func (s sourceSnapshot) create(ctx context.Context, tx *ent.Tx, rev int64) (*ent.HcmPerPerson, error) {
	number, err := s.takePersonNo(ctx, tx)
	if err != nil {
		return nil, err
	}
	key, err := s.personKey(ctx, tx, rev)
	if err != nil {
		return nil, err
	}
	// 外部来源另保留独立的外部标识。
	p, err := s.insertPerson(ctx, tx, rev, personNumbers{key, number})
	if err != nil {
		return nil, err
	}
	if err = s.bind(ctx, tx, p); err != nil {
		return nil, err
	}
	return p, nil
}

// personNumbers 永久号和已核主体各自独立，工号不参与档案键。
type personNumbers struct {
	key    string // 本人稳定键
	number string // 企业永久号
}

// insertPerson 正式登记和旧来源使用同一建档方法，各自核实编号政策及标识。
func (s sourceSnapshot) insertPerson(ctx context.Context, tx *ent.Tx, rev int64, n personNumbers) (*ent.HcmPerPerson, error) {
	return tx.HcmPerPerson.Create().SetTenantID(s.Tenant).SetOriginBookID(s.Book).SetRevisionID(rev).
		SetPersonKey(n.key).SetPersonNo(n.number).SetDisplayName(s.row.Name).SetState("ACTIVE").SetProofRef(s.proof).Save(ctx)
}

// bind 外部编号始终按公司和来源保留文本，核验键另以证件类型划域。
func (s sourceSnapshot) bind(ctx context.Context, tx *ent.Tx, p *ent.HcmPerPerson) error {
	base := func() *ent.HcmPerIdentifierCreate {
		return tx.HcmPerIdentifier.Create().SetTenantID(s.Tenant).SetOriginBookID(s.Book).SetRevisionID(p.RevisionID).
			SetPersonID(p.ID).SetValidFrom(s.Day).SetProofRef(s.proof)
	}
	external := base().SetKind("EXTERNAL").SetNamespace(s.scope.Company).SetSourceKey(s.scope.Domain).SetValueKey(s.row.External)
	verified := base().SetKind("VERIFIED").SetNamespace(s.row.DocumentType).SetSourceKey("verify").SetValueKey(s.row.Verified)
	return tx.HcmPerIdentifier.CreateBulk(external, verified).Exec(ctx)
}

// numbering 仅接受确定的规则字段，格式变更沿用核准序列。
type numbering struct {
	Company string `json:"company"` // 授权公司
	Series  string `json:"series"`  // 序列
	Prefix  string `json:"prefix"`  // 号码前缀
	Width   int    `json:"width"`   // 数字宽度
}

// numberRule 编号策略按建档业务日重读，不能采信预览时的旧配置。
func (s sourceSnapshot) numberRule(ctx context.Context, db *ent.Client) (NumberRule, error) {
	p, err := s.policy(ctx, db, "NUMBER", s.scope.Number)
	if err != nil {
		return NumberRule{}, err
	}
	var spec numbering
	if decode(p.Spec, &spec) != nil || spec.Company != s.scope.Company || !keys(spec.Series) {
		return NumberRule{}, roles.ErrConflict
	}
	return NumberRule{TenantID: s.Tenant, PolicyID: p.ID, Series: spec.Series, Prefix: spec.Prefix, Width: spec.Width}, nil
}
