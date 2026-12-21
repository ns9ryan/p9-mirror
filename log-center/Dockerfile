FROM alpine:3.22

ARG BINARY
ENV TZ=Asia/Shanghai
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app
COPY ${BINARY} /app/log-center

ENTRYPOINT ["/app/log-center"]
CMD ["-f", "/app/etc/log_center.yaml"]
