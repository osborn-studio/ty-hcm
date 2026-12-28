// 仅提示当前照片对应的逐项比对结论，不对外读取识别原文。
package service

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
)

// cardHints 同一照片、字段和依据跨引擎只认一次完成结果。
func cardHints(s *directory.ProfileSession, row *ent.HcmPerReview) (map[string]string, error) {
	doc, err := s.Tx().HcmPerDocket.Query().Where(d.TenantID(row.TenantID), d.BookID(row.BookID), d.Kind("CARD"),
		d.RevisionID(row.RevisionID), d.BasisDigest(row.BasisDigest)).Only(s.Context())
	if err != nil {
		return nil, err
	}
	// 历史单若无可比对字段，仍按原照人工核对。
	current, basis := cardPhotoBases(doc)
	if len(basis) == 0 {
		return nil, nil
	}
	rows, err := s.Tx().HcmPerRecognition.Query().Where(m.TenantID(row.TenantID), m.BasisDigestIn(basis...),
		m.State("DONE"), m.VerdictNotNil(), m.ResultSecretIDNotNil()).All(s.Context())
	if err != nil {
		return nil, err
	}
	return cardHintCodes(rows, current), nil
}

// cardPhotoBases 按单据当前版计算三项依据，后续一次查询所有结论。
func cardPhotoBases(doc *ent.HcmPerDocket) (map[string]per.PhotoRequest, []string) {
	current := map[string]per.PhotoRequest{}
	var basis []string
	for _, field := range []per.PhotoField{per.CardBank, per.CardNumber, per.CardHolder} {
		job, err := data.CurrentPhoto(doc, field, "", "MANUAL")
		if err == nil {
			current[job.Basis] = job
			basis = append(basis, job.Basis)
		}
	}
	return current, basis
}

// cardHintCodes 缺失或不可用的结果留给人工，禁止透传未知值。
func cardHintCodes(rows []*ent.HcmPerRecognition, current map[string]per.PhotoRequest) map[string]string {
	codes := map[per.PhotoResult]string{per.Same: "MATCH", per.Different: "DIFFERENCE", per.Obscured: "BLURRED", per.Unprinted: "UNNAMED"}
	hints := map[string]string{}
	for _, row := range rows {
		job := current[row.BasisDigest]
		if job.Asset == row.AssetID && string(job.Field) == row.FieldCode {
			hints[row.FieldCode] = codes[per.PhotoResult(*row.Verdict)]
		}
	}
	// 对外始终只给三项，尚未完成时也能人工核对。
	for _, field := range []per.PhotoField{per.CardBank, per.CardNumber, per.CardHolder} {
		if hints[string(field)] == "" {
			hints[string(field)] = "UNAVAILABLE"
		}
	}
	return hints
}

// cardVerdictHint 后台或核对人任何一方指出疑义都需要说明，决定权留给核对人。
func cardVerdictHint(reported string, hints map[string]string) string {
	switch reported {
	case "DIFFERENCE", "UNNAMED", "BLURRED", "EXPIRED":
		return reported
	}
	// 未出结果时，人工查看不受后台等待影响。
	for _, field := range []per.PhotoField{per.CardBank, per.CardNumber, per.CardHolder} {
		if hint := hints[string(field)]; hint != "" && hint != "MATCH" && !manualRecognition(hint) {
			return hint
		}
	}
	if len(hints) == 0 {
		return reported
	}
	for _, hint := range hints {
		if hint != "MATCH" {
			return "UNAVAILABLE"
		}
	}
	return "MATCH"
}
