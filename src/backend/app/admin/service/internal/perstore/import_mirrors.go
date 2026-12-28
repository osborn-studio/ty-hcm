// 名单核对把 0058 的主库回执、解出的逐行原件和实际授权交给 0014，绝不代写业务事实。
package perstore

import (
	"context"
	"slices"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// OpeningOriginal 来自锁内验签的原件和岗位对应的稳定门店号，不能以页面名称反推门店。
type OpeningOriginal struct {
	Row   perfile.Row // 签认的物理行
	Store int64       // 业务主店
	Other int64       // 同行还涉及的接收店，无则为零
}

// OpeningCheckRef 每个账套必须在本事务中有独立核对命令和原期望版。
type OpeningCheckRef struct {
	Version int64 // 待核版号
	Command int64 // 已受理的核对命令
}

// OpeningSubmission 只供同一人员锁事务内的核对使用，不接收前端组装的凭据。
type OpeningSubmission struct {
	Attempt   ImportAttempt             // 选组尝试
	Receipt   ImportReceipt             // 命令实查结果
	Group     OpeningGroup              // 已核准全量工作、本人和两份真实授权
	Originals map[int]OpeningOriginal   // 按冻结原文件行号
	Checks    map[int64]OpeningCheckRef // 按业务账套
	Binding   int64                     // 核对者本次实名绑定
}

// Approve 仅在调用方锁内重验在办和号码后落独立决定。返回错误必须回滚整笔事务。
func (x OpeningSubmission) Approve(ctx context.Context, tx *ent.Tx, a roles.Actor) (string, error) {
	if _, err := x.Group.Plan(); err != nil {
		return "", err
	}
	return x.decide(ctx, tx, a, mirrorVerdict{state: "APPROVED"})
}

// Return 必须核全两侧授权及当前原件，不能以在办冲突为由绕过回避规则。
func (x OpeningSubmission) Return(ctx context.Context, tx *ent.Tx, a roles.Actor, reason string) (string, error) {
	if err := x.Group.valid(); err != nil {
		return "", err
	}
	if x.Group.Decide(x.Receipt.State, "RETURN").Action != "RETURN" {
		return "", roles.ErrConflict
	}
	return x.decide(ctx, tx, a, mirrorVerdict{state: "RETURNED", reason: reason})
}

// decide 整组核对只对同次受理且从未采用的明细落一份决定。
func (x OpeningSubmission) decide(ctx context.Context, tx *ent.Tx, a roles.Actor, v mirrorVerdict) (string, error) {
	k := x.Attempt.Ref
	// 每份决定只对应已受理、尚未采用的一次完整尝试。
	if tx == nil || k.Tenant != int64(a.TenantID) || k.Book != a.BookID || x.Receipt.State != "ACCEPTED" || len(x.Originals) != len(x.Attempt.Items) {
		return "", roles.ErrConflict
	}
	l, err := LoadImportLedger(ctx, tx.Client(), []ImportRef{k})
	if err != nil {
		return "", err
	}
	// 同键全部行、原件摘要、本人和各账套子命令须同时匹配。
	if !l.ConfirmsOpening(x.Attempt, x.Receipt, x.Group) {
		return "", roles.ErrConflict
	}
	rows, err := x.mirrors(ctx, tx, l, a)
	if err != nil {
		return "", err
	}
	return v.decide(ctx, tx, a, rows)
}

// mirrors 批量核对主单两侧和真实成员，一次交接所有账套。
func (x OpeningSubmission) mirrors(ctx context.Context, tx *ent.Tx, l ImportLedger, a roles.Actor) ([]MirrorReview, error) {
	ds, err := x.dockets(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 先按公司归集已核范围，同公司重复工作已由名单计划拒绝。
	current := map[string]per.ActionArea{}
	for _, r := range x.Group.Rows {
		current[r.Area.Company] = r.Area
	}
	m := openingIndex{ledger: l, dockets: ds, areas: current, actor: a}
	rows, err := m.collect(x)
	if err != nil {
		return nil, err
	}
	// 逐账套经办及当前核对账号不得借用其他成员的绑定。
	if err = x.identities(ctx, tx, a, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// dockets 以本组原修订为限读取门店键，不带表单原文。
func (x OpeningSubmission) dockets(ctx context.Context, tx *ent.Tx) (map[int64]*ent.HcmPerDocket, error) {
	ids := make([]int64, 0, len(x.Receipt.Lines))
	for _, r := range x.Receipt.Lines {
		ids = append(ids, r.Mirror.Revision)
	}
	// 每个修订仅允许一份真实主单。
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(x.Attempt.Ref.Tenant), d.RevisionIDIn(ids...)).
		Select(d.FieldRevisionID, d.FieldOrgID, d.FieldOtherOrgID, d.FieldCompanyKey).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]*ent.HcmPerDocket{}
	for _, row := range rows {
		if out[row.RevisionID] != nil {
			return nil, roles.ErrConflict
		}
		out[row.RevisionID] = row
	}
	return out, nil
}

// openingIndex 所有数据均取同一业务事务，禁止逐行访问数据库。
type openingIndex struct {
	ledger  ImportLedger                // 已核明细
	dockets map[int64]*ent.HcmPerDocket // 真实主单
	areas   map[string]per.ActionArea   // 各公司主岗
	actor   roles.Actor                 // 已选账的原核对人
}

// collect 按业务账套聚合原件，禁止用其他公司或账套补齐空镜像。
func (m openingIndex) collect(x OpeningSubmission) ([]MirrorReview, error) {
	byBook := map[int64]int{}
	var rows []MirrorReview
	for _, v := range m.ledger.rows[x.Attempt.Ref.Group] {
		line, err := m.line(v, x.Originals[int(v.RowNo)])
		if err != nil {
			return nil, err
		}
		// 仅在该账套第一行建立共用核对修订。
		i, ok := byBook[v.BookID]
		if !ok {
			i = len(rows)
			byBook[v.BookID] = i
			rows = append(rows, x.review(v, m.ledger.reviews[importID(v.ReviewID)], m.actor))
		}
		rows[i].Lines = append(rows[i].Lines, line)
	}
	if len(rows) != len(x.Checks) || len(rows) == 0 || !m.anchored(rows) {
		return nil, roles.ErrConflict
	}
	return rows, nil
}

// line 将冻结原件按物理行号、原件号、公司、店和同次镜像重新配对。
func (m openingIndex) line(v *ent.HcmPerImportLine, s OpeningOriginal) (MirrorLine, error) {
	row, item := s.Row, m.ledger.items[v.ItemID]
	if v.State != "PENDING" || row.Tab != string(perfile.OpeningLayout) || row.Line != int(v.RowNo) || len(row.Issues) != 0 || row.Sum() != item.Digest {
		return MirrorLine{}, roles.ErrConflict
	}
	// 完整列和公司原号已经预检，复核时仍禁止跨公司和跨店套用。
	docket := m.dockets[importID(v.RevisionID)]
	if !s.matches(docket, m.areas[v.CompanyKey]) || m.areas[v.CompanyKey].Book != v.BookID || row.Values["公司"] != v.CompanyKey || row.Values["原工号"] != *v.StaffNo {
		return MirrorLine{}, roles.ErrConflict
	}
	a := MirrorArea{Book: v.BookID, Company: v.CompanyKey, Store: s.Store}
	line := MirrorLine{Line: v.ID, Item: item.ID, Digest: item.Digest, Areas: []MirrorArea{a}}
	if s.Other != 0 {
		a.Store = s.Other
		line.Areas = append(line.Areas, a)
	}
	return line, nil
}

// anchored 每份镜像仍须至少有一条主单公司及主店的实际业务行，不能凭外公司行虚设主单。
func (m openingIndex) anchored(rows []MirrorReview) bool {
	for _, r := range rows {
		d := m.dockets[r.Revision.Revision]
		if d == nil || !slices.ContainsFunc(r.Lines, func(line MirrorLine) bool {
			return len(line.Areas) > 0 && line.Areas[0].Company == d.CompanyKey && line.Areas[0].Store == d.OrgID
		}) {
			return false
		}
	}
	return true
}

// matches 单头只给本公司行提供接收店依据，其他公司按自己获核的主岗和实际店核验。
func (s OpeningOriginal) matches(v *ent.HcmPerDocket, a per.ActionArea) bool {
	if v == nil || s.Store <= 0 || strconv.FormatInt(s.Store, 10) != a.Store {
		return false
	}
	if v.CompanyKey != a.Company {
		return s.Other == 0
	}
	return s.Store == v.OrgID && s.Other >= 0 && s.Other != s.Store && s.Other == importID(v.OtherOrgID)
}

// review 经办身份来自原待核记录，核对人取当前账号，授权不由本次文件反推。
func (x OpeningSubmission) review(v *ent.HcmPerImportLine, r *ent.HcmPerReview, a roles.Actor) MirrorReview {
	q, c := x.Group.Review, x.Checks[v.BookID]
	ref := MirrorRevision{Tenant: v.TenantID, Book: v.BookID, Group: v.GroupID, Case: importID(v.CaseID), Revision: r.RevisionID, Expected: c.Version}
	// 处理过本单的人不能在另一本账套作为独立核对人。
	return MirrorReview{Revision: ref, Excluded: slices.Concat(q.Members, q.Candidates),
		Maker:   openingAuthority(q.Maker, v.BookID, MirrorAuthority{Member: r.MemberID, Binding: r.BindingID, Command: r.CommandID}),
		Checker: openingAuthority(q.Checker, v.BookID, MirrorAuthority{Member: int64(a.MembershipID), Binding: x.Binding, Command: c.Command})}
}

// openingAuthority 只投影当前真实单份授权的本账套部分，不用原件门店补足授权。
func openingAuthority(a per.ActionAuthority, book int64, out MirrorAuthority) MirrorAuthority {
	out.Actor, out.Principal, out.Action, out.Basis = a.Root, a.Principal, a.Action, a.Basis
	for _, area := range a.Areas {
		// 稳定门店键须能无损往返，不能使用同名店或带符号的别号。
		n, err := strconv.ParseInt(area.Store, 10, 64)
		if area.Book == book && n > 0 && err == nil && strconv.FormatInt(n, 10) == area.Store {
			out.Areas = append(out.Areas, MirrorArea{Book: book, Company: area.Company, Store: n})
		}
	}
	return out
}

// openingCompany 只有公司原号与该行冻结来源相符的名单，才可归入同账套其他公司的核对修订。
func openingCompany(v *ent.HcmPerImportLine, item *ent.HcmPerItem, row *mirrorLoaded) bool {
	if item == nil || v.StaffNo == nil || *v.StaffNo == "" || v.RegistrationID != nil || row.review.Kind != "REVIEW" || row.docket.Kind != "REVIEW" {
		return false
	}
	id := perfile.ImportIdentity{Company: v.CompanyKey, StaffNo: *v.StaffNo}
	return id.Origin(v.TenantID) == item.SourceKey
}
