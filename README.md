# 机场助航灯光回路绝缘测试与夜航放行服务

单进程 Go HTTP JSON 服务，管理机场助航灯光回路从**主数据建档**到**夜航放行签发**的
完整业务闭环：回路拓扑、恒流调光器、隔离许可（双人确认）、天气等级、判定规则版本、
测试仪器与校准证书、测试窗口（互斥校核）、测试任务（快照冻结）、分级施压读数、
异常工单、复测轮次、送电复核与夜航放行。

持久化使用 `database/sql` + 纯 Go 嵌入式 SQLite 驱动（`modernc.org/sqlite`），
数据库落盘于 `DB_PATH` 指定的可复用文件（WAL 模式，禁止 `:memory:`），进程重启后
业务数据与后台作业状态完整恢复。

## 目录结构

```
cmd/server/             服务入口（读取 PORT、DB_PATH）
internal/
  config/               环境变量配置加载与校验
  clock/                可注入时钟（生产真实时钟 / 测试假时钟）
  ids/                  时间有序业务主键生成
  apperr/               统一应用错误与错误码
  log/                  结构化日志（slog JSON）
  domain/               领域模型、枚举、状态机、快照结构、查询 DTO、输入校验
  rules/                绝缘判定规则引擎（阈值/天气修正/级次递进/结论汇总/版本差异）
  repository/           Repository 接口与事务边界定义
  repository/sqlite/    SQLite 实现：迁移、事务、各聚合仓储、审计、幂等、作业、查询
  audit/                结构化审计记录器（与业务写入同事务）
  service/              服务编排层：各聚合服务、查询服务、作业服务、幂等封装
  jobs/                 后台作业调度器（周期调度、唤醒、优雅停止、重启恢复）
  httpapi/              HTTP 层：轻量路由器、中间件、统一错误、资源处理器、静态托管
  httpapi/web/          前端页面（HTML/CSS/JS，由同一服务 embed 托管）
docs/                   中文领域说明、状态转换表、数据模型、接口契约
```

## 快速开始

```bash
# 需要 Go toolchain go1.26.5（go.mod language version go 1.21，GOTOOLCHAIN=local）
export GOTOOLCHAIN=local

go build ./...
go test ./...
PORT=8080 DB_PATH=./data/app.db go run ./cmd/server
```

启动后：

- `GET /healthz` 健康检查；
- `http://localhost:8080/` 前端页面（窗口编排、分级测试闭环、异常复测、复核放行、夜航风险查询）。

环境变量：

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `PORT` | 8080 | HTTP 监听端口 |
| `DB_PATH` | （必填） | SQLite 数据库文件路径，禁止 `:memory:` |
| `JOB_INTERVAL_SECONDS` | 15 | 后台作业调度间隔 |
| `SHUTDOWN_TIMEOUT_SECONDS` | 10 | 优雅关闭超时 |
| `LOG_LEVEL` | info | 日志级别 debug/info/warn/error |

## 业务链示例（curl）

```bash
B=http://localhost:8080
H='Content-Type: application/json'
A='X-Actor: demo'

# 1. 主数据建档
RG=$(curl -s -X POST $B/api/regions -H "$H" -H "$A" -d '{"code":"RG-E","name":"东跑道区"}' | jq -r .id)
CC=$(curl -s -X POST $B/api/ccrs -H "$H" -d "{\"region_id\":\"$RG\",\"code\":\"CCR-01\",\"name\":\"一号调光器\"}" | jq -r .id)
CK=$(curl -s -X POST $B/api/circuits -H "$H" -d "{\"region_id\":\"$RG\",\"ccr_id\":\"$CC\",\"code\":\"CKT-E1\",\"name\":\"东跑道进近回路\",\"risk_level\":\"high\"}" | jq -r .id)
SG=$(curl -s -X POST $B/api/circuits/$CK/segments -H "$H" -d '{"seq":1,"name":"入口段","length_m":800,"required":true}' | jq -r .id)

# 2. 规则起草与启用
RL=$(curl -s -X POST $B/api/rules -H "$H" -d '{"code":"RULE-2026-01","created_by":"admin","content":{"levels":[{"voltage":500,"min_mohm":50},{"voltage":1000,"min_mohm":100}],"weather_multiplier":{"1":1,"2":1,"3":1.2,"4":1.5,"5":2}}}' | jq -r .id)
curl -s -X POST $B/api/rules/$RL/activate -H "$H" -d '{"expected_version":1}'

# 3. 天气填报、仪器与证书
curl -s -X POST $B/api/regions/$RG/weather -H "$H" -d '{"level":1,"reporter":"meteo"}'
IN=$(curl -s -X POST $B/api/instruments -H "$H" -d '{"code":"INS-01","name":"绝缘电阻仪"}' | jq -r .id)
curl -s -X POST $B/api/instruments/$IN/certs -H "$H" -d '{"cert_no":"CERT-01","issued_at":"2026-01-01T00:00:00Z","expires_at":"2027-01-01T00:00:00Z"}'

# 4. 隔离双人确认
ISO=$(curl -s -X POST $B/api/isolations -H "$H" -d "{\"circuit_id\":\"$CK\",\"operator_id\":\"op-zhang\"}" | jq -r .id)
curl -s -X POST $B/api/isolations/$ISO/confirm-isolate -H "$H" -d '{"confirmer_id":"op-li","expected_version":1}'

# 5. 窗口申报与批准（互斥校核在批准时执行）
NOW=$(date -u +%Y-%m-%dT%H:%M:%SZ)
WN=$(curl -s -X POST $B/api/windows -H "$H" -H 'Idempotency-Key: win-001' -d "{\"circuit_id\":\"$CK\",\"planned_start\":\"$NOW\",\"planned_end\":\"2027-12-31T23:00:00Z\",\"applicant\":\"planner\"}" | jq -r .id)
curl -s -X POST $B/api/windows/$WN/submit -H "$H" -d '{"expected_version":1}'
curl -s -X POST $B/api/windows/$WN/approve -H "$H" -d '{"expected_version":2}'

# 6. 任务创建与启用（冻结拓扑/天气/规则快照）
TK=$(curl -s -X POST $B/api/tasks -H "$H" -H 'Idempotency-Key: task-001' -d "{\"circuit_id\":\"$CK\",\"window_id\":\"$WN\",\"isolation_id\":\"$ISO\",\"instrument_id\":\"$IN\"}" | jq -r .id)
curl -s -X POST $B/api/tasks/$TK/start -H "$H" -d '{"expected_version":1}'

# 7. 分级施压采集与封存判定（500V → 1000V，不得跳级）
RD=$(curl -s -X POST $B/api/tasks/$TK/readings -H "$H" -d "{\"segment_id\":\"$SG\",\"voltage_level\":500,\"resistance_mohm\":320,\"recorded_by\":\"recorder\"}" | jq -r .id)
curl -s -X POST $B/api/readings/$RD/seal -H "$H" -d '{"expected_version":1}'
RD=$(curl -s -X POST $B/api/tasks/$TK/readings -H "$H" -d "{\"segment_id\":\"$SG\",\"voltage_level\":1000,\"resistance_mohm\":260,\"recorded_by\":\"recorder\"}" | jq -r .id)
curl -s -X POST $B/api/readings/$RD/seal -H "$H" -d '{"expected_version":1}'
curl -s -X POST $B/api/tasks/$TK/finish -H "$H" -d '{"expected_version":2}'

# 8. 隔离恢复 → 送电复核（提交人≠复核人）→ 夜航放行（签发人≠复核人）
curl -s -X POST $B/api/isolations/$ISO/restore -H "$H" -d '{"expected_version":3}'
PR=$(curl -s -X POST $B/api/power-reviews -H "$H" -d "{\"circuit_id\":\"$CK\",\"task_id\":\"$TK\",\"isolation_id\":\"$ISO\",\"submitter\":\"sub-wang\",\"check_items\":[\"绝缘复测合格\"]}" | jq -r .id)
curl -s -X POST $B/api/power-reviews/$PR/approve -H "$H" -d '{"reviewer":"rev-zhao","expected_version":1}'
curl -s -X POST $B/api/releases -H "$H" -H 'Idempotency-Key: rel-001' -d "{\"circuit_id\":\"$CK\",\"task_id\":\"$TK\",\"power_review_id\":\"$PR\",\"issued_by\":\"duty-liu\",\"expires_at\":\"2027-01-01T08:00:00Z\"}"
```

读数封存不合格时自动生成异常工单；异常未关闭期间回路不可恢复隔离、不可创建复测；
工单关闭（`POST /api/anomalies/{id}/close`，`create_retest:true`）与更高轮次复测创建
在同一事务完成。更多接口见 [docs/接口契约.md](docs/接口契约.md)。

## 关键设计

- **快照冻结**：任务启用时在同一事务内校验窗口（互斥复核）、隔离、仪器资格，
  并冻结拓扑、天气、规则三项快照，任务内判定与实时数据解耦；
- **事务完整性**：隔离与任务启用、读数封存与异常生成、维护关闭与复测创建、
  送电复核与放行签发均在真实数据库事务内完成，任一步失败整体回滚并写入结构化审计；
- **幂等**：写接口支持 `Idempotency-Key`（请求头或请求体），幂等记录与业务写入同事务，
  重放返回同一结果，同键不同体返回 409；
- **乐观锁**：更新携带 `expected_version`，`UPDATE ... WHERE version = ?` 冲突返回 409；
- **受约束停用**：不提供物理删除，停用/作废/取消均有前置条件，历史可审计；
- **后台作业**：逾期窗口扫描、放行到期处理、失败作业重试均持久化于作业表，
  进程重启自动恢复（running→pending），周期作业完成后自登记下一轮；
- **稳定分页**：未放行任务按（风险等级， id）键集游标分页，翻页不重复不遗漏。

## Docker 构建（linux/amd64、linux/arm64 双架构）

```bash
# 普通镜像（Dockerfile 与 benzhi.Dockerfile 逐字一致）
./build_docker.sh airfield:amd64 linux/amd64
./build_docker.sh airfield:arm64 linux/arm64

# 评测镜像
./build_benzhi_docker.sh hwj-gowork-103:benzhi-amd64 linux/amd64
./build_benzhi_docker.sh hwj-gowork-103:benzhi-arm64 linux/arm64
```

容器内离线验收（`--network none`）：`go test ./...`、`go vet ./...`、`go build ./...`。

## 文档

- [docs/领域说明.md](docs/领域说明.md)：业务背景、领域对象、关键业务规则
- [docs/状态转换表.md](docs/状态转换表.md)：全部对象的状态机与前置条件
- [docs/数据模型.md](docs/数据模型.md)：表结构与通用约定
- [docs/接口契约.md](docs/接口契约.md)：REST 接口、错误码、幂等与分页约定
