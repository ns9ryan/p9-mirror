# ---- 仓库配置 ----
MODULE := oa.98ent.com/p9/operator-game-callback

RPC_PROTO := game_callback.proto

VERSION ?= 1.0.0

# ---- 公共配置 ----
PROJECT := $(notdir $(MODULE))
GO ?= go
GOCTL ?= goctl
STYLE := go_zero

GOARCH ?= amd64
LDFLAGS := -s -w

DOCKER_PLATFORM ?= linux/$(GOARCH)
RPC_IMAGE := game-callback-rpc

RPC_PATH := service/game_callback/rpc
RPC_PROTO_PATH := $(RPC_PATH)/proto
ENT_DIR := ent

# Docker 开发仓库地址
DOCKER_DEV_REGISTRY_HOST ?= 192.168.10.220:5000		# Docker 开发仓库地址
DOCKER_DEV_REPO ?= $(DOCKER_DEV_REGISTRY_HOST)/p9	# Docker 开发仓库地址
# Docker 公网仓库地址
DOCKER_TEST_REGISTRY_HOST ?= 						# Docker 公网仓库地址
DOCKER_TEST_REPO ?= $(DOCKER_TEST_REGISTRY_HOST)/p9	# Docker 公网仓库地址
DOCKER_TEST_USERNAME ?= 							# Docker 公网仓库用户名
DOCKER_TEST_PASSWORD ?= 							# Docker 公网仓库密码

# RPC | 生成 RPC 代码 ------------------------------------------------------------

.PHONY: rpc
rpc: # 生成游戏回调 RPC 代码
	cd $(RPC_PROTO_PATH) && $(GOCTL) rpc protoc $(RPC_PROTO) --go_out=../../../.. --go-grpc_out=../../../.. --zrpc_out=.. --go_opt=module=$(MODULE) --go-grpc_opt=module=$(MODULE) --module=$(MODULE) -I . --multiple --style=$(STYLE)


# Ent | 数据模型代码生成 ------------------------------------------------------------

.PHONY: ent-new
ent-new: # 新建 Ent Schema, 需要指定 name 参数
ifndef name
	$(error name is required, example: make ent-new name=GameCallback)
endif
	$(GO) run entgo.io/ent/cmd/ent new $(name)

.PHONY: ent
ent: # 生成 Ent 代码, 至少有一个业务 Schema 后再执行
	$(GO) generate ./$(ENT_DIR)


# Build | 编译可执行文件 ------------------------------------------------------------

.PHONY: build-linux
build-linux: export CGO_ENABLED := 0
build-linux: export GOOS := linux
build-linux: export GOARCH := $(GOARCH)
build-linux: # 编译游戏回调 Linux RPC 程序
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o game_callback_rpc ./$(RPC_PATH)


# Docker | 构建 Docker 镜像 ------------------------------------------------------------

.PHONY: docker
docker: build-linux # 构建游戏回调 RPC 镜像
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile -t $(DOCKER_DEV_REPO)/$(RPC_IMAGE):$(VERSION) .
	@echo "Build dev docker successfully"

.PHONY: publish-docker
publish-docker: # 发布游戏回调 RPC 镜像
	docker push $(DOCKER_DEV_REPO)/$(RPC_IMAGE):$(VERSION)
	@echo "Publish dev docker successfully"


# Docker login | 登录公网 Docker Registry ------------------------------------------------------------

.PHONY: docker-test-login
docker-test-login: # 登录公网 Docker Registry
ifndef DOCKER_TEST_REGISTRY_HOST
	$(error DOCKER_TEST_REGISTRY_HOST is required)
endif
	@if [ -z "$(DOCKER_TEST_USERNAME)" ]; then \
		docker login $(DOCKER_TEST_REGISTRY_HOST); \
	elif [ -n "$$DOCKER_TEST_PASSWORD" ]; then \
		echo "$$DOCKER_TEST_PASSWORD" | docker login $(DOCKER_TEST_REGISTRY_HOST) -u $(DOCKER_TEST_USERNAME) --password-stdin; \
	else \
		docker login $(DOCKER_TEST_REGISTRY_HOST) -u $(DOCKER_TEST_USERNAME); \
	fi
	@echo "Docker test login successfully"


# Docker | 构建公网 Docker 镜像 ------------------------------------------------------------

.PHONY: docker-test
docker-test: build-linux # 构建公网 RPC 镜像
ifndef DOCKER_TEST_REGISTRY_HOST
	$(error DOCKER_TEST_REGISTRY_HOST is required)
endif
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile -t $(DOCKER_TEST_REPO)/$(RPC_IMAGE):$(VERSION) .
	@echo "Docker test build successfully"

.PHONY: publish-docker-test
publish-docker-test: docker-test-login # 发布公网 RPC 镜像
	docker push $(DOCKER_TEST_REPO)/$(RPC_IMAGE):$(VERSION)
	@echo "Docker test publish successfully"