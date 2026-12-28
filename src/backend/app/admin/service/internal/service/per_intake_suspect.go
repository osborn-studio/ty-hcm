// 同一企业拆表上传也须核实同名同安排，匹配结果只用于提醒，不用于认人。
package service

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// intakeMark 企业内按和单表相同的六项生成受控引用，原文不入登记、不回传。
func intakeMark(j directory.IntakeJob, r perfile.Row) (string, error) {
	raw, err := json.Marshal(arrangement(r))
	if err != nil {
		return "", err
	}
	defer clear(raw)
	return j.Repo.Store.Keys.EntryIntent(j.Intake.Upload.Tenant, append([]byte("PER/INTAKE/ARRANGEMENT/"), raw...))
}

// intakePrior 一批只按登记核实引用查询一次，不因同一张表有多行重复读库。
func intakePrior(ctx context.Context, tx *ent.Tx, j directory.IntakeJob, marks map[int]string) (map[string]string, error) {
	refs := make([]string, 0, 2*len(marks))
	for _, k := range marks {
		refs = append(refs, "intake:new:"+k, "intake:issued:"+k)
	}
	prior, err := tx.HcmPerRegistration.Query().Where(reg.TenantID(j.Intake.Upload.Tenant), reg.CaseIDNotNil(), reg.VerifiedRefIn(refs...)).Select(reg.FieldVerifiedRef, reg.FieldRegKey).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range prior {
		out[*r.VerifiedRef] = r.RegKey
	}
	return out, nil
}

// intakeSuspects 命中其他登记才需核实，原登记的回查由受理账本优先处理。
func (x HireIndex) intakeSuspects(ctx context.Context, tx *ent.Tx, j directory.IntakeJob, rows []perfile.Row) error {
	marks := map[int]string{}
	for _, r := range rows {
		k, err := intakeMark(j, r)
		if err != nil {
			return err
		}
		marks[r.Line] = k
	}
	prior, err := intakePrior(ctx, tx, j, marks)
	if err != nil {
		return err
	}
	// 同一个键可以有多份已核新人的登记。已发原号仍只回查自己的账本。
	for line, k := range marks {
		m := x.Matches[line]
		a, b := prior["intake:issued:"+k], prior["intake:new:"+k]
		m.Suspect = a != "" && a != m.Registration || b != "" && b != m.Registration
		x.Matches[line] = m
	}
	return nil
}

// intakeProof 发单事务中再次核对原安排，防止另一批在预检后已开户。
func (x *intakeIssuer) intakeProof(ctx context.Context) error {
	k, err := intakeMark(x.job, x.row)
	if err != nil {
		return err
	}
	if x.k.Match.Verified > 0 {
		x.proof = "intake:new:" + k
		return nil
	}
	// 未逐人确认时，重新核对其他预发号是否已经受理。
	prior, err := intakePrior(ctx, x.tx, x.job, map[int]string{x.row.Line: k})
	if err != nil {
		return err
	}
	if len(prior) > 0 {
		return roles.ErrConflict
	}
	x.proof = "intake:issued:" + k
	return nil
}
