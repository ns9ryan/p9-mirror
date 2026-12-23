GOCTL ?= goctl
GO ?= go

STYLE := go_zero
MODULE := oa.98ent.com/p9/platform-message

API_FILE := api/desc/main.api
API_DIR := api

RPC_PROTO ?= rpc/proto/ping.proto
RPC_PROTO_PATH := rpc/proto
RPC_DIR := rpc
ENT_DIR := rpc/ent

# 构建与镜像参数沿用现有服务的Linux部署方式。
BUILD_NAME := platform_message
GOARCH ?= amd64
LDFLAGS := -s -w
VERSION ?= 1.0.0
PROJECT := platform-message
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

.PHONY: api rpc ent gen build-linux docker publish-docker

api:
	$(GOCTL) api go --api $(API_FILE) --dir $(API_DIR) --style=$(STYLE)

rpc:
	$(GOCTL) rpc protoc $(RPC_PROTO) --go_out=. --go-grpc_out=. --zrpc_out=$(RPC_DIR) --go_opt=module=$(MODULE) --go-grpc_opt=module=$(MODULE) --module=$(MODULE) -I $(RPC_PROTO_PATH) --multiple --style=$(STYLE)

ent: # 生成通知表的 Ent 代码，不执行数据库迁移
	$(GO) generate ./$(ENT_DIR)

gen: api rpc ent

build-linux: export CGO_ENABLED := 0
build-linux: export GOOS := linux
build-linux: export GOARCH := $(GOARCH)
build-linux: # 编译原API、RPC入口，不启动服务或执行迁移。
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_NAME)_rpc ./rpc
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_NAME)_api ./api

docker: build-linux # 先编译API、RPC，再构建两个镜像；不启动或推送服务。
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-api -t $(DOCKER_DEV_REPO)/$(PROJECT)-api:$(VERSION) .
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-rpc -t $(DOCKER_DEV_REPO)/$(PROJECT)-rpc:$(VERSION) .
	@echo "Docker dev build successfully"

publish-docker: # 上传已有镜像，不启动或更新服务器容器。
	docker push $(DOCKER_DEV_REPO)/$(PROJECT)-api:$(VERSION)
	docker push $(DOCKER_DEV_REPO)/$(PROJECT)-rpc:$(VERSION)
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
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-api -t $(DOCKER_TEST_REPO)/$(PROJECT)-api:${VERSION} .
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-rpc -t $(DOCKER_TEST_REPO)/$(PROJECT)-rpc:$(VERSION) .
	@echo "Docker test build successfully"

.PHONY: publish-docker-test
publish-docker-test: docker-test-login # 登录公网 Registry 后推送 RPC 镜像
	docker push $(DOCKER_TEST_REPO)/$(PROJECT)-api:$(VERSION)
	docker push $(DOCKER_TEST_REPO)/$(PROJECT)-rpc:$(VERSION)
	@echo "Docker test publish successfully"
