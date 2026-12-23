FROM alpine:3.22

ARG BINARY=log_center_rpc
ENV TZ=Asia/Shanghai
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app
COPY --chmod=0555 ${BINARY} /app/log-center

ENTRYPOINT ["/app/log-center"]
CMD ["-f", "/app/etc/log_center.yaml"]
