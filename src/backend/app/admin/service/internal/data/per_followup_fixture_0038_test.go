// 仅在 localdb 的随机模式装入完整 0011，交接和席位共用原始的跨组保护。
package data

import (
	"database/sql"
	_ "embed"
	"net/url"
	"os"
	"strings"
	"testing"

	entsql "entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// 原样加载清单、资料、期间与交接约束。
//
//go:embed migrations/per_docket_references.sql
var followupDocketDDL string

// 资料约束为报到提供历史保护。
//
//go:embed migrations/per_material_references.sql
var followupMaterialDDL string

// 期间约束为工作提供原始归属。
//
//go:embed migrations/per_period_references.sql
var followupPeriodDDL string

// 0007 逐日交接、前件及回执的提交时校验。
//
//go:embed migrations/per_action_references.sql
var followupActionDDL string

// followupDatabase 借用既有专库夹具，固定连接只指向当次隔离模式。
func followupDatabase(t *testing.T) *ent.Client {
	t.Helper()
	c, db := guardedSeats(t)
	seedFollowup(t, db, followupParents)
	seedFollowup(t, db, followupWork)
	seedFollowup(t, db, followupArrival)
	return c
}

// followupFixtureConn 只接受刚创建的随机模式，沿用经 OpenTest 验证的测试连接。
func followupFixtureConn(t *testing.T, c *ent.Client) *sql.DB {
	t.Helper()
	name, err := c.HcmTenantGuard.Query().Modify(func(s *entsql.Selector) { s.SelectExpr(entsql.Expr("current_schema()")) }).String(t.Context())
	if err != nil || !strings.HasPrefix(name, "plat_") {
		t.Fatal("测试模式不符", err)
	}
	return openFollowupSchema(t, name)
}

// openFollowupSchema 测试连接必须指向已核验的临时库。
func openFollowupSchema(t *testing.T, name string) *sql.DB {
	t.Helper()
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	if err != nil || u.Path != "/plat_test" {
		t.Fatal("仅支持专库")
	}
	// 所有连接固定使用同一随机模式，随夹具销毁。
	query := u.Query()
	query.Set("search_path", name+",public")
	u.RawQuery = query.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeFollowupDB(t, db) })
	return db
}

// closeFollowupDB 先关闭试装连接，再由原夹具回收独立模式。
func closeFollowupDB(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Error(err)
	}
}

// seedFollowup 只执行编译期确定的本地试装脚本。
func seedFollowup(t *testing.T, db *sql.DB, script string) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), script); err != nil {
		t.Fatal(err)
	}
}

// followupParents 原账、原单、真实修订与核实人绑定在同一企业。
const followupParents = `INSERT INTO sys_org_units(id,tenant_id,name,code) VALUES(11,1,'合成门店','A');
 INSERT INTO hcm_book(id,tenant_id,code,name,time_zone) VALUES(1,1,'A','甲','Asia/Shanghai');
 INSERT INTO sys_users(id,tenant_id,username) VALUES(1,1,'synthetic');
 INSERT INTO sys_memberships(id,tenant_id,user_id) VALUES(1,1,1);
 INSERT INTO hcm_account_epoch(user_id) VALUES(1);
 INSERT INTO hcm_person_binding(id,user_id,person_key,evidence_ref,bound_at) VALUES(1,1,'actor','proof','2026-01-01');
 INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key) VALUES(1,1,1,'PER','item','A');
 INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload)
 VALUES(1,1,1,1,1,1,1,'entry','v1','{}');
 INSERT INTO hcm_command(id,tenant_id,book_id,actor_key,action_code,object_key,request_key,request_digest,trace_id,outcome,result_ref)
 VALUES(1,1,1,'actor','PER_EDIT','item','cmd',repeat('a',64),'trace','COMPLETED','ref');`

// followupWork 用独立的真实主岗和雇佣供有工作场景回查。
const followupWork = `INSERT INTO hcm_per_person(id,tenant_id,origin_book_id,revision_id,person_key,person_no,display_name,state,proof_ref)
 VALUES(11,1,1,1,'person','0007','合成甲','ACTIVE','proof');
 INSERT INTO hcm_per_employment(id,tenant_id,origin_book_id,revision_id,employment_no,person_id,employer_key,
 relation_kind,relation_proof,last_event_id,valid_from,valid_until,episode_key)
 VALUES(31,1,1,1,'job-31',11,'A','LABOR','proof',1,'2028-02-01','2028-03-01','episode');
 INSERT INTO hcm_per_segment(id,tenant_id,origin_book_id,revision_id,segment_no,employment_id,kind,org_id,
 worksite_key,site_zone,position_key,share_key,fte,quota_key,occupancy_key,pay_group,payor_key,currency,proof_ref,valid_from,valid_until)
 VALUES(41,1,1,1,'segment',31,'PRIMARY',11,'store','Asia/Shanghai','post','share','1','quota','unit','group','A','CNY','proof','2028-02-01','2028-03-01');`

// followupArrival 不依赖工作即可登记交接。
const followupArrival = `INSERT INTO hcm_per_arrival (id,tenant_id,book_id,case_id,revision_id,episode_key,fact_no,
 member_id,binding_id,actor_key,command_id,kind,actual_day,proof_ref,basis_digest)
 VALUES(51,1,1,1,1,'episode',1,1,1,'actor',1,'REPORT','2028-02-24','proof',repeat('b',64));`

// TestPER0038Fixture 先核实际试装，缺失归属或约束不能算作业务验证。
func TestPER0038Fixture(t *testing.T) {
	c := followupDatabase(t)
	checked, err := migrations.InspectPER(t.Context(), followupFixtureConn(t, c))
	if err != nil || checked.Stage != "0011" {
		t.Fatal("交接应装完整保护", checked.Stage, err)
	}
	// 仍须由原来的工作归属约束拦住缺项。
	if err := c.HcmPerFollowup.Create().SetTenantID(1).SetBookID(1).SetCaseID(1).SetRevisionID(1).SetEpisodeKey("episode").
		SetCompanyKey("A").SetSubjectKey("person").SetKind("PAY").SetRouting("WORK").SetEdition(1).SetOriginLineKey("line").
		SetItemKey("item").SetOwnerMember(1).SetProofRef("proof").SetStatus("PENDING").Exec(t.Context()); err == nil || !strings.Contains(err.Error(), "ck_followup_route") {
		t.Fatal("未装工作交接约束", err)
	}
}
