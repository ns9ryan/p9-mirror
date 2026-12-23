# ---- 仓库独立配置，新建仓库时需要修改 ----

MODULE := oa.98ent.com/p9/platform-game
RPC_PROTO := platform_game.proto
BUILD_NAME := platform_game

# 镜像版本
VERSION ?= 1.0.0

# ---- 下面的配置通常不需要修改 ----

PROJECT := $(notdir $(MODULE))

GO ?= go
GOCTL ?= goctl
GOFMT ?= gofmt "-s"
GOFILES := $(shell find . -name "*.go")

STYLE := go_zero

# 构建
GOARCH ?= amd64
LDFLAGS := -s -w

# Docker
DOCKER_PLATFORM ?= linux/$(GOARCH)

# The repository of docker | Docker 仓库地址
# Docker 开发仓库地址
DOCKER_DEV_REGISTRY_HOST ?= 192.168.10.220:5000# Docker 开发仓库地址
DOCKER_DEV_REPO ?= $(DOCKER_DEV_REGISTRY_HOST)/p9# Docker 开发仓库地址
# Docker 公网仓库地址
DOCKER_TEST_REGISTRY_HOST ?= # Docker 公网仓库地址
DOCKER_TEST_REPO ?= $(DOCKER_TEST_REGISTRY_HOST)/p9# Docker 公网仓库地址
DOCKER_TEST_USERNAME ?= # Docker 公网仓库用户名
DOCKER_TEST_PASSWORD ?= # Docker 公网仓库密码

# API
API_FILE := api/desc/main.api
API_DIR := api

# RPC
RPC_PROTO_PATH := rpc/proto
# Ent 目录
ENT_DIR := rpc/ent

# Ent 表列表
ENT_TABLES := Game GameCategory GameProvider GameChannel GameCurrency GameSyncCheckpoint Currency

.PHONY: fmt api rpc ent-new ent gen swagger docker publish-docker docker-test-login docker-test publish-docker-test build-linux build-mac build-win help

fmt: # 格式化代码
	$(GOFMT) -w $(GOFILES)

api: # 生成 API 代码
	$(GOCTL) api go --api $(API_FILE) --dir $(API_DIR) --style=$(STYLE)

rpc: # 生成 RPC 代码
	cd $(RPC_PROTO_PATH) && $(GOCTL) rpc protoc $(RPC_PROTO) --go_out=../.. --go-grpc_out=../.. --zrpc_out=.. --go_opt=module=$(MODULE) --go-grpc_opt=module=$(MODULE) --module=$(MODULE) -I . --multiple --name-from-filename --style=$(STYLE)

rpc-vendor: # 从 vendor.proto 生成 RPC 代码
	cd $(RPC_PROTO_PATH) && $(GOCTL) rpc protoc vendor.proto --go_out=../.. --go-grpc_out=../.. --zrpc_out=.. --go_opt=module=$(MODULE) --go-grpc_opt=module=$(MODULE) --module=$(MODULE) -I . --multiple --name-from-filename --style=$(STYLE)

.PHONY: ent-new
ent-new: # 创建新的 Ent Schema，需要指定 name 参数
	cd rpc && GOWORK=off $(GO) run -mod=mod entgo.io/ent/cmd/ent new $(ENT_TABLES)

.PHONY: ent
ent: # 生成 Ent 代码
	GOWORK=off $(GO) generate ./$(ENT_DIR)

swagger: # 生成 API Swagger 文档
	mkdir -p api/swagger
	$(GOCTL) api swagger --filename=$(BUILD_NAME) --dir=./api/swagger --api=$(API_FILE)
	@echo "Generate Swagger files successfully"

.PHONY: gen
gen: api rpc ent swagger # 生成所有代码

# 编译可执行文件 ----------------------------------------------------------------
.PHONY: build-linux
build-linux: export CGO_ENABLED := 0
build-linux: export GOOS := linux
build-linux: export GOARCH := $(GOARCH)
build-linux: # 编译 Linux 可执行文件
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_NAME)_rpc rpc/$(BUILD_NAME).go
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_NAME)_api api/$(BUILD_NAME).go

.PHONY: build-mac
build-mac: export CGO_ENABLED := 0
build-mac: export GOOS := darwin
build-mac: export GOARCH := $(GOARCH)
build-mac: # 编译 MacOS 可执行文件
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_NAME)_rpc rpc/$(BUILD_NAME).go
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_NAME)_api api/$(BUILD_NAME).go

.PHONY: build-win
build-win: export CGO_ENABLED := 0
build-win: export GOOS := windows
build-win: export GOARCH := $(GOARCH)
build-win: # 编译 Windows 可执行文件
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_NAME)_rpc.exe rpc/$(BUILD_NAME).go
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_NAME)_api.exe api/$(BUILD_NAME).go

# Docker 镜像构建 ----------------------------------------------------------------
.PHONY: docker
docker: build-linux # 构建 Docker 镜像
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-api -t $(DOCKER_DEV_REPO)/$(PROJECT)-api:$(VERSION) .
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-rpc -t $(DOCKER_DEV_REPO)/$(PROJECT)-rpc:$(VERSION) .
	@echo "Docker dev build successfully"

.PHONY: publish-docker
publish-docker: # 发布 Docker 镜像
	docker push $(DOCKER_DEV_REPO)/$(PROJECT)-api:$(VERSION)
	docker push $(DOCKER_DEV_REPO)/$(PROJECT)-rpc:$(VERSION)
	@echo "Docker dev publish successfully"

# Docker 登录 | 登录公网 Docker Registry --------------------------------------------------
.PHONY: docker-test-login
docker-test-login: # 登录公网 Docker Registry
ifndef DOCKER_TEST_REGISTRY_HOST
	$(error DOCKER_TEST_REGISTRY_HOST is required, example: make docker-test-login DOCKER_TEST_REGISTRY_HOST=1.2.3.4:5000 DOCKER_TEST_USERNAME=admin)
endif
	@if [ -z "$(DOCKER_TEST_USERNAME)" ]; then \
		docker login $(DOCKER_TEST_REGISTRY_HOST); \
	elif [ -n "$$DOCKER_TEST_PASSWORD" ]; then \
		echo "$$DOCKER_TEST_PASSWORD" | docker login $(DOCKER_TEST_REGISTRY_HOST) -u $(DOCKER_TEST_USERNAME) --password-stdin; \
	else \
		docker login $(DOCKER_TEST_REGISTRY_HOST) -u $(DOCKER_TEST_USERNAME); \
	fi
	@echo "Docker test login successfully"

.PHONY: docker-test
docker-test: build-linux # 构建测试环境 Docker 镜像
ifndef DOCKER_TEST_REGISTRY_HOST
	$(error DOCKER_TEST_REGISTRY_HOST is required, example: make docker-test DOCKER_TEST_REGISTRY_HOST=1.2.3.4:5000)
endif
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-api -t $(DOCKER_TEST_REPO)/$(PROJECT)-api:$(VERSION) .
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-rpc -t $(DOCKER_TEST_REPO)/$(PROJECT)-rpc:$(VERSION) .
	@echo "Docker test build successfully"

.PHONY: publish-docker-test
publish-docker-test: docker-test-login # 登录公网 Registry 后推送 Docker 镜像
	docker push $(DOCKER_TEST_REPO)/$(PROJECT)-api:$(VERSION)
	docker push $(DOCKER_TEST_REPO)/$(PROJECT)-rpc:$(VERSION)
	@echo "Docker test publish successfully"

.PHONY: help
help: # 显示帮助
	@grep -E '^[a-zA-Z0-9 -]+:.*#'  Makefile | sort | while read -r l; do printf "\033[1;32m$$(echo $$l | cut -f 1 -d':')\033[00m:$$(echo $$l | cut -f 2- -d'#')\n"; done
