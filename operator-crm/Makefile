# ---- 仓库配置 ----
MODULE := oa.98ent.com/p9/operator-crm

CRM_RPC_PROTO := crm.proto
SETTLEMENT_RPC_PROTO := settlement.proto

VERSION ?= 1.0.0

# ---- 公共配置 ----
PROJECT := $(notdir $(MODULE))
GO ?= go
GOCTL ?= goctl
STYLE := go_zero

GOARCH ?= amd64
LDFLAGS := -s -w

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
DOCKER_REPO ?= $(DOCKER_DEV_REPO)
DOCKER_IMAGE_PREFIX := $(if $(strip $(DOCKER_REPO)),$(strip $(DOCKER_REPO))/)

# Docker 镜像名称
CRM_IMAGE := $(PROJECT)-rpc
SETTLEMENT_IMAGE := operator-settlement-rpc

CRM_RPC_PROTO_PATH := service/crm/rpc/proto
SETTLEMENT_RPC_PROTO_PATH := service/settlement/rpc/proto
ENT_DIR := ent

.PHONY: rpc-crm
rpc-crm: # 生成 CRM RPC 代码
	cd $(CRM_RPC_PROTO_PATH) && $(GOCTL) rpc protoc $(CRM_RPC_PROTO) --go_out=../../../.. --go-grpc_out=../../../.. --zrpc_out=.. --go_opt=module=$(MODULE) --go-grpc_opt=module=$(MODULE) --module=$(MODULE) -I . --multiple --style=$(STYLE)

.PHONY: rpc-settlement
rpc-settlement: # 生成 Settlement RPC 代码
	cd $(SETTLEMENT_RPC_PROTO_PATH) && $(GOCTL) rpc protoc $(SETTLEMENT_RPC_PROTO) --go_out=../../../.. --go-grpc_out=../../../.. --zrpc_out=.. --go_opt=module=$(MODULE) --go-grpc_opt=module=$(MODULE) --module=$(MODULE) -I . --multiple --style=$(STYLE)

.PHONY: rpc
rpc: rpc-crm rpc-settlement # 生成两个 RPC

.PHONY: ent-new
ent-new: # 新建 Ent Schema, 需要指定 name 参数
ifndef name
	$(error name is required, example: make ent-new name=Member)
endif
	$(GO) run entgo.io/ent/cmd/ent new $(name)

.PHONY: ent
ent: # 生成 Ent 代码, 至少有一个业务 Schema 后再执行
	$(GO) generate ./$(ENT_DIR)

# Build the Linux RPC program | 编译 Linux RPC 程序
.PHONY: build-linux
build-linux: export CGO_ENABLED := 0
build-linux: export GOOS := linux
build-linux: export GOARCH := $(GOARCH)
build-linux: # 编译两个独立的 Linux RPC 程序
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o crm_rpc ./service/crm/rpc
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o settlement_rpc ./service/settlement/rpc

# Build the Docker image | 构建 Docker 镜像
.PHONY: docker
docker: build-linux # 构建两个独立的 RPC 镜像
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-crm-rpc -t $(DOCKER_IMAGE_PREFIX)$(CRM_IMAGE):$(VERSION) .
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-settlement-rpc -t $(DOCKER_IMAGE_PREFIX)$(SETTLEMENT_IMAGE):$(VERSION) .
	@echo "Docker dev build successfully"

.PHONY: publish-docker
publish-docker: # 发布两个 RPC 镜像
ifeq ($(strip $(DOCKER_REPO)),)
	$(error DOCKER_REPO is required to publish images)
endif
	docker push $(DOCKER_IMAGE_PREFIX)$(CRM_IMAGE):$(VERSION)
	docker push $(DOCKER_IMAGE_PREFIX)$(SETTLEMENT_IMAGE):$(VERSION)
	@echo "Docker dev publish successfully"

# Docker login | 登录公网 Docker Registry ------------------------------------------------------------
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
		@echo "Docker test login successfully"; \
	fi

.PHONY: docker-test
docker-test: build-linux # 构建 RPC 镜像
ifndef DOCKER_TEST_REGISTRY_HOST
	$(error DOCKER_TEST_REGISTRY_HOST is required, example: make docker-test DOCKER_TEST_REGISTRY_HOST=1.2.3.4:5000)
endif
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-crm-rpc -t $(DOCKER_TEST_REPO)/$(CRM_IMAGE):${VERSION} .
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-settlement-rpc -t $(DOCKER_TEST_REPO)/$(SETTLEMENT_IMAGE):$(VERSION) .
	@echo "Docker test build successfully"

.PHONY: publish-docker-test
publish-docker-test: docker-test-login # 登录公网 Registry 后推送 RPC 镜像
	docker push $(DOCKER_TEST_REPO)/$(CRM_IMAGE):$(VERSION)
	docker push $(DOCKER_TEST_REPO)/$(SETTLEMENT_IMAGE):$(VERSION)
	@echo "Docker test publish successfully"
