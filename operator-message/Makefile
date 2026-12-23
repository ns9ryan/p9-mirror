MODULE := oa.98ent.com/p9/operator-message
BUILD_NAME := operator_message
GO ?= go
GOCTL ?= goctl
STYLE := go_zero
GOARCH ?= amd64
LDFLAGS := -s -w
RPC_PROTO_PATH := rpc/proto
RPC_PROTO := operator_message.proto
API_FILE := api/desc/main.api
API_DIR := api
ENT_DIR := rpc/ent

# 镜像沿用项目1.0.0标签，仓库地址可通过命令行覆盖。
VERSION ?= 1.0.0
PROJECT := $(notdir $(MODULE))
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

.PHONY: api rpc ent build-linux docker publish-docker

api: # 根据 API 定义生成 HTTP 框架，不启动服务。
	$(GOCTL) api go --api $(API_FILE) --dir $(API_DIR) --style=$(STYLE)

rpc: # 根据 Proto 生成 RPC 框架，不启动服务。
	cd $(RPC_PROTO_PATH) && $(GOCTL) rpc protoc $(RPC_PROTO) --go_out=../.. --go-grpc_out=../.. --zrpc_out=.. --go_opt=module=$(MODULE) --go-grpc_opt=module=$(MODULE) --module=$(MODULE) -I . --multiple --style=$(STYLE)

ent: # 根据通知Schema生成数据库代码，不连接或迁移数据库。
	$(GO) generate ./$(ENT_DIR)

# Build | 编译 可执行文件 ------------------------------------------------------------
.PHONY: build-linux
build-linux: export CGO_ENABLED := 0
build-linux: export GOOS := linux
build-linux: export GOARCH := $(GOARCH)
build-linux: # 沿用现有服务的 Linux 编译参数。
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_NAME)_rpc ./rpc
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_NAME)_api ./api

# Docker | 构建 Docker 镜像 ------------------------------------------------------------
.PHONY: docker
docker: build-linux # 先编译API、RPC，再构建两个镜像；不启动或推送服务。
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-api -t $(DOCKER_DEV_REPO)/$(PROJECT)-api:$(VERSION) .
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-rpc -t $(DOCKER_DEV_REPO)/$(PROJECT)-rpc:$(VERSION) .
	@echo "Build dev docker successfully"

.PHONY: publish-docker
publish-docker: # 上传已有镜像，不启动或更新服务器容器。
	docker push $(DOCKER_DEV_REPO)/$(PROJECT)-api:$(VERSION)
	docker push $(DOCKER_DEV_REPO)/$(PROJECT)-rpc:$(VERSION)
	@echo "Publish dev docker successfully"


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
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-api -t $(DOCKER_TEST_REPO)/$(PROJECT)-api:${VERSION} .
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-rpc -t $(DOCKER_TEST_REPO)/$(PROJECT)-rpc:$(VERSION) .
	@echo "Docker test build successfully"

.PHONY: publish-docker-test
publish-docker-test: docker-test-login # 登录公网 Registry 后推送 RPC 镜像
	docker push $(DOCKER_TEST_REPO)/$(PROJECT)-api:$(VERSION)
	docker push $(DOCKER_TEST_REPO)/$(PROJECT)-rpc:$(VERSION)
	@echo "Docker test publish successfully"
