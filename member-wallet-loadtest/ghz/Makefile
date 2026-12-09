GO ?= go

# RPC 配置
ADDR ?= 192.168.10.220:39005
OPERATOR_CODE ?= OP_034A80
TIMEOUT ?= 5s
PROTO ?= ../operator-wallet/service/member_wallet/rpc/proto/member_wallet.proto

# 钱包配置
CURRENCY_CODE ?= USDT
WALLETS ?= 128
WALLET_CONCURRENCY ?= 20
PARTITIONS ?= 32

# 资金操作配置
AMOUNT ?= 1

# 持续负载测试配置
TPS ?= 1000
DURATION ?= 60s
CONCURRENCY ?= 20
CONNECTIONS ?= 1

.PHONY: help prepare load fmt test build

# 显示命令帮助
help:
	@echo Available commands:
	@echo   make -f ghz/Makefile prepare
	@echo   make -f ghz/Makefile load
	@echo   make -f ghz/Makefile fmt
	@echo   make -f ghz/Makefile test
	@echo   make -f ghz/Makefile build

# 准备测试钱包及请求数据
prepare:
	$(GO) run ./ghz \
		-addr "$(ADDR)" \
		-operator-code "$(OPERATOR_CODE)" \
		-timeout "$(TIMEOUT)" \
		-currency-code "$(CURRENCY_CODE)" \
		-wallets "$(WALLETS)" \
		-wallet-concurrency "$(WALLET_CONCURRENCY)" \
		-partitions "$(PARTITIONS)" \
		-amount "$(AMOUNT)" \
		-prepare-only

# 执行 ghz 持续负载测试
load:
	$(GO) run ./ghz \
		-addr "$(ADDR)" \
		-operator-code "$(OPERATOR_CODE)" \
		-timeout "$(TIMEOUT)" \
		-proto "$(PROTO)" \
		-currency-code "$(CURRENCY_CODE)" \
		-wallets "$(WALLETS)" \
		-wallet-concurrency "$(WALLET_CONCURRENCY)" \
		-partitions "$(PARTITIONS)" \
		-amount "$(AMOUNT)" \
		-tps "$(TPS)" \
		-duration "$(DURATION)" \
		-concurrency "$(CONCURRENCY)" \
		-connections "$(CONNECTIONS)"

# 格式化代码
fmt:
	$(GO) fmt ./ghz

# 执行测试
test:
	$(GO) test ./ghz

# 编译检查
build:
	$(GO) build -o ghz-loadtest.exe ./ghz
