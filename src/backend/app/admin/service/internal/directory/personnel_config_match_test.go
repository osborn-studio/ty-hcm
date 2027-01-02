// 录查重规则时子类必填，备齐检查要认得任何子类，否则录好了也一直说缺。
package directory

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// matchMissing 只看一家公司是否还缺查重规则。
func matchMissing(t *testing.T, company, spec string) bool {
	t.Helper()
	desc, err := perstore.DescribePolicy("MATCH", []byte(spec))
	require.NoError(t, err)
	for _, row := range companyMissing(company, 1, 1, []policyFact{{kind: "MATCH", key: "match-id", desc: desc}}) {
		if row.Code == "MATCH" {
			return true
		}
	}
	return false
}

// TestConfigMatchReady 本公司的查重规则录好后不再算缺。别家公司的规则不能抵扣。
func TestConfigMatchReady(t *testing.T) {
	const spec = `{"schemaVersion":1,"subtype":"CARD","companyKey":"co1","bookScope":[1],"orgScope":[4001],"zone":"Asia/Shanghai",
"business":"PER","basis":"B","type":"ID","normalization":"V1","markerVersion":1}`
	require.False(t, matchMissing(t, "co1", spec))
	require.True(t, matchMissing(t, "co2", spec))
}
