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

// TestPER0036ReadingBasis 本人声明和相邻项更新保留读数，换人、换件和改值必须重判。
func TestPER0036ReadingBasis(t *testing.T) {
	f := originals21(t)
	file := f.set.Files[0]
	c := Comparison{Asset: file.ID, Generation: 1, Value: SecretLink{ID: 1, Tenant: 1, UID: "first", Item: "NAME"}, Scope: "name"}
	d := &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 4, RevisionID: 6, Kind: "ENTRY", OwnerEpoch: 1, FillEpoch: 1, SubjectKey: "first"}
	// 保留同一项目的照片、密文和办理身份，只推进本人声明的版本。
	input := comparisonForm{Revision: d.RevisionID, Originals: f.set, Fields: map[per.PhotoField]Comparison{per.IDName: c}}
	original := readingBasis36(t, d, input)
	d.FillEpoch++
	d.BasisDigest = "declared"
	require.Equal(t, original, readingBasis36(t, d, input))
	// 更换经办、本人或原值均不能借用之前的提示。
	d.OwnerEpoch++
	require.NotEqual(t, original, readingBasis36(t, d, input))
	d.OwnerEpoch--
	d.SubjectKey = "second"
	require.NotEqual(t, original, readingBasis36(t, d, input))
	d.SubjectKey = "first"
	changedReading36(t, d, input, original)
}

// changedReading36 即使误用原代次，换密文和换原件版都不能匹配旧结果。
func changedReading36(t *testing.T, d *ent.HcmPerDocket, input comparisonForm, original string) {
	t.Helper()
	c := input.Fields[per.IDName]
	next := c
	next.Value.UID = "second"
	input.Fields[per.IDName] = next
	require.NotEqual(t, original, readingBasis36(t, d, input))
	// 原值未动而照片已换版时也须失效。
	input.Fields[per.IDName] = c
	input.Originals.Files[0].Edition++
	require.NotEqual(t, original, readingBasis36(t, d, input))
}

// readingBasis36 将测试照片和比对值按真实办理稿序列化，核对机器写入与读回的依据。
func readingBasis36(t *testing.T, d *ent.HcmPerDocket, input comparisonForm) string {
	t.Helper()
	raw, err := json.Marshal(input)
	require.NoError(t, err)
	d.Form = raw
	job, err := CurrentPhoto(d, per.IDName, "", "LOCAL")
	require.NoError(t, err)
	read, err := CurrentReadingPhoto(d, per.IDName, "")
	require.NoError(t, err)
	require.Equal(t, job.Basis, read.Basis)
	return read.Basis
}
