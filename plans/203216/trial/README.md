# 试用站虚构资料

对着刚装好的空试用站，用正式命令和正式接口建出两家门店、十名在职员工、各种角色、六张入职单，以及调薪、调店、离职各一张。正式站一律拒绝。

## 要带哪些文件

把本文件夹里除 `test_data.py` 以外的文件放进部署目录，文件夹名叫 `trial-seed`。服务器上要有 python3、openssl 和 docker，不用装别的包。

## 先备好什么

| 内容 | 默认位置 | 谁准备 |
| --- | --- | --- |
| 开通企业用的申请 | `trial/request.json` | `trial.sh company` |
| 开通企业时输出的结果 | `trial/company.json` | `trial.sh company` |
| 首位管理员的口令，权限 600 | `secret/admin` | `trial.sh config` |
| `app.env` 里打开 `PLAT_ORG_APPROVAL_FILE` 这一行 | `app.env` | `trial.sh config` |

**申请里的起点 `from` 要写成开通当天零时或更早（按中国时间）。** 写成「一小时前」时，当天录不了规则，`prepare` 会停下并说明。

文件放在别处时，用 `data.sh` 开头列出的环境变量指定。

## 两条命令

在部署目录里用 root 执行。都不等人输入。和 `trial.sh` 一起用时，次序是：

`trial.sh company` → `trial.sh material` → **`data.sh prepare`** → `trial.sh purge` → `trial.sh up` → **`data.sh seed`**

`trial.sh material` 放的权限目录只够程序启动，没有写各角色能看什么。`prepare` 会换成写全的一份，密钥沿用已有的，所以这一步不能省。

**第一条，开通企业以后、第一次启动以前**（手册第 6 步）：

```sh
./trial-seed/data.sh prepare
```

看到「业务资料和密钥已放好」就是成功。然后照手册启动后端和网页。

**第二条，启动以后**（手册第 8 步）：

```sh
./trial-seed/data.sh seed
```

看到「虚构资料已全部放好」就是成功。

| 退出码 | 意思 | 怎么办 |
| --- | --- | --- |
| 0 | 做完了 | 不用再做 |
| 75 | 到时间了，先停在安全的位置 | 再执行一次同一条命令 |
| 其他 | 没有办成，屏幕上写着停在第几步 | 看 `trial/seed/last-error.txt`，处理后再执行同一条命令 |

`seed` 一次最多办 240 秒，到时间自己停。要改就在命令前加 `HRM_TRIAL_LIMIT=秒数`。

**中途断了**（连接断开、被强行结束、机器重启）：再执行同一条命令，会从停下的地方接着办，不会重复建。全部做完以后再执行，不会改动任何内容。

## 账号和口令

都在 `trial/seed/accounts.txt`，只有 root 能看，每行是账号、姓名、身份、口令。口令是现场随机生成的，屏幕和日志里都没有。不要在云控制台里直接显示这个文件，输出会留在控制台。

| 身份 | 账号 | 登录后看什么 |
| --- | --- | --- |
| 系统管理员 | 首位管理员、`trial_admin_b` | 用户、角色、待核授权。看得到员工姓名，看不到证件、银行卡和工资 |
| HR 经办 | `trial_hr_c` | 两家门店的员工、六张入职单、调薪、调店和离职各一张，可以发起入职和核验。核验中的单子能看到安排，工资先遮住，点「查看」才显示 |
| HR 审批 | `trial_hr_d`、`trial_hr_e` | 三张待审批的单：入职、调薪、离职。没有花名册 |
| 店长 | `trial_lead_s1`、`trial_lead_s2` | 自己门店的员工。一店还有一张待到岗的单，二店还有一张调入的单要先确认 |
| 普通员工 | `trial_staff_1`、`trial_staff_2`、`trial_staff_5` | 只有「我的资料」 |
| 新入职 | `trial_new_a` 到 `trial_new_f` | 自己的入职单。`trial_new_a` 已经入职，看到「我的资料」 |

六张入职单停在六个不同的步骤：已入职、待到岗、审批中、待核验、待本人补交、待本人填写。

另外三张都送到了审批那一步：

| 单 | 谁 | 内容 | 谁来办 |
| --- | --- | --- | --- |
| 调薪 | 模拟员工一 | 每月 5100 元调到 5350 元，两周后生效 | HR 审批 |
| 调店 | 模拟员工二 | 从一店调到二店，三周后生效 | 先由二店店长确认，再由 HR 审批 |
| 离职 | 模拟员工八 | 最后工作日在四周后 | HR 审批 |

两位 HR 审批谁办都可以，一位办过另一位就不用再办。批准以后到了那天才生效，试用期间看不到结果是正常的。

所有姓名以「模拟」开头，证件号是 `TEST` 加序号，银行卡号是零加序号，手机号用不存在的号段，工资是编的。

## 清空重来

**会删掉试用站的全部数据，不能恢复。** 先核对名称，确认每一个都带 `trial`：

```sh
docker volume ls --filter label=hrm.project=<试用编排名>
```

再停容器，逐个写全名删掉三个数据卷，清掉这几处文件：

```sh
docker compose --env-file compose.env --profile ops down
docker volume rm <数据库卷> <附件卷> <清除记录卷>
rm -rf config keys receipts trial releases.log previous-release.env
install -d -o 10001 -g 10001 -m 700 config config/source keys receipts
sed -i 's|^HRM_PURGE_DIR=.*|HRM_PURGE_DIR=|' compose.env
```

然后从手册第 3 步「建库」重新做。镜像和 `secret/` 里的口令可以接着用。

**换成真实名单时不要在这个站点上改。** 正式站从空库重新建，口令和密钥全部重新生成，见[部署手册](../deploy/runbook.md)第 10 节。

## 改这里的代码以后

```sh
python3 -m unittest plans/203216/trial/test_data.py
```
