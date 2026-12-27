// 0060 只在构造 0014 样本的首次写入时增加本线原件数据，不修改已冻结的受理记录。
package perstore

import (
	"context"
	"database/sql"
	"testing"

	core "entgo.io/ent"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// sqlite60 用独立内存库验证每一种拒绝和完整回滚。
func sqlite60(t *testing.T) *mirrorFixture14 {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })
	return seed60(t, client)
}

// postgres60 按 0014 相同的隔离库准备流程核实真实约束。
func postgres60(t *testing.T, raw string) *mirrorFixture14 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	return seed60(t, db.Client)
}

// seed60 仅对初始化时创建的原始镜像填入本线合成来源。
func seed60(t *testing.T, client *ent.Client) *mirrorFixture14 {
	t.Helper()
	x := originals60()
	client.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if m.Op() == core.OpCreate {
				originalFields60(m, x)
			}
			return next.Mutate(ctx, m)
		})
	})
	return newMirrorFixture14DB(t, client)
}

// originalFields60 按实际业务账套与表头后的物理行定位公司原号。
func originalFields60(m ent.Mutation, x OpeningSubmission) {
	switch v := m.(type) {
	case *ent.HcmPerItemMutation:
		i, _ := v.RowNo()
		v.SetRowNo(i + 1)
		v.SetSourceKey(x.Group.Rows[i-1].Origin)
		v.SetDigest(x.Originals[int(i)+1].Row.Sum())
	case *ent.HcmPerImportLineMutation:
		b, _ := v.BookID()
		v.SetStaffNo(x.Group.Rows[b-1].Number)
	default:
		// 主单、控制组和经办命令固定在同次尝试。
		mirrorFields60(m, x.Attempt.Ref)
	}
}

// mirrorFields60 受理时一并保存另一侧门店及已核文件摘要。
func mirrorFields60(m ent.Mutation, k ImportRef) {
	switch v := m.(type) {
	case *ent.HcmPerDocketMutation:
		if b, _ := v.BookID(); b == 1 {
			v.SetOtherOrgID(4003)
		}
	case *ent.HcmPerGroupMutation:
		v.SetState("ACCEPTED")
		v.SetGroupKey(k.Key)
		v.SetDigest(k.Digest)
	case *ent.HcmCommandMutation:
		if key, _ := v.RequestKey(); key == "maker" {
			v.SetRequestKey(k.Attempt)
		}
	}
}
