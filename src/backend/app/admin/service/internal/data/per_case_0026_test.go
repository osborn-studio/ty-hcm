// 资料换版只引用上游已密封的资料，数据库用随机字节模拟密文，不实现加密。
package data

import (
	"context"
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"strings"
	"testing"
	"time"
)

// profileChange 同一人有两个公司的当前用途。
func profileChange(ctx context.Context, c *ent.Client, field string) ProfileAdoption {
	person := profilePerson(ctx, c, "profile-owner", nil)
	a := ProfileAdoption{Tenant: 1, Person: person.ID, Field: field, Command: 8, At: time.Now().UTC().Truncate(time.Second),
		Uses: []ProfileUse{{Book: 5, Work: 2, Company: "甲"}, {Book: 6, Work: 3, Company: "乙"}}}
	a.Secret = profileSecret(ctx, c, a)
	return a
}

// profileSecret 只模拟其他模块交付的密文行。
func profileSecret(ctx context.Context, c *ent.Client, a ProfileAdoption) int64 {
	return c.HcmPerSecret.Create().SetTenantID(a.Tenant).SetPersonID(a.Person).SetUID(rand.Text()).SetItem(a.Field).
		SetCommandID(a.Command).SetCipher([]byte(rand.Text())).SetKeyVersion(1).SetDigest(strings.Repeat("d", 64)).SaveX(ctx).ID
}

// firstProfile 采用已核准的首版资料。
func firstProfile(t *testing.T, ctx context.Context, c *ent.Client, a ProfileAdoption) *ent.HcmPerProfile {
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	p, err := AdoptProfile(ctx, tx, a)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	return p
}

// TestPER0026Adopt 原版与各自可用区间可追溯，旧版本不能再次覆盖现值。
func TestPER0026Adopt(t *testing.T) {
	ctx, c := entryDB(t)
	in := profileChange(ctx, c, "PHONE")
	old := firstProfile(t, ctx, c, in)
	in.Previous = old.ID
	in.Expected = old.Version
	in.At = in.At.Add(time.Hour)
	in.Command++
	in.Secret = profileSecret(ctx, c, in)
	next := firstProfile(t, ctx, c, in)
	require.Equal(t, int64(2), next.Edition)
	require.Equal(t, in.At, c.HcmPerProfile.GetX(ctx, old.ID).ActiveUntil.UTC())
	checkProfileUses(t, c, in, next)
	// 旧请求再次到达只能冲突。
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	_, err = AdoptProfile(ctx, tx, in)
	require.Error(t, err)
	require.NoError(t, tx.Rollback())
}

// checkProfileUses 原版两处截止，新版两处同时起效。
func checkProfileUses(t *testing.T, c *ent.Client, in ProfileAdoption, next *ent.HcmPerProfile) {
	rows := c.HcmPerRetention.Query().Order(ent.Asc("id")).AllX(t.Context())
	require.Len(t, rows, 4)
	for _, r := range rows {
		require.NotNil(t, r.SubjectKey)
		require.Equal(t, "profile-owner", *r.SubjectKey)
		if *r.ProfileID == in.Previous {
			require.Equal(t, in.At, r.UseUntil.UTC())
		} else {
			require.Equal(t, next.ID, *r.ProfileID)
			require.Equal(t, in.At, r.FromAt.UTC())
			require.Equal(t, in.Secret, r.SecretID)
			require.Nil(t, r.UseUntil)
		}
	}
}

// TestPER0026ForeignSecret 串企业、串人、串项与同一用途重复均失败。
func TestPER0026ForeignSecret(t *testing.T) {
	ctx, c := entryDB(t)
	original := profileChange(ctx, c, "PHONE")
	for _, edit := range []func(*ProfileAdoption){
		func(a *ProfileAdoption) { a.Tenant++ }, func(a *ProfileAdoption) { a.Person++ },
		func(a *ProfileAdoption) { a.Field = "NAME" }, func(a *ProfileAdoption) { a.Uses = []ProfileUse{a.Uses[0], a.Uses[0]} },
	} {
		in := original
		edit(&in)
		// 错误归属必须在原版落库前终止。
		tx, err := c.Tx(ctx)
		require.NoError(t, err)
		_, err = AdoptProfile(ctx, tx, in)
		require.Error(t, err)
		require.NoError(t, tx.Rollback())
	}
	require.Zero(t, c.HcmPerProfile.Query().CountX(ctx))
}
