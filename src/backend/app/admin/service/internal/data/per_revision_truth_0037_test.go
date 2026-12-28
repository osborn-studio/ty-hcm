// 换版允许重建用途，不能转借声明或替换本人资料。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0037RevisionTruth 原声明仅在本人资料、件号和声明编号保持不变时有效。
func TestPER0037RevisionTruth(t *testing.T) {
	f := FormContent{Revision: 1, Truth: 7, Fields: map[string]FormValue{"phone": {Ref: 11, Edition: 1}},
		Card: per.Original{ID: 21, Secret: 22, Scope: "entry/1/card", Edition: 1}}
	a := &ent.HcmPerEvidence{RevisionID: 1, Basis: marshalProfileForm(t, f)}
	f.Revision, f.Card.Scope = 2, "entry/2/card"
	require.True(t, SameEntryDeclaration(a, f))
	f.Truth++
	require.False(t, SameEntryDeclaration(a, f))
	f.Truth--
	// 相同件号改了密文，或电话已换新版，都须再签。
	f.Card.Secret++
	require.False(t, SameEntryDeclaration(a, f))
	f.Card.Secret--
	f.Fields["phone"] = FormValue{Ref: 12, Edition: 2}
	require.False(t, SameEntryDeclaration(a, f))
}
