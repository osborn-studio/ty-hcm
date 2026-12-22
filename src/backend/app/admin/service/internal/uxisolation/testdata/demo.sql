-- 仅用于 418422 全新隔离库。账号密码由本机初始化工具独立生成。
DO $$ BEGIN
 IF current_database() NOT IN ('plat_test','plat_dev') OR
    (current_database()='plat_dev' AND (inet_server_port()<>55489 OR current_user<>'uxlab')) OR
    (current_database()='plat_test' AND current_schema()='public') OR
    EXISTS(SELECT FROM sys_tenants) OR EXISTS(SELECT FROM sys_users) OR EXISTS(SELECT FROM hcm_book)
 THEN RAISE EXCEPTION '拒绝在已有环境或错误目标装载演示数据'; END IF;
END $$;
INSERT INTO sys_tenants(name,code,admin_user_id,status,type,audit_status) VALUES
 ('天沐餐饮集团','tianmu',1,'ON','PAID','APPROVED');
INSERT INTO sys_users(tenant_id,username,realname,status) VALUES
 (1,'demo_admin','李雯','NORMAL'),(1,'demo_pine','林晓','NORMAL'),(1,'demo_audit','顾宁','NORMAL'),
 (1,'demo_zhang','张三','NORMAL'),(1,'demo_wang','王欣','NORMAL');
INSERT INTO sys_memberships(tenant_id,user_id,is_primary,status)
 SELECT 1,id,true,'ACTIVE' FROM sys_users ORDER BY id;
INSERT INTO hcm_account_epoch(user_id) SELECT id FROM sys_users;
INSERT INTO hcm_person_binding(user_id,person_key,bound_at,evidence_ref)
 SELECT id,'demo-'||id,'2026-11-07 00:00+08','人工演示身份' FROM sys_users ORDER BY id;
INSERT INTO sys_roles(tenant_id,status,name,code,type,is_protected) VALUES
 (1,'ON','系统管理员','platform:admin','TENANT',true),(1,'ON','管理层','hcm:management','TENANT',true),
 (1,'ON','HR 专员','hcm:hr','TENANT',true),(1,'ON','普通员工','hcm:employee','TENANT',true),
 (1,'ON','门店店长','store_lead','TENANT',false);
INSERT INTO hcm_role_profile(role_id,tenant_id,name_key,kind,state)
 SELECT id,1,lower(replace(name,' ','')),CASE WHEN is_protected THEN 'PRESET' ELSE 'CUSTOM' END,'ENABLED' FROM sys_roles;
INSERT INTO sys_org_units(tenant_id,name,code,status,type,parent_id,path,leader_id) VALUES
 (1,'天沐餐饮集团','tianmu','ON','COMPANY',NULL,NULL,NULL),
 (1,'云松品牌','B-A','ON','COMPANY',1,'/2/',NULL),(1,'云溪品牌','B-B','ON','COMPANY',1,'/3/',NULL),
 (1,'滨江店','BJ01','ON','DIVISION',2,'/2/4/',NULL),(1,'西湖店','XH01','ON','DIVISION',3,'/3/5/',5),
 (1,'前厅部','BJ-QT','ON','DEPARTMENT',4,'/2/4/6/',NULL),(1,'前厅部','XH-QT','ON','DEPARTMENT',5,'/3/5/7/',NULL),
 (1,'研发3部','RD03','ON','DEPARTMENT',1,'/8/',NULL);
INSERT INTO sys_positions(tenant_id,name,code,org_unit_id,status,type,headcount,is_key_position,sort_order) VALUES
 (1,'人事主管','HR01',1,'ON','REGULAR',1,false,1),(1,'值班经理','M02',4,'ON','REGULAR',2,false,2);
INSERT INTO hcm_org_version(tenant_id,org_id,parent_id,leader_id,kind,brand,name,code,status,valid_from,effective_at,approval_id,actor_id,evidence,applied_at)
 SELECT 1,id,parent_id,leader_id,CASE id WHEN 1 THEN 'GROUP' WHEN 2 THEN 'BRAND' WHEN 3 THEN 'BRAND'
 WHEN 4 THEN 'STORE' WHEN 5 THEN 'STORE' ELSE 'DEPARTMENT' END,
 CASE WHEN id IN (2,4,6) THEN 'pine' WHEN id IN (3,5,7) THEN 'creek' ELSE '' END,name,code,status,
 CASE WHEN id=8 THEN DATE '2026-12-20' ELSE DATE '2026-11-07' END,
 CASE WHEN id=8 THEN TIMESTAMPTZ '2026-12-20 00:00+08' ELSE TIMESTAMPTZ '2026-11-07 00:00+08' END,
 'demo-current-'||id,1,'模拟企业组织核准件',now() FROM sys_org_units ORDER BY id;
INSERT INTO hcm_org_version(tenant_id,org_id,parent_id,kind,name,code,status,valid_from,valid_until,effective_at,approval_id,actor_id,evidence,applied_at)
 VALUES(1,8,1,'DEPARTMENT','研发2部','RD03','ON','2026-11-07','2026-12-20','2026-11-07 00:00+08','demo-prior',1,'模拟企业历史核准件',now());
INSERT INTO hcm_tenant_guard(tenant_id) VALUES(1);
INSERT INTO hcm_book(tenant_id,code,name,status,time_zone) VALUES
 (1,'GROUP-TOTAL','集团总账套','ENABLED','Asia/Shanghai'),
 (1,'pine','云松品牌账套','ENABLED','Asia/Shanghai'),(1,'creek','云溪品牌账套','ENABLED','Asia/Shanghai');
INSERT INTO hcm_book_org(tenant_id,book_id,org_id,purpose,business,include_children,valid_from,evidence)
 SELECT 1,id,id,CASE WHEN id=1 THEN 'SUMMARY' ELSE 'PRIMARY' END,'HR',true,'2026-11-07 00:00+08','模拟企业账套核准件' FROM hcm_book;
INSERT INTO hcm_provision(tenant_id,root_org_id,initial_book_id,admin_user_id,state,kind,time_zone,customer_key,request_key,operator,evidence,digest)
 VALUES(1,1,1,1,'ACTIVE','GROUP','Asia/Shanghai','tianmu','demo-open','reviewer','模拟开通核准件',repeat('a',64));
INSERT INTO sys_permissions(status,name,code) VALUES
 ('ON','平台管理','hcm:platform:manage'),('ON','组织审计','hcm:scope:organization:audit'),
 ('ON','组织管理 · 查看','directory:org:read'),('ON','组织管理 · 维护','directory:org:write'),
 ('ON','岗位管理 · 查看','directory:position:read'),('ON','岗位管理 · 维护','directory:position:write'),
 ('ON','用户管理 · 查看','directory:user:read'),('ON','用户管理 · 维护','directory:user:write'),
 ('ON','角色管理 · 查看','directory:role:read'),('ON','角色管理 · 维护','directory:role:write');
INSERT INTO sys_menus(status,type,path,name) VALUES('ON','CATALOG','/hcm','Hcm'),
 ('ON','CATALOG','/hcm/scopes/3d3ab5c1895d22c0561f7e53e87481ae','HcmScope3d3ab5c1895d22c0561f7e53e87481ae');
INSERT INTO sys_permission_menus(permission_id,menu_id) VALUES(1,1),(2,2);
INSERT INTO sys_role_permissions(tenant_id,status,role_id,permission_id,effect,priority) VALUES(1,'ON',1,1,'ALLOW',0);
INSERT INTO sys_membership_roles(tenant_id,membership_id,role_id,start_at,end_at,assigned_at,assigned_by,is_primary,status)
 SELECT 1,id,1,'2026-11-07 00:00+08','2027-02-28 23:59:59+08','2026-11-07 00:00+08',1,true,'ACTIVE' FROM sys_memberships WHERE id IN(1,2);
INSERT INTO hcm_grant(tenant_id,book_id,valid_from,valid_until,role_id,rule_key,permission_id,menu_id,menu_enabled,effect,resource_code,action_code,field_policy,state_set,ceiling,reason)
 SELECT 1,id,'2026-11-07 00:00+08','2027-02-28 23:59:59+08',1,'hcm:platform:manage',1,1,true,'ALLOW','hcm.platform','manage','{}','["ENABLED"]',jsonb_build_array(id::text),'模拟管理授权' FROM hcm_book ORDER BY id;
INSERT INTO hcm_assignment(tenant_id,book_id,valid_from,valid_until,membership_id,binding_id,role_id,assigned_by,reason)
 SELECT 1,g.book_id,g.valid_from,g.valid_until,m.id,b.id,1,1,'模拟管理授权'
 FROM hcm_grant g CROSS JOIN sys_memberships m JOIN hcm_person_binding b ON b.user_id=m.user_id WHERE m.id=1 OR (m.id=2 AND g.book_id=2);
INSERT INTO hcm_member_scope(tenant_id,book_id,valid_from,valid_until,assignment_id,grant_id,role_id,scope_kind,scope_key,include_children,source_version,reason,date_from,date_to)
 SELECT 1,a.book_id,a.valid_from,a.valid_until,a.id,g.id,1,'BOOK',a.book_id::text,false,'adminseed:role:1:v1','模拟管理授权','2026-11-07','2027-02-28'
 FROM hcm_assignment a JOIN hcm_grant g ON g.book_id=a.book_id;
INSERT INTO hcm_direct_grant(tenant_id,book_id,user_id,membership_id,binding_id,assigned_by,valid_from,valid_until,item_id,object_id,source_version,scope_kind,scope_key,date_from,date_to,
 permission_id,menu_id,menu_enabled,effect,resource_code,action_code,field_policy,state_set,ceiling,reason)
 VALUES(1,1,3,3,3,1,'2026-11-07 00:00+08','2027-02-28 23:59:59+08','org.audit','group-root','integration-0004','GROUP','1','2026-11-07','2027-02-28',
 2,2,true,'ALLOW','organization','audit','{}','["STATELESS"]','[{"key":"1","kind":"GROUP","group":"","source":"integration-0004"}]','模拟组织只读审计');
