GO ?= go
GOCTL ?= goctl
STYLE := go_zero
VERSION ?= 1.0.0
DOCKER_REPO ?= 192.168.10.220:5000/p9
DOCKER_PLATFORM := linux/amd64

.PHONY: gen-rpc gen build build-win build-linux test docker publish-docker

gen-rpc:
	$(GOCTL) rpc protoc ./rpc/log_center.proto --style=$(STYLE) --go_out=./rpc/types --go-grpc_out=./rpc/types --zrpc_out=./rpc

gen: gen-rpc

build:
	$(GO) build ./...

build-win: export CGO_ENABLED := 0
build-win: export GOOS := windows
build-win: export GOARCH := amd64
build-win:
	$(GO) build -trimpath -o log_center_rpc.exe ./rpc

build-linux: export CGO_ENABLED := 0
build-linux: export GOOS := linux
build-linux: export GOARCH := amd64
build-linux:
	$(GO) build -trimpath -o log_center_rpc ./rpc

test:
	$(GO) test ./...

docker: build-linux
	docker build --platform $(DOCKER_PLATFORM) --build-arg BINARY=log_center_rpc -t $(DOCKER_REPO)/log-center-rpc:$(VERSION) .

publish-docker:
	docker push $(DOCKER_REPO)/log-center-rpc:$(VERSION)
