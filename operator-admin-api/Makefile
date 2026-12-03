# ---- 仓库独立配置，新建仓库时需要修改 ----

MODULE := oa.98ent.com/p9/operator-admin-api
BUILD_NAME := $(notdir $(MODULE))
PROJECT_NAME := operator_admin_api


GO ?= go
GOCTL ?= goctl

STYLE := go_zero

# 构建
GOARCH ?= amd64
LDFLAGS := -s -w

# Docker
DOCKER_PLATFORM ?= linux/$(GOARCH)
VERSION ?= 1.0.0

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
API_FILE := desc/main.api
API_DIR := .

.PHONY: api
api: # 生成 API 代码
	$(GOCTL) api go --api $(API_FILE) --dir $(API_DIR) --style=$(STYLE)

.PHONY: gen
gen: api # 生成 API 代码

# Build Linux | 编译 Linux 可执行文件 ------------------------------------------------------------
.PHONY: build-linux
build-linux: export CGO_ENABLED := 0
build-linux: export GOOS := linux
build-linux: export GOARCH := $(GOARCH)
build-linux: # 编译 Linux 可执行文件
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(PROJECT_NAME) .

# Docker | 构建 Docker 镜像 ------------------------------------------------------------
.PHONY: docker
docker: build-linux # 编译 Linux 可执行文件并构建 Docker 镜像
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile -t $(DOCKER_DEV_REPO)/$(BUILD_NAME):$(VERSION) .
	@echo "Docker dev build successfully"

.PHONY: publish-docker
publish-docker: # 发布 Docker 镜像
	docker push $(DOCKER_DEV_REPO)/$(BUILD_NAME):$(VERSION)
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
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile -t $(DOCKER_TEST_REPO)/$(BUILD_NAME):${VERSION} .
	@echo "Docker test build successfully"

.PHONY: publish-docker-test
publish-docker-test: docker-test-login # 登录公网 Registry 后推送 RPC 镜像
	docker push $(DOCKER_TEST_REPO)/$(BUILD_NAME):$(VERSION)
	@echo "Docker test publish successfully"
