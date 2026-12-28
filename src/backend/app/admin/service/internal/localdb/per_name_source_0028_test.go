// 同名共用入口按核对行来源适配器重建和取件，不写死入职原单类别。
package localdb

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// testNameSource28 只用于证明共用入口会调用已注册的来源适配器。
type testNameSource28 struct {
	query data.CandidateQuery // 期望与核对行重建结果一致的查重条件
	files []per.Original      // 由该来源提供的可看原件
}

// source28 在测试包初始化时登记专用来源，不与启用名单实际类别冲突。
var source28 = &testNameSource28{}

// granted28 合成来源在进程内只登记一次，每次测试独立恢复授权。
var granted28 = &grantSource28{testNameSource28: source28}

// init 测试进程内登记专用来源，验证共用入口不依赖入职内置适配器。
func init() {
	if err := data.RegisterNameSource("TEST_GRANT_28", granted28); err != nil {
		panic(err)
	}
	if err := data.RegisterNameSource("NAME_SRC_TEST", source28); err != nil {
		panic(err)
	}
}

// Query 返回当前测试条件的查重定位，用于核对来源重建口径。
func (s *testNameSource28) Query(context.Context, *ent.Tx, data.NameSourceInput) (data.CandidateQuery, error) {
	return s.query, nil
}

// Candidates 本用例只验证原件路径，候选重建由实际来源测试覆盖。
func (s *testNameSource28) Candidates(context.Context, *ent.Tx, data.NameSourceInput, data.CandidateQuery) (perstore.CandidateSet, error) {
	return perstore.CandidateSet{}, nil
}

// Originals 返回来源适配器声明的可看清单，共用入口不得再查入职原单。
func (s *testNameSource28) Originals(context.Context, *ent.Tx, data.NameSourceInput, per.ViewRoute) ([]per.Original, error) {
	return s.files, nil
}

// TestPER0028NameSource 来源改为自注册适配器后，原件清单和核对任务仍走共用入口。
func TestPER0028NameSource(t *testing.T) {
	f := issuedGuard(t)
	q, s, raw := f.originals28(t)
	require.NotEmpty(t, raw)
	id := f.copy28(t, s, q, raw)
	// 原单类别换成本用例登记的来源，共用入口仍须按核对行找到它。
	f.setSourceKind28(t, "TEST_GRANT_28")
	source28.query, source28.files = q.Query, f.sourceFiles28(q, id)
	a := f.nameAccess28(q, s)
	require.Equal(t, source28.files, f.sourceFilesResult28(t, a))
	// 来源当前资料变化时，即使适配器仍返回同一清单也不能继续取件。
	source28.query.Name += "-changed"
	require.Error(t, f.sourceFilesError28(t, a))
}

// setSourceKind28 只改来源类别，核对行仍由正式路径生成。
func (f entryGuard) setSourceKind28(t *testing.T, kind string) {
	t.Helper()
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		return tx.HcmPerDocket.Update().SetKind(kind).Exec(context.Background())
	}))
}

// sourceFiles28 按当前资产和密文组装来源声明原件。
func (f entryGuard) sourceFiles28(q directory.NameReview, id int64) []per.Original {
	asset := f.db.Client.HcmPerAsset.GetX(f.ctx, id)
	secret := f.db.Client.HcmPerSecret.GetX(f.ctx, asset.SecretID)
	return []per.Original{{ID: asset.ID, Secret: secret.ID, UID: secret.UID, Category: asset.Category, Edition: asset.Edition,
		Scope: fmt.Sprintf("name/%d", q.Command.Review)}}
}

// sourceFilesResult28 读取适配器清单并返回。
func (f entryGuard) sourceFilesResult28(t *testing.T, a directory.NameOriginals) []per.Original {
	t.Helper()
	var files []per.Original
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		files, err = a.Files(f.ctx, tx)
		return err
	}))
	return files
}

// sourceFilesError28 断言当前资料变化后取件失败。
func (f entryGuard) sourceFilesError28(t *testing.T, a directory.NameOriginals) error {
	t.Helper()
	return f.write(func(tx *ent.Tx) error {
		_, err := a.Files(f.ctx, tx)
		return err
	})
}

// grantSource28 使用真实来源入口并可在传输中途撤销。
type grantSource28 struct {
	*testNameSource28                      // 同一套合成查重条件
	change            func(*per.ViewGrant) // 当前授权变化
}

// NameViewGrant 每块读取时再根据原任务装配来源。
func (s *grantSource28) NameViewGrant(_ context.Context, _ *ent.Tx, in data.NameSourceInput, r per.ViewRoute) (per.ViewGrant, error) {
	k := in.Command
	g := per.ViewGrant{Route: r, Member: k.Check.Grant.Member, Source: k.Check.Grant.Authority, Qualification: 1, Scope: k.Set.Basis, Allowed: true, Group: k.Set.Digest()}
	if s.change != nil {
		s.change(&g)
	}
	return g, nil
}

// sharedAccess28 与详情和结论的正式构造一致。
func sharedAccess28(q directory.NameReview, s data.SecretRepo) directory.NameOriginals {
	a := directory.OriginalAccess{Store: s}
	a.Workflow.Editor.Actor = q.Operator.Actor
	return a.NameViews(q)
}

// TestPER0028SourceGrant 非入职来源不能绕开逐次授权或替换目标。
func TestPER0028SourceGrant(t *testing.T) {
	f := issuedGuard(t)
	q, s, raw := f.originals28(t)
	id := f.copy28(t, s, q, raw)
	source28.query, source28.files = q.Query, f.sourceFiles28(q, id)
	f.setSourceKind28(t, "NAME_SRC_TEST")
	a := sharedAccess28(q, s)
	require.Error(t, f.sourceFilesError28(t, a))
	require.Error(t, f.sourceFilesError28(t, f.nameAccess28(q, s)))
	// 改用可授权的来源后，逐项验证错误授权和撤销。
	g := granted28
	t.Cleanup(func() { g.change = nil })
	f.setSourceKind28(t, "TEST_GRANT_28")
	f.wrongGrants28(t, a, g)
	f.revokedChunk28(t, a, g)
}

// wrongGrants28 禁止适配器跨单、跨人、跨用途返回授权。
func (f entryGuard) wrongGrants28(t *testing.T, a directory.NameOriginals, g *grantSource28) {
	for _, change := range []func(*per.ViewGrant){
		func(v *per.ViewGrant) { v.Route.Tenant++ }, func(v *per.ViewGrant) { v.Route.Case++ },
		func(v *per.ViewGrant) { v.Route.Revision++ }, func(v *per.ViewGrant) { v.Route.User++ },
		func(v *per.ViewGrant) { v.Route.Purpose = "APPROVAL" },
	} {
		g.change = change
		require.Error(t, f.sourceFilesError28(t, a))
	}
	g.change = nil
	require.Equal(t, g.files, f.sourceFilesResult28(t, a))
}

// revokedChunk28 首块交付后撤权，下一块不得传输。
func (f entryGuard) revokedChunk28(t *testing.T, a directory.NameOriginals, g *grantSource28) {
	req, err := a.Request(f.ctx, g.files[0].ID)
	require.NoError(t, err)
	content, err := a.Repo().Start(f.ctx, req)
	require.NoError(t, err)
	clear(content.Bytes)
	_, err = a.Repo().Continue(f.ctx, content.Ticket)
	require.NoError(t, err)
	g.change = func(v *per.ViewGrant) { v.Allowed = false }
	_, err = a.Repo().Continue(f.ctx, content.Ticket)
	require.Error(t, err)
}
