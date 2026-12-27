// 在第 2 批的双账套、两侧真实组织映射和挂件上验证本线的受理回查。
package perstore

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0060Mirrors 两个镜像只产生一份共同决定，涉及接收店时保留两侧。
func TestPER0060Mirrors(t *testing.T) {
	f := sqlite60(t)
	approve60(t, f)
}

// TestPER0060MirrorPostgres 在隔离库按真实约束和人员锁受理整组。
func TestPER0060MirrorPostgres(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未配置本机隔离库")
	}
	approve60(t, postgres60(t, raw))
}

// approve60 在两种数据库上核对相同的决定和落库范围。
func approve60(t *testing.T, f *mirrorFixture14) {
	t.Helper()
	x := submission60(f)
	proof, err := decide60(f, x)
	if err != nil || len(proof) != 64 {
		t.Fatal("名单未整体核准", err)
	}
	f.checkCommitted(proof)
}

// TestPER0060MirrorReject 任一行原件、实际授权、命令和镜像缺失必须整组无痕。
func TestPER0060MirrorReject(t *testing.T) {
	for name, edit := range openingChanges60() {
		t.Run(name, func(t *testing.T) {
			f := sqlite60(t)
			x := submission60(f)
			edit(&x)
			if proof, err := decide60(f, x); err == nil || proof != "" {
				t.Fatal("错误批准")
			}
			f.checkRolledBack()
		})
	}
}

// openingChanges60 一次仅替换一个已核条件。
func openingChanges60() map[string]func(*OpeningSubmission) {
	return map[string]func(*OpeningSubmission){
		"漏行":    func(x *OpeningSubmission) { delete(x.Originals, 3) },
		"错件":    func(x *OpeningSubmission) { x.Originals[3].Row.Values["岗位"] = "其他" },
		"错版":    func(x *OpeningSubmission) { v := x.Checks[2]; v.Version++; x.Checks[2] = v },
		"错命令":   func(x *OpeningSubmission) { x.Checks[2] = x.Checks[1] },
		"漏接收店":  func(x *OpeningSubmission) { v := x.Originals[2]; v.Other = 0; x.Originals[2] = v },
		"经办少一店": func(x *OpeningSubmission) { x.Group.Review.Maker.Areas = x.Group.Review.Maker.Areas[:2] },
		"核对少一店": func(x *OpeningSubmission) { x.Group.Review.Checker.Areas = x.Group.Review.Checker.Areas[:2] },
		"借本人":   func(x *OpeningSubmission) { x.Group.Review.Checker.Root = "employee" },
		"换绑定":   func(x *OpeningSubmission) { x.Binding = 20 },
		"借核对人":  func(x *OpeningSubmission) { x.Group.Review.Checker.Root = "other" },
	}
}

// decide60 只在统一人员锁后校验已选名单，并保留完整回滚快照。
func decide60(f *mirrorFixture14, x OpeningSubmission) (string, error) {
	f.before = f.snapshot()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		f.t().Fatal(err)
	}
	a := roles.Actor{TenantID: 1, UserID: 2, MembershipID: 30, BookID: 1}
	if _, err = roles.LockPersonnel(f.ctx, tx, a, roles.AccountOperation{}); err != nil {
		f.t().Fatal(err)
	}
	// 只对真实提交后的双份镜像作成功断言。
	proof, err := x.Approve(f.ctx, tx, a)
	if err != nil {
		if e := tx.Rollback(); e != nil {
			f.t().Fatal(e)
		}
		return "", err
	}
	return proof, tx.Commit()
}

// submission60 把两份真实镜像与同一已收人组对应，第一账套同时对应接收店。
func submission60(f *mirrorFixture14) OpeningSubmission {
	x := originals60()
	k := x.Attempt.Ref
	k.Group = f.group
	x.Attempt.Ref, x.Receipt.Ref = k, k
	x.Group.Frozen.Group, x.Group.Current.Group = k.Group, k.Group
	x.Receipt.State, x.Receipt.Case, x.Receipt.Revision = "ACCEPTED", f.rows[0].Revision.Case, f.rows[0].Revision.Revision
	for i, m := range f.rows {
		x.Checks[m.Revision.Book] = OpeningCheckRef{Version: 3, Command: m.Checker.Command}
		item60(f, &x, i, x.Originals[i+2].Row)
	}
	return x
}

// originals60 在创建记录前按真实行序冻结所有原件。
func originals60() OpeningSubmission {
	x := OpeningSubmission{Binding: 40, Originals: map[int]OpeningOriginal{}, Checks: map[int64]OpeningCheckRef{}}
	x.Group = openingUnit()
	v := &x.Group.Review
	v.Person, v.Members, v.Candidates = "employee", []string{"employee"}, nil
	v.Maker, v.Checker = openingHR("maker", "enroll_submit"), openingHR("checker", "enroll_check")
	x.Group.Names = OpeningNames{Epoch: 1, Set: "本组"}
	// 名单与其他在办事项复用原件及镜像，不另建单号。
	x.Attempt.Items = map[int]int64{}
	originals := []perfile.ImportOriginal{mirrorRow60(&x, 0), mirrorRow60(&x, 1)}
	complete60(&x, originals)
	return x
}

// mirrorRow60 用原件的行和当前核实的公司原号重建受理依据。
func mirrorRow60(x *OpeningSubmission, i int) perfile.ImportOriginal {
	b := int64(i + 1)
	row := &x.Group.Rows[i]
	company := "co" + strconv.Itoa(i+1)
	id := perfile.ImportIdentity{Subject: "employee", Company: company, StaffNo: row.Number, Book: b}
	row.Area = per.ActionArea{Book: b, Company: company, Store: strconv.Itoa(4001 + i)}
	row.Origin, row.Person = id.Origin(1), id.Subject
	// 真实行号从表头后一行开始。
	raw := perfile.Row{Tab: string(perfile.OpeningLayout), Line: i + 2, Values: map[string]string{"公司": company, "原工号": row.Number, "门店": row.Area.Store, "岗位": "合成"}}
	src := OpeningOriginal{Row: raw, Store: 4000 + b}
	if i == 0 {
		src.Other = 4003
	}
	x.Originals[raw.Line] = src
	x.Group.Review.Maker.Areas[i], x.Group.Review.Checker.Areas[i] = row.Area, row.Area
	return perfile.ImportOriginal{Digest: raw.Sum(), Identity: id}
}

// item60 旧镜像样本的文件行映射到本次工作簿中的实际行，保留原命令和修订。
func item60(f *mirrorFixture14, x *OpeningSubmission, i int, raw perfile.Row) {
	m := f.rows[i]
	ref, line := m.Revision, m.Lines[0]
	v := x.Group.Rows[i]
	// 两个子命令必须对应本账套的真实修订。
	r := ImportRoute{Row: raw.Line, Book: ref.Book, Origin: v.Origin}
	x.Attempt.Items[r.Row] = line.Item
	x.Attempt.Unit.Lines = append(x.Attempt.Unit.Lines, r)
	mirror := ImportMirror{Attempt: "attempt", Command: m.Maker.Command, CommandBook: ref.Book, CommandCase: ref.Case, Revision: ref.Revision, RevisionBook: ref.Book, RevisionCase: ref.Case, Use: "REVIEW"}
	x.Receipt.Lines = append(x.Receipt.Lines, ImportLink{Ref: x.Attempt.Ref, Route: r, Item: line.Item, Mirror: mirror})
}

// complete60 同一尝试只绑定本账套修订，提交与核对各自有完整三店范围。
func complete60(x *OpeningSubmission, rows []perfile.ImportOriginal) {
	v := &x.Group.Review
	target := per.ActionArea{Book: 1, Company: "co1", Store: "4003"}
	v.Maker.Areas[2], v.Checker.Areas[2] = target, target
	key := strings.Repeat("e", 64)
	k := ImportRef{Tenant: 1, Book: 1, Batch: 1, Key: key, Digest: perfile.ImportDigest(key, rows), Attempt: "attempt"}
	// 原件、两侧镜像和控制凭据取同一登记组。
	u := &x.Attempt.Unit
	u.Tenant, u.Book, u.Key, u.Digest = 1, 1, key, k.Digest
	x.Attempt.Ref = k
	x.Group.Current = OpeningBasis{Group: k.Group, Attempt: k.Attempt, Digest: k.Digest, Facts: strings.Repeat("d", 64), Maker: v.Maker.Basis, Checker: v.Checker.Basis, Count: 2}
	x.Group.Frozen = x.Group.Current
}
