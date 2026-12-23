FROM gcr.io/distroless/static-debian13:nonroot

# 镜像作者
ARG AUTHOR="p9.work@gmail.com"

LABEL org.opencontainers.image.authors=${AUTHOR}

WORKDIR /app

# nonroot 镜像文件系统只读，仅 /tmp 可写
# 设置容器时区并安装运行依赖
ENV TZ=Asia/Shanghai  \
   HOME=/tmp \
   TMPDIR=/tmp

#RUN apk add --no-cache tzdata ca-certificates

# 复制API可执行文件
COPY ./agent_admin_api ./
COPY ./etc/agent_admin_api.yaml ./etc/

ENTRYPOINT ["./agent_admin_api"]
CMD ["-f", "etc/agent_admin_api.yaml"]