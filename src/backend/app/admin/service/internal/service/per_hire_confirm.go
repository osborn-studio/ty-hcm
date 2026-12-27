// 0059 确认入口只传真实业务组和本人登记，每人一个独立发单事务。
package service

import (
	"context"
	"errors"
	"maps"
	"time"

	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ErrHireDeclined 仅表示已核实本次未办理，提交不明或原凭据矛盾不得使用。
var ErrHireDeclined = errors.New("本次确认未办理")

// HireKey 供受理事务按企业登记锁定并核对原件。不使用文件批号或行号作开户键。
type HireKey struct {
	Basis  directory.ImportPreflight // 原模板、首传、文件和范围
	Group  perstore.ImportGroup      // 0058 本次选组
	Person perfile.ImportIdentity    // 实际业务账套与本人
	Match  HireMatch                 `json:"-"` // 预检时核实的账号归属
}

// HireLock 同一事务中重新取回的身份、权限和命令证据。
type HireLock struct {
	Allowed bool                   // 重新核对 0012 全部范围、模板版本与原登记归属
	Legacy  bool                   // 旧来源只许回查
	At      time.Time              // 本组取得锁的实际时间
	Person  perfile.ImportIdentity // 当前登记
	Match   HireMatch              // 当前本人核实结论
	Attempt perstore.ImportAttempt // 同一登记下查到的原尝试或新受理组
	Receipt perstore.ImportReceipt // 已核原收件、尚未查明或明确未受理
}

// HireOrder 仅用于 0034 IssueService.Issue 的同事务适配，姓名和账号取登记，不接受密码。
type HireOrder struct {
	RequestID    string      // 已核实的企业原命令号
	Registration string      // 原企业登记号
	Mode         string      // 仅 SELF
	Row          perfile.Row `json:"-"` // 本人这一行的用工安排与工资，必须按原模板映射并密封
}

// HireIssuer 每次只给持锁回调使用，开户发单和原批 DRAFT 关联必须在同一事务。
type HireIssuer interface {
	Current(context.Context) (HireLock, error)
	Issue(context.Context, HireOrder) (perstore.ImportReceipt, error)
}

// HirePort 不在应用层自行持锁、发号或开户。回调出错必须回滚，提交不明时按登记号回查。
type HirePort interface {
	Recheck(directory.ImportPreflight, []perstore.ImportGroup) (map[int]bool, error)
	WithRegistration(context.Context, HireKey, func(HireIssuer) error) error
}

// HireResult 不回传工资、账号、口令或无权原单。
type HireResult struct {
	Key   string // 本次原组
	State string // 待填写、已收、核实、改走原单或未办理
	Case  int64  // 仅实际回执核权通过后提供
}

// Confirm 核对原预检快照及明选组。旧来源沿用原查询接口，禁止转入正式新写。
func (p HirePreview) Confirm(ctx context.Context, now time.Time, sel directory.ImportSelection, port HirePort) ([]HireResult, error) {
	if p.plan.Basis.Layout != perfile.HireLayout || port == nil {
		return nil, roles.ErrInvalid
	}
	selected, err := p.plan.Select(now, sel, port.Recheck)
	if err != nil {
		return nil, err
	}
	rows := p.byKey()
	// 单人失败不撤销其他已经受理的原组。
	out := make([]HireResult, 0, len(selected))
	for _, g := range selected {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		out = append(out, rows[g.Key].confirm(ctx, port, p.plan.Basis, g))
	}
	return out, nil
}

// byKey 选组按照原登记关联，不依赖界面行序。
func (p HirePreview) byKey() map[string]hireLine {
	rows := make(map[string]hireLine, len(p.lines))
	for _, v := range p.lines {
		rows[v.notice.Key] = v
	}
	return rows
}

// confirm 事务返回成功后才发布受理凭据。失联或结果不明时绝不盲目重试。
func (v hireLine) confirm(ctx context.Context, port HirePort, b directory.ImportPreflight, g directory.ImportChoice) HireResult {
	if v.notice.State != "" || !v.original(g.Unit) || !v.eligible(g) {
		return HireResult{Key: g.Key, State: "FAILED"}
	}
	k := HireKey{Basis: b, Group: g.Unit, Person: v.person, Match: v.match}
	var result HireResult
	err := port.WithRegistration(ctx, k, func(tx HireIssuer) error {
		var e error
		result, e = k.resume(ctx, tx, v.row, g)
		return e
	})
	// 记录原组供恢复程序核对，不将事务错误或敏感字段带回页面。
	if errors.Is(err, ErrHireDeclined) {
		return HireResult{Key: g.Key, State: "FAILED"}
	}
	if err != nil || result.Key != g.Key {
		return HireResult{Key: g.Key, State: "VERIFY"}
	}
	return result
}

// original 发单前重新按已选登记和原工作簿校验，不能用同一登记的其他安排替换。
func (v hireLine) original(g perstore.ImportGroup) bool {
	// 新人每组只有一个实际账套和一条原始业务行。
	if !g.Hire || len(g.Lines) != 1 || g.Lines[0].Row != v.row.Line || g.Book != v.person.Book {
		return false
	}
	// 以本次预检时的公司、登记、本人和原行复算，跨批换序仍按实际新行核验。
	original := perfile.ImportOriginal{Digest: v.row.Sum(), Identity: v.person}
	return g.Key == v.person.Origin(g.Tenant) && perfile.ImportDigest(g.Key, []perfile.ImportOriginal{original}) == g.Digest
}

// apply 取得登记锁后才读取当前命令，避免把预检结论当成最终事实。
func (k HireKey) apply(ctx context.Context, tx HireIssuer, row perfile.Row) (HireResult, error) {
	return k.resume(ctx, tx, row, directory.ImportChoice{})
}

// resume 锁内核对同一尝试，已收或已采用后即使误报未收也不能再次开户。
func (k HireKey) resume(ctx context.Context, tx HireIssuer, row perfile.Row, g directory.ImportChoice) (HireResult, error) {
	if tx == nil {
		return HireResult{}, roles.ErrConflict
	}
	locked, e := tx.Current(ctx)
	if e != nil {
		return HireResult{}, e
	}
	if g.Original != "" && (locked.Attempt.Ref.Attempt != g.Original || g.State != "SELECTED" && locked.Receipt.State == "VERIFIED_EMPTY") {
		return HireResult{}, roles.ErrConflict
	}
	return locked.confirm(ctx, tx, k, row)
}

// eligible 已收登记的账号可能已建立，只能核准身份后查原单，不能据此再走新人开户。
func (v hireLine) eligible(g directory.ImportChoice) bool {
	if g.State == "ACCEPTED" || g.State == "APPLIED" {
		return g.Original != "" && v.person.Subject != "" && v.match.Subject == v.person.Subject && v.match.Registration == v.person.RegKey && v.row.Values["入职登记号"] == v.person.RegKey
	}
	return g.State == "SELECTED" && v.bound()
}

// confirm 先重验原身份再读已收证据。无任何原收件时还须核对核实版与首次截止。
func (l HireLock) confirm(ctx context.Context, tx HireIssuer, k HireKey, row perfile.Row) (HireResult, error) {
	if !l.Allowed || l.Person != k.Person {
		return HireResult{}, errors.Join(ErrHireDeclined, roles.ErrForbidden)
	}
	action, err := l.Attempt.HireAction(k.Group, l.Receipt)
	if err != nil {
		return HireResult{}, err
	}
	// 已提交原单只读，改过内容只返回原单指引。
	if action != "ISSUE" {
		return readHire(k.Group.Key, action, l.Receipt.Case), nil
	}
	first := k.Basis.First
	if l.Legacy || l.Match != k.Match || l.At.Before(first) || !l.At.Before(first.Add(24*time.Hour)) {
		return HireResult{}, errors.Join(ErrHireDeclined, roles.ErrConflict)
	}
	return l.issue(ctx, tx, row)
}

// readHire 仅成功核验的原命令可以提供单号。
func readHire(key, action string, id int64) HireResult {
	result := HireResult{Key: key, State: action}
	if action == "ACCEPTED" || action == "APPLIED" {
		result.Case = id
	}
	return result
}

// issue 发给本人至待填写，正式工号和编制只在后续送审、到岗环节处理。
func (l HireLock) issue(ctx context.Context, tx HireIssuer, row perfile.Row) (HireResult, error) {
	row.Values = maps.Clone(row.Values)
	order := HireOrder{RequestID: l.Attempt.Ref.Attempt, Registration: l.Person.RegKey, Mode: "SELF", Row: row}
	receipt, err := tx.Issue(ctx, order)
	if err != nil {
		return HireResult{}, err
	}
	// DRAFT 用途、真实命令、业务账套、前件和原单修订须全部对应。
	if receipt.State != "ACCEPTED" || l.Attempt.Match(receipt) != nil {
		return HireResult{}, roles.ErrConflict
	}
	return HireResult{Key: l.Attempt.Ref.Key, State: "FILL", Case: receipt.Case}, nil
}
