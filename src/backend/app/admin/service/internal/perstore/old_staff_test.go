// 目录可选，不一致的原册行不能作为核准依据。
package perstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0030OldStaffSource 缺件、匹配、同号异人、同号跨公司与期间冲突。
func TestPER0030OldStaffSource(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLAT_PER_SOURCE_DIR", dir)
	q := Lookup{Tenant: 1, Book: 1, Store: "4001"}
	row := evidence{Name: "合成员工", OriginalCompany: "co1", StaffNo: "0009", Observed: "2021-07-01"}
	raw, err := json.Marshal(row)
	require.NoError(t, err)
	a := approval{Book: "1", Store: q.Store, FileDigest: digest(raw)}
	f := OldStaffRecord{Company: "co1", Number: "0009", Name: row.Name, Period: orgfacts.Period{From: "2021-01-01", Until: "2022-01-01"}}
	require.NoError(t, q.compareOld(a, f))
	require.NoError(t, os.WriteFile(filepath.Join(dir, a.FileDigest+".json"), raw, 0600))
	require.NoError(t, q.compareOld(a, f))
	// 首个失效日不属于这段工作。
	f.Period.Until = row.Observed
	require.Error(t, q.compareOld(a, f))
	f.Period.Until, f.Name = "2022-01-01", "同号异人"
	require.Error(t, q.compareOld(a, f))
	f.Company = "co2"
	require.NoError(t, q.compareOld(a, f))
}
