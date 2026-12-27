// 首位员工的姓名、手机、证件和工资卡共用正式现值和按工作授权的资料用途。
package directory

import (
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// openingProfile 不把启用日当成真实入职日，原册工作保留独立业务来源。
func (x *openingSession) openingProfile(r perstore.OnboardRows, emp int64) error {
	v := x.row.Values
	day, err := time.Parse(time.DateOnly, v["入职日期"])
	if err != nil {
		return err
	}
	if err = x.Tx.HcmPerEmployment.UpdateOneID(emp).SetHiredOn(day).SetEpisodeKey(x.unit.Lines[0].Origin).Exec(x.ctx); err != nil {
		return err
	}
	u := data.ProfileUse{Book: r.Book, Company: r.Company, Work: emp}
	a := data.ProfileAdoption{Keys: x.vault.Keys, Tenant: r.Tenant, Person: r.PersonID, Revision: &r.Revision, Command: x.command.ID, At: x.Now, Uses: []data.ProfileUse{u}}
	// 现值四类分别建立，不将原件下载权限传播到单项。
	if err = x.openingField(a, "NAME", []byte(v["姓名"])); err != nil {
		return err
	}
	if err = x.openingField(a, "PHONE", []byte(v["手机号"])); err != nil {
		return err
	}
	if err = x.openingField(a, "ID", []byte(v["证件号码"])); err != nil {
		return err
	}
	return x.openingCard(a)
}

// openingCard 使用既有开户行和卡号格式，持卡人来自同一份姓名。
func (x *openingSession) openingCard(a data.ProfileAdoption) error {
	v := x.row.Values
	c, err := per.NewPayCard(v["姓名"], v["开户银行"], v["银行卡号"])
	if err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]string{"name": c.Bank, "number": c.Number})
	if err != nil {
		return err
	}
	return x.openingField(a, "CARD", raw)
}

// openingField 密文、现值与本工作用途在本次核对事务内完成。
func (x *openingSession) openingField(a data.ProfileAdoption, item string, plain []byte) error {
	defer clear(plain)
	u := data.SecretUse{Tenant: a.Tenant, Book: x.lookup.Book, Command: a.Command, Case: x.rev.CaseID, Person: a.Person, Company: x.post.EmployerKey, Subject: x.frozen.Subject, Scope: fmt.Sprintf("opening:%d:%s", x.rev.ID, item)}
	w := data.SecretWrite{Use: u, Item: item, Plain: plain}
	if item == "ID" {
		w.Kind = openingDocument(x.row.Values["证件类型"])
	}
	ref, err := x.vault.Write(x.ctx, x.Tx, w)
	if err != nil {
		return err
	}
	a.Secret, a.Field = ref.ID, item
	_, err = data.AdoptProfile(x.ctx, x.Tx, a)

	return err
}
