// 仅在没有新版名册的兼容期验证原主岗的固定单位。
package perstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// LegacyExitSeat 以原主岗而非最后一份更正的修订取原批准，不能从已退席位构造来源。
func LegacyExitSeat(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSegment, span orgfacts.Period) (SeatProof, error) {
	if s == nil || s.Kind != "PRIMARY" || s.ValidFrom.Format(time.DateOnly) > span.From {
		return SeatProof{}, orgfacts.ErrConflict
	}
	rev, err := tx.HcmRevision.Query().Where(r.TenantID(s.TenantID), r.BookID(s.OriginBookID), r.ID(s.RevisionID), r.ApprovalState("APPROVED")).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return SeatProof{}, orgfacts.ErrConflict
	}
	if err != nil {
		return SeatProof{}, err
	}
	// 从原修订受控字段还原旧件查证依据。
	q, err := exitSeatSource(s, rev)
	if err != nil {
		return SeatProof{}, err
	}
	return q.exitPolicy(ctx, tx, s.OccupancyKey, span)
}

// exitSeatSource 不把更正单号当成原岗位的来源。
func exitSeatSource(s *ent.HcmPerSegment, rev *ent.HcmRevision) (Lookup, error) {
	var body struct {
		Key, Version, Store, Segment string
		Data                         *api.PersonnelDraftData
	}
	if json.Unmarshal(rev.Payload, &body) != nil || body.Segment != s.SegmentNo || body.Store != fmt.Sprint(s.OrgID) || body.Data.GetOccupancyKey() != s.OccupancyKey {
		return Lookup{}, orgfacts.ErrConflict
	}
	// 现有雇佣经更正补过多次时仍取首次核准单位。
	version, err := per.RecordID(body.Version)
	if err != nil {
		return Lookup{}, orgfacts.ErrConflict
	}
	q := Lookup{Tenant: s.TenantID, Book: s.OriginBookID, Day: s.ValidFrom, Store: body.Store, Key: body.Key, Version: version}
	return q, nil
}

// exitPolicy policy 已含 PolicyForUse，批准的半开期间须覆盖全部恢复日期。
func (q Lookup) exitPolicy(ctx context.Context, tx *ent.Tx, key string, span orgfacts.Period) (SeatProof, error) {
	row, err := q.policy(ctx, tx.Client(), "APPROVAL", key)
	if errors.Is(err, roles.ErrNotFound) || errors.Is(err, roles.ErrConflict) {
		return SeatProof{}, orgfacts.ErrConflict
	}
	if err != nil {
		return SeatProof{}, err
	}
	if row.State != "LEGACY" || row.ValidFrom.Format(time.DateOnly) > span.From || row.ValidUntil != nil && (span.Until == "" || row.ValidUntil.Format(time.DateOnly) < span.Until) {
		return SeatProof{}, orgfacts.ErrConflict
	}
	return q.checkApprovedSeat(row, false)
}
