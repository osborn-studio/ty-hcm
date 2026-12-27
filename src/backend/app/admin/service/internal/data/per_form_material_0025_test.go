// 验证本人填报不会截断已经归单的密文、照片和识别代次。
package data

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0025FormOriginals 真实 0021、0022 读取与本人表单同一份登记。
func TestPER0025FormOriginals(t *testing.T) {
	f := originals21(t)
	c := Comparison{Asset: f.set.Files[0].ID, Generation: 1}
	raw, err := json.Marshal(map[string]any{"offer": "42", "revision": 6, "originals": f.set, "comparisons": map[per.PhotoField]Comparison{per.IDType: c}})
	require.NoError(t, err)
	d := &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 4, RevisionID: 6, Kind: "ENTRY", OwnerEpoch: 1, FillEpoch: 1, Form: raw, AllowedFields: []byte(`["name"]`)}
	job, err := CurrentPhoto(d, per.IDType, "", "synthetic")
	require.NoError(t, err)
	form, err := decodeForm(d)
	require.NoError(t, err)
	// 只改相邻资料时，原照片、引用、依据和任务键均不改变。
	d.Form, err = json.Marshal(form.Content)
	require.NoError(t, err)
	set, err := DocketOriginals(d)
	require.NoError(t, err)
	require.Equal(t, f.set, set)
	next, err := CurrentPhoto(d, per.IDType, "", "synthetic")
	require.NoError(t, err)
	require.Equal(t, job, next)
}
