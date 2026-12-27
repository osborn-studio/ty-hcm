// 同名共用入口按核对行来源适配器重建和取件，不写死入职原单类别。
package localdb

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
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

func init() {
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
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		return tx.HcmPerDocket.Update().SetKind("NAME_SRC_TEST").Exec(context.Background())
	}))
	source28.query = q.Query
	asset := f.db.Client.HcmPerAsset.GetX(f.ctx, id)
	secret := f.db.Client.HcmPerSecret.GetX(f.ctx, asset.SecretID)
	source28.files = []per.Original{{ID: asset.ID, Secret: secret.ID, UID: secret.UID, Category: asset.Category, Edition: asset.Edition,
		Scope: fmt.Sprintf("name/%d", q.Command.Review)}}
	a := f.nameAccess28(q, s)
	var files []per.Original
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		files, err = a.Files(f.ctx, tx)
		return err
	}))
	require.Equal(t, source28.files, files)
	// 来源当前资料变化时，即使适配器仍返回同一清单也不能继续取件。
	source28.query.Marker = q.Query.Marker
	source28.query.Name += "-changed"
	err := f.write(func(tx *ent.Tx) error {
		_, err := a.Files(f.ctx, tx)
		return err
	})
	require.Error(t, err)
}
