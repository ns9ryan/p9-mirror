FROM gcr.io/distroless/static-debian13:nonroot

ARG AUTHOR="p9.work@gmail.com"
LABEL org.opencontainers.image.authors=${AUTHOR}

WORKDIR /app

# nonroot 镜像文件系统只读，仅 /tmp 可写
ENV TZ=Asia/Shanghai \
    HOME=/tmp \
    TMPDIR=/tmp

COPY ./operator_admin_api ./operator_admin_api
COPY ./etc/operator_admin_api.yaml ./etc/operator_admin_api.yaml

ENTRYPOINT ["./operator_admin_api"]
CMD ["-f", "etc/operator_admin_api.yaml"]
