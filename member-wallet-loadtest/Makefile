GO ?= go

# RPC 配置
ADDR ?= 192.168.10.220:39005       # RPC 服务地址
OPERATOR_CODE ?= OP_034A80         # 测试厅编码
TIMEOUT ?= 5s                      # 单次 RPC 请求超时时间

# 钱包配置
CURRENCY_CODE ?= USDT              # 钱包结算币种
WALLETS ?= 128                     # 测试钱包数量
WALLET_CONCURRENCY ?= 20           # 钱包准备并发数
MEMBER_ID_START ?=                 # 会员 ID 起始值, 留空时自动分配
PARTITIONS ?= 32                   # Kafka 分区数量

# 资金操作配置
MEMBER_GLOBAL_ID ?=                # 指定操作的会员全局 ID
AMOUNT ?=                          # 单笔资金操作金额
CONCURRENCY ?= 20                  # 并发请求数

# 持续负载测试配置
TPS ?= 1000                        # 目标请求速率(每秒请求数)
DURATION ?= 60s                    # 持续负载测试时间

.PHONY: help ping prepare deposit concurrent multi-wallet load fmt test build

# 显示命令帮助
help:
	@echo Available commands:
	@echo   make ping
	@echo   make prepare
	@echo   make deposit
	@echo   make concurrent
	@echo   make multi-wallet
	@echo   make load
	@echo   make fmt
	@echo   make test
	@echo   make build

# RPC 连通性测试
ping:
	$(GO) run . ping -addr "$(ADDR)" -operator-code "$(OPERATOR_CODE)" -timeout "$(TIMEOUT)"

# 准备测试钱包
prepare:
	$(GO) run . prepare -addr "$(ADDR)" -operator-code "$(OPERATOR_CODE)" -timeout "$(TIMEOUT)" -currency-code "$(CURRENCY_CODE)" -wallets "$(WALLETS)" -wallet-concurrency "$(WALLET_CONCURRENCY)" $(if $(strip $(MEMBER_ID_START)),-member-id-start "$(MEMBER_ID_START)") -partitions "$(PARTITIONS)"

# 单笔存款测试
deposit:
	$(GO) run . deposit -addr "$(ADDR)" -operator-code "$(OPERATOR_CODE)" -timeout "$(TIMEOUT)" -currency-code "$(CURRENCY_CODE)" -member-global-id "$(MEMBER_GLOBAL_ID)" -amount "$(AMOUNT)"

# 同钱包并发存款测试
concurrent:
	$(GO) run . concurrent -addr "$(ADDR)" -operator-code "$(OPERATOR_CODE)" -timeout "$(TIMEOUT)" -currency-code "$(CURRENCY_CODE)" -member-global-id "$(MEMBER_GLOBAL_ID)" -amount "$(AMOUNT)" -concurrency "$(CONCURRENCY)"

# 多钱包并发存款测试
multi-wallet:
	$(GO) run . multi-wallet -addr "$(ADDR)" -operator-code "$(OPERATOR_CODE)" -timeout "$(TIMEOUT)" -currency-code "$(CURRENCY_CODE)" -wallets "$(WALLETS)" -wallet-concurrency "$(WALLET_CONCURRENCY)" $(if $(strip $(MEMBER_ID_START)),-member-id-start "$(MEMBER_ID_START)") -partitions "$(PARTITIONS)" -amount "$(AMOUNT)" -concurrency "$(CONCURRENCY)"

# 持续负载测试
load:
	$(GO) run . load -addr "$(ADDR)" -operator-code "$(OPERATOR_CODE)" -timeout "$(TIMEOUT)" -currency-code "$(CURRENCY_CODE)" -wallets "$(WALLETS)" -wallet-concurrency "$(WALLET_CONCURRENCY)" $(if $(strip $(MEMBER_ID_START)),-member-id-start "$(MEMBER_ID_START)") -partitions "$(PARTITIONS)" $(if $(strip $(AMOUNT)),-amount "$(AMOUNT)") -tps "$(TPS)" -duration "$(DURATION)" -concurrency "$(CONCURRENCY)"

# 格式化代码
fmt:
	$(GO) fmt ./...

# 执行测试
test:
	$(GO) test ./...

# 编译检查
build:
	$(GO) build ./...