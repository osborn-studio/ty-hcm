// 恢复归单槽位须与本次获准的更正范围和经办一致。
package service

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/directory"
)

// materialSlots 只返回上传回执中的原件号、版本和槽位，绝不直接读取文件。
func materialSlots(s *directory.ProfileSession, q data.MaterialDraftQuery) ([]*api.EntryOriginalRef, error) {
	o := s.Operator()
	q.Tenant, q.Book = int64(o.Actor.TenantID), o.Actor.BookID
	q.OwnerMember, q.OwnerBinding, q.At = int64(o.Actor.MembershipID), o.Binding, s.Now()
	rows, err := data.DraftOriginals(s.Context(), s.Tx(), q)
	if err != nil {
		return nil, err
	}
	var out []*api.EntryOriginalRef
	for _, row := range rows {
		out = append(out, &api.EntryOriginalRef{AssetId: fmt.Sprint(row.ID), Edition: fmt.Sprint(row.Edition), Category: row.Category, Sequence: row.Seq})
	}
	return out, nil
}
