// 启用名单复用有效根与已合并别名，在职范围只含当前生效工作。
package directory

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0060OpeningAliasAndOwner 已合并别名归当前根，未来生效工作不算现职。
func TestPER0060OpeningAliasAndOwner(t *testing.T) {
	ctx, db := dirEntFixture(t)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	root, alias := seedOpeningIdentity60(t, ctx, db)
	// 根与别名的现职公司合并，未来生效公司不计入。
	openingSeed60{t: t, ctx: ctx, db: db, now: now}.uses(root, alias)
	tx, err := db.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { require.NoError(t, tx.Rollback()) }()
	f := identityFixture60{ctx: ctx, tx: tx, now: now}
	x := f.session(root.ID, "co2", "co3", "co4")
	assertOpeningAlias60(t, x, root, alias)
}

// assertOpeningAlias60 核别名归当前根，现职公司只含当前生效的根与别名。
func assertOpeningAlias60(t *testing.T, x *openingSession, root, alias *ent.HcmPerPerson) {
	t.Helper()
	// 别名证件和原号均归当前有效根。
	if got, err := x.openingActivePerson(alias.ID); err != nil || got.ID != root.ID {
		t.Fatalf("别名证件未归当前根：%v %v", got, err)
	}
	if got, err := x.openingOwnerPerson(alias.PersonKey); err != nil || got.ID != root.ID {
		t.Fatalf("别名原号未归当前根：%v %v", got, err)
	}
	companies, err := x.activeOwnerCompanies()
	if err != nil || len(companies) != 1 || !companies["co2"] || companies["co3"] || companies["co4"] {
		t.Fatalf("在职公司范围错误：%v %v", companies, err)
	}
}

// seedOpeningIdentity60 建立有效根和一条已合并别名。
func seedOpeningIdentity60(t *testing.T, ctx context.Context, db *ent.Client) (*ent.HcmPerPerson, *ent.HcmPerPerson) {
	t.Helper()
	root := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(1).SetPersonKey("root-key").
		SetPersonNo("P0001").SetDisplayName("同名员工").SetState("ACTIVE").SetProofRef("proof-root").SaveX(ctx)
	alias := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(2).SetPersonKey("alias-key").
		SetPersonNo("P0002").SetDisplayName("同名员工").SetState("MERGED").SetCanonicalID(root.ID).SetProofRef("proof-alias").SaveX(ctx)
	return root, alias
}

// identityFixture60 只构造身份和在职范围方法需要的办理会话。
type identityFixture60 struct {
	ctx context.Context // 系统视图
	tx  *ent.Tx         // 当前测试事务
	now time.Time       // 锁内时刻
}

// session 按公司和原人构造最小启用会话，范围按公司键查询。
func (f identityFixture60) session(person int64, companies ...string) *openingSession {
	parts := make([]*openingSession, 0, len(companies))
	for _, company := range companies {
		// 每家公司各保留一份名单行。
		parts = append(parts, &openingSession{post: &ent.HcmPerPostVersion{EmployerKey: company}})
	}
	return &openingSession{importSession: &importSession{workSession: &workSession{ctx: f.ctx,
		Editor: roles.Editor{Tx: f.tx, AccountSnapshot: roles.AccountSnapshot{Now: f.now}}}},
		lookup: perstore.Lookup{Tenant: 1, Day: f.now.UTC().Truncate(24 * time.Hour)}, frozen: openingFrozen{Person: person}, parts: parts}
}

// openingSeed60 写入身份和在职用途所需的独立事务外测试数据。
type openingSeed60 struct {
	t   *testing.T      // 当前测试
	ctx context.Context // 系统视图
	db  *ent.Client     // 独立内存库
	now time.Time       // 参考时刻
}

// uses 写入根与别名的现职用途及一条未来生效用途。
func (s openingSeed60) uses(root, alias *ent.HcmPerPerson) {
	s.t.Helper()
	use := func(person int64, company string, from time.Time) {
		s.db.HcmPerStaffUse.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(1).SetCompanyKey(company).
			SetPersonID(person).SetOwnerID(1).SetRole("WORK").SetValidFrom(from).ExecX(s.ctx)
	}
	// 根和别名同一公司的现职合并，未来生效公司不能提前纳入。
	use(root.ID, "co2", s.now.AddDate(0, -1, 0))
	use(alias.ID, "co2", s.now.AddDate(0, -1, 0))
	use(root.ID, "co3", s.now.AddDate(0, 1, 0))
}

// TestPER0060OpeningOwnerDay 当地已经跨日的原工号仍可用于补缺，未来生效用途继续排除。
func TestPER0060OpeningOwnerDay(t *testing.T) {
	ctx, db := dirEntFixture(t)
	root, alias := seedOpeningIdentity60(t, ctx, db)
	day := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	openingSeed60{t: t, ctx: ctx, db: db, now: day.AddDate(0, 1, 0)}.uses(root, alias)
	tx, err := db.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { require.NoError(t, tx.Rollback()) }()
	// 上海 07:00 对应 UTC 前一日 23:00。
	f := identityFixture60{ctx: ctx, tx: tx, now: day.Add(-time.Hour)}
	x := f.session(root.ID, "co2", "co3", "co4")
	x.lookup.Day = day
	assertOpeningAlias60(t, x, root, alias)
}
