// 企业已核准的归并关系在审批、同名和策略核验中采用相同有效性判断。
package perstore

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
)

// TestPER0028AliasMap 目标缺失、归并未生效和循环关系均不得用于回避或冻结。
func TestPER0028AliasMap(t *testing.T) {
	root := &ent.HcmPerPerson{ID: 2, PersonKey: "root", State: "ACTIVE"}
	old := &ent.HcmPerPerson{ID: 1, PersonKey: "old", State: "MERGED", CanonicalID: &root.ID}
	aliases, err := AliasMap([]*ent.HcmPerPerson{old, root})
	require.NoError(t, err)
	require.Equal(t, "root", PolicyPerson("old", aliases))
	// 只按真正核准且有根的链路建立映射。
	_, err = AliasMap([]*ent.HcmPerPerson{old})
	require.ErrorIs(t, err, roles.ErrConflict)
	root.State, root.CanonicalID = "MERGED", &old.ID
	_, err = AliasMap([]*ent.HcmPerPerson{old, root})
	require.ErrorIs(t, err, roles.ErrConflict)
	root.State = "ACTIVE"
	_, err = AliasMap([]*ent.HcmPerPerson{old, root})
	require.ErrorIs(t, err, roles.ErrConflict)
	root.CanonicalID, old.CanonicalID = nil, nil
	_, err = AliasMap([]*ent.HcmPerPerson{old, root})
	require.ErrorIs(t, err, roles.ErrConflict)
}
