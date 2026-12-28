// 审批复核有候选时，即使编号完全相同也必须命中原组全部依据。
package perstore

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0028FrozenGroup 逐项变化保持候选编号不变，单项差异也不能沿用。
func TestPER0028FrozenGroup(t *testing.T) {
	row := Candidate{ID: 1, Root: 1, Person: "p", Owner: "p", Version: 1, RootVersion: 1, Photo: "AVAILABLE", Works: []int64{1}}
	set := CandidateSet{Tenant: 1, Book: 1, Revision: 1, Binding: 1, Epoch: 1, Basis: "basis", Subject: "me", Handlers: []string{"handler"}, Rows: []Candidate{row}}
	frozen := FrozenNames{Digest: set.Digest(), Source: set.Basis, People: []int64{1}}
	require.NotEmpty(t, frozen.Digest)
	// 复核使用从密封资料重查的完整候选摘要，禁止退回编号比较。
	h := FirstMatch{Outcome: "CANDIDATES", People: []*ent.HcmPerPerson{{ID: 1}}, SetDigest: frozen.Digest}
	op := new(Takeover)
	require.NoError(t, op.ConfirmNames(t.Context(), nil, h, frozen))
	for _, change := range groupChanges28() {
		latest := set
		latest.Rows = []Candidate{row}
		change(&latest)
		h.SetDigest = latest.Digest()
		require.Error(t, op.ConfirmNames(t.Context(), nil, h, frozen))
	}
}

// groupChanges28 每次只改一个来源，覆盖根版、原档、别名、归属、工作、本人资料和照片。
func groupChanges28() []func(*CandidateSet) {
	return []func(*CandidateSet){
		func(s *CandidateSet) { s.Rows[0].RootVersion++ },
		func(s *CandidateSet) { s.Rows[0].Version++ },
		func(s *CandidateSet) { s.Aliases = map[string]string{"p": "other"} },
		func(s *CandidateSet) { s.Rows[0].Owner = "other" },
		func(s *CandidateSet) { s.Rows[0].Works = []int64{2} },
		func(s *CandidateSet) { s.Basis = "other" },
		func(s *CandidateSet) { s.Rows[0].Photo = "PURGED" },
	}
}

// TestPER0028MissingFirstRows 首代冻结有成员时不能把整组缺行当成零候选。
func TestPER0028MissingFirstRows(t *testing.T) {
	require.Error(t, checkEmptyMembers([]nameMember{{ID: 1}}))
	require.NoError(t, checkEmptyMembers(nil))
}
