// 发单只以重新验过的原件和预发登记决定主体，客户端没有开户字段。
package service

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"strings"
)

// intakeRow 受控副本沿用预检和锁内复核的人员键。
type intakeRow struct {
	perfile.Row
	subject string // 实际发单主体
}

// intakeDesk 限本次确认使用，按登记找已核原行，结束即释放。
type intakeDesk struct {
	job  directory.IntakeJob  // 本次原件凭据
	rows map[string]intakeRow // 锁内复核时的受控副本
}

// confirmIntake 每组独立事务，回执只有当前有权且真正已收的原单。
func confirmIntake(ctx context.Context, j directory.IntakeJob, in *api.IntakeRequest) (*api.IntakeReply, error) {
	d := intakeDesk{job: j, rows: map[string]intakeRow{}}
	b := d.source(in.VerifiedNewRegistrations)
	sel := directory.ImportSelection{Snapshot: in.Snapshot, Keys: in.Keys}
	results, err := b.Confirm(ctx, sel, HireFiling{Check: d.check, Resolve: d.binding, Use: d.destination})
	if err != nil {
		return nil, err
	}
	out := &api.IntakeReply{State: "CHECKED"}
	// 对待核和拒绝行不提供其他单号。
	for _, v := range results {
		r := &api.IntakeLine{Key: v.Key, State: v.State}
		if v.Case > 0 {
			r.CaseId = fmt.Sprint(v.Case)
		}
		out.Lines = append(out.Lines, r)
	}
	return out, nil
}

// source 原件行来自本次确认仓储验签，按当前权限再次预检。
func (d intakeDesk) source(verified []string) HireWorkbook {
	b := intakeBook(d.job, verified)
	inspect := b.Inspect
	b.Inspect = func(ctx context.Context, tx *ent.Tx, rows []perfile.Row) (HireIndex, map[int]directory.ImportPermit, error) {
		x, p, err := inspect(ctx, tx, rows)
		for _, r := range rows {
			if f, ok := x.Index.Facts[r.Line]; ok {
				d.rows[f.Origin(x.Index.Tenant)] = intakeRow{r, f.Subject}
			}
		}
		return x, p, err
	}
	return b
}

// check 确认前重算原件摘要，防止选组号和物理行错配。
func (d intakeDesk) check(b directory.ImportPreflight, groups []perstore.ImportGroup) (map[int]bool, error) {
	ok := map[int]bool{}
	if b.Layout != perfile.HireLayout || fmt.Sprintf("%x", b.Digest) != d.job.Intake.Upload.Digest {
		return nil, roles.ErrConflict
	}
	for _, u := range groups {
		row := d.rows[u.Key]
		ok[row.Line] = len(u.Lines) == 1 && u.Lines[0].Row == row.Line && u.Book == d.job.Intake.Upload.Book
	}
	return ok, nil
}

// binding 空登录名才走平台专用开户锁。未经原账号归属核实的行不可进入。
func (d intakeDesk) binding(k HireKey) (HireBinding, error) {
	if k.Match.Login != "" || k.Match.Account != 0 || k.Match.Decision != "NEW" {
		return HireBinding{}, roles.ErrForbidden
	}
	login := "hire" + strings.ToLower(k.Group.Key[:20])
	b := HireBinding{Username: login}
	b.Related = func(context.Context, *ent.Tx) ([]uint32, error) { return nil, nil }
	b.Issuer = func(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) (HireIssuer, error) {
		x := &intakeIssuer{intakeDesk: d, k: k, tx: tx, at: s, login: login, row: d.rows[k.Group.Key].Row}
		return x, x.verify(ctx)
	}
	return b, nil
}

// intakeIssuer 只在本人的原件、账号、登记、原单事务内有效。
type intakeIssuer struct {
	intakeDesk                         // 当前原件
	k          HireKey                 // 本次被选组
	tx         *ent.Tx                 // 已加锁的事务
	at         roles.AccountSnapshot   // 实际办理时刻
	proof      string                  // 发单时重核的企业内安排引用
	login      string                  // 经平台锁定的登录名
	row        perfile.Row             // 该登记的原行
	reg        *ent.HcmPerRegistration // 预发登记
	attempt    perstore.ImportAttempt  // 首次或原尝试
}

// verify 不沿用预检时的授权、资料版和个人归属。
func (x *intakeIssuer) verify(ctx context.Context) error {
	e, err := x.job.IntakeEvidence(ctx, x.tx, []perfile.Row{x.row})
	if err != nil {
		return err
	}
	a := directory.ImportAuthority{Layout: perfile.HireLayout, Rows: e.Permits}
	idx, err := e.Index.Restrict(ctx, x.tx.Client(), a)
	if err != nil {
		return err
	}
	r := idx.Reviews[x.row.Line]
	if !r.Checked || r.VerifyPerson || x.k.Match.Verified > 0 && x.k.Match.Verified != r.RegistrationID || idx.Facts[x.row.Line] != x.k.Person {
		return roles.ErrForbidden
	}
	return x.lockRegistration(ctx)
}

// Current 没有前件时同事务冻结首次选择，有回执时只读原件账本。
func (x *intakeIssuer) Current(ctx context.Context) (HireLock, error) {
	lock := HireLock{At: x.at.Now, Allowed: true, Person: x.k.Person, Match: x.k.Match}
	var err error
	if x.reg.State == "VERIFIED" && x.reg.CaseID != nil {
		lock.Receipt, err = x.replay(ctx)
	} else {
		err = x.selectRow(ctx)
		lock.Receipt = perstore.ImportReceipt{Ref: x.attempt.Ref, State: "VERIFIED_EMPTY"}
	}
	lock.Attempt = x.attempt
	return lock, err
}

// destination 只归到本次发单的草稿，同命令记录个人原件引用。
func (d intakeDesk) destination(ctx context.Context, tx *ent.Tx, r perstore.ImportReceipt) (data.Adoption, error) {
	if len(r.Lines) != 1 {
		return data.Adoption{}, roles.ErrConflict
	}
	m := r.Lines[0].Mirror
	row := d.rows[r.Ref.Key]
	u := data.SecretUse{Tenant: r.Ref.Tenant, Book: r.Ref.Book, Command: m.Command, Case: r.Case, Company: d.job.Company, Subject: row.subject, Scope: "entry/import"}
	a := data.Adoption{Use: u}
	// 单人原件与原命令在同一个事件中可追溯。
	a.Bind = func(ctx context.Context, tx *ent.Tx, asset data.UploadedAsset) error {
		c, err := tx.HcmCommand.Get(ctx, u.Command)
		if err != nil {
			return err
		}
		return tx.HcmEvent.Create().SetTenantID(u.Tenant).SetBookID(u.Book).SetCommandID(c.ID).SetTraceID(c.TraceID).
			SetActorKey(c.ActorKey).SetObjectKey(c.ObjectKey).SetEventCode("PER_IMPORT_COPY").SetOutcome(c.Outcome).SetDetails([]byte(fmt.Sprintf("{\"asset\":%d}", asset.ID))).Exec(ctx)
	}
	return a, nil
}
