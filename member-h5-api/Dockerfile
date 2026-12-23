FROM gcr.io/distroless/static-debian13:nonroot

ARG AUTHOR="p9.work@gmail.com"
LABEL org.opencontainers.image.authors=${AUTHOR}

WORKDIR /app

# nonroot 镜像文件系统只读，仅 /tmp 可写
ENV TZ=Asia/Shanghai \
    HOME=/tmp \
    TMPDIR=/tmp

COPY ./member_h5_api ./member_h5_api
COPY ./etc/member_h5_api.yaml ./etc/member_h5_api.yaml

EXPOSE 18014

ENTRYPOINT ["./member_h5_api"]
CMD ["-f", "etc/member_h5_api.yaml"]
