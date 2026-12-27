// 后台扫描只从当前草稿办理稿派生待识别任务，并按版本、状态和租约去重。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// recognitionFields 与 0022 逐项核验字段保持固定顺序。
func recognitionFields() []per.PhotoField {
	return []per.PhotoField{per.IDName, per.IDType, per.IDNumber, per.IDExpiry, per.CardBank, per.CardNumber, per.CardHolder}
}

// recognitionKey 定位同一企业和照片字段的当前依据。
type recognitionKey struct {
	tenant, asset int64  // 企业与原照片
	field, basis  string // 资料项与字段摘要
}

// ScanRecognitionJobs 读取一页当前草稿办理稿并返回尚未完成或已可续做的服务端任务。
func ScanRecognitionJobs(ctx context.Context, db *ent.Client, at time.Time, engine string, afterID int64, dockets int) ([]per.PhotoRequest, int64, error) {
	if db == nil || at.IsZero() || engine == "" || dockets <= 0 || dockets > 100 {
		return nil, 0, roles.ErrInvalid
	}
	docs, err := scanDockets(ctx, db, afterID, dockets)
	if err != nil {
		return nil, 0, err
	}
	if len(docs) == 0 {
		return nil, 0, nil
	}
	next := pageCursor(docs, dockets)
	active, revIDs := activeDockets(ctx, db, docs)
	candidates := candidateJobs(docs, active, engine)
	jobs, err := filterPending(ctx, db, at, engine, candidates, revIDs)
	if err != nil {
		return nil, 0, err
	}
	return jobs, next, nil
}

// scanDockets 按主键翻页读取仍在办理中的入职稿，避免每轮从头扫。
func scanDockets(ctx context.Context, db *ent.Client, afterID int64, limit int) ([]*ent.HcmPerDocket, error) {
	query := db.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.StageIn("FILL", "SUPPLEMENT", "VERIFY", "RETURNED"),
		d.EffectiveOnNotNil(), d.IDGT(afterID)).Order(ent.Asc(d.FieldID)).Limit(limit)
	return query.All(ctx)
}

// pageCursor 满页继续向下扫描，尾页回到开头。
func pageCursor(docs []*ent.HcmPerDocket, limit int) int64 {
	if len(docs) < limit {
		return 0
	}
	return docs[len(docs)-1].ID
}

// activeDockets 批量核对草稿状态，非草稿修订不生成识别任务。
func activeDockets(ctx context.Context, db *ent.Client, docs []*ent.HcmPerDocket) (map[int64]bool, []int64) {
	active := map[int64]bool{}
	ids := make([]int64, 0, len(docs))
	for _, doc := range docs {
		ids = append(ids, doc.RevisionID)
	}
	rows, err := db.HcmRevision.Query().Where(r.IDIn(ids...)).All(ctx)
	if err != nil {
		return active, ids
	}
	byID := map[int64]*ent.HcmRevision{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, doc := range docs {
		rev := byID[doc.RevisionID]
		if rev != nil && rev.TenantID == doc.TenantID && rev.BookID == doc.BookID && rev.CaseID == doc.CaseID && rev.FormKey == "entry" && rev.ApprovalState == "DRAFT" {
			active[doc.ID] = true
		}
	}
	return active, ids
}

// candidateJobs 仅在内存中按当前照片版和字段摘要构造请求，不落库也不接收页面值。
func candidateJobs(docs []*ent.HcmPerDocket, active map[int64]bool, engine string) []per.PhotoRequest {
	out := []per.PhotoRequest{}
	for _, doc := range docs {
		if !active[doc.ID] {
			continue
		}
		day := doc.EffectiveOn.Format(time.DateOnly)
		for _, field := range recognitionFields() {
			j, err := CurrentPhoto(doc, field, day, engine)
			if err == nil && j.Valid() {
				out = append(out, j)
			}
		}
	}
	return out
}

// filterPending 批量排除已有结论、有效租约、等待人工或已人工核定的同版任务。
func filterPending(ctx context.Context, db *ent.Client, at time.Time, engine string, jobs []per.PhotoRequest, revIDs []int64) ([]per.PhotoRequest, error) {
	if len(jobs) == 0 {
		return jobs, nil
	}
	done, blocked, err := scanRecognitionStates(ctx, db, at, engine, jobs)
	if err != nil {
		return nil, err
	}
	reviewed, err := scanReviewed(ctx, db, jobs, revIDs)
	if err != nil {
		return nil, err
	}
	out := make([]per.PhotoRequest, 0, len(jobs))
	for _, j := range jobs {
		base := recognitionKey{tenant: j.Tenant, asset: j.Asset, field: string(j.Field), basis: j.Basis}
		ekey := recognitionEngineKey{base: base, engine: engine}
		// 同一资料版本已有完成读数、有效领取或当前人工核定后不再生成任务。
		if done[base] || blocked[ekey] || reviewed[j.Revision] != nil && reviewed[j.Revision][reviewKey{field: string(j.Field), gen: j.Generation}] {
			continue
		}
		out = append(out, j)
	}
	return out, nil
}

// recognitionEngineKey 区分同版不同引擎的任务状态。
type recognitionEngineKey struct {
	base   recognitionKey // 当前照片和字段依据
	engine string         // 服务端固定引擎版本
}

// reviewKey 当前字段代次的人工核定键。
type reviewKey struct {
	field string // 资料项
	gen   int32  // 字段核验代次
}

// scanRecognitionStates 批量读取当前任务状态，区分完成、人工和未过期领取。
func scanRecognitionStates(ctx context.Context, db *ent.Client, at time.Time, engine string, jobs []per.PhotoRequest) (map[recognitionKey]bool, map[recognitionEngineKey]bool, error) {
	assetIDs := map[int64]bool{}
	tenants := map[int64]bool{}
	for _, j := range jobs {
		assetIDs[j.Asset] = true
		tenants[j.Tenant] = true
	}
	assets := make([]int64, 0, len(assetIDs))
	ts := make([]int64, 0, len(tenants))
	for id := range assetIDs {
		assets = append(assets, id)
	}
	for id := range tenants {
		ts = append(ts, id)
	}
	rows, err := db.HcmPerRecognition.Query().Where(m.TenantIDIn(ts...), m.AssetIDIn(assets...)).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	done := map[recognitionKey]bool{}
	blocked := map[recognitionEngineKey]bool{}
	for _, row := range rows {
		base := recognitionKey{tenant: row.TenantID, asset: row.AssetID, field: row.FieldCode, basis: row.BasisDigest}
		if row.State == "DONE" {
			done[base] = true
			continue
		}
		// 仅同引擎的未过期领取、人工或失败记录阻止重复任务。
		if row.EngineVersion != engine {
			continue
		}
		key := recognitionEngineKey{base: base, engine: engine}
		if row.State == "PROCESSING" && row.LeaseUntil != nil && at.Before(*row.LeaseUntil) {
			blocked[key] = true
		} else if row.State == "PROCESSING" && row.LeaseUntil == nil {
			blocked[key] = true
		} else if row.State == "MANUAL" || row.State != "PROCESSING" {
			blocked[key] = true
		}
	}
	return done, blocked, nil
}

// scanReviewed 批量核对当前字段代次是否已有人工核定，已核定不再自动覆盖。
func scanReviewed(ctx context.Context, db *ent.Client, jobs []per.PhotoRequest, revIDs []int64) (map[int64]map[reviewKey]bool, error) {
	rows, err := db.HcmPerReview.Query().Where(v.RevisionIDIn(revIDs...), v.Kind("FIELD")).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]map[reviewKey]bool{}
	for _, row := range rows {
		rev := row.RevisionID
		if out[rev] == nil {
			out[rev] = map[reviewKey]bool{}
		}
		// 只记录当前任务涉及的字段代次，旧代结论不拦截新版本。
		for _, j := range jobs {
			if j.Revision == rev && j.Field == per.PhotoField(row.ObjectKey) && j.Generation == row.Generation {
				out[rev][reviewKey{field: row.ObjectKey, gen: row.Generation}] = true
			}
		}
	}
	return out, nil
}
