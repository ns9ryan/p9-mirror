FROM alpine:3.22 AS build
RUN apk add --no-cache build-base openssl-dev cjson-dev curl
WORKDIR /build
RUN curl -fsSL https://mosquitto.org/files/source/mosquitto-2.0.22.tar.gz -o mosquitto.tar.gz \
    && echo '2f752589ef7db40260b633fbdb536e9a04b446a315138d64a7ff3c14e2de6b68  mosquitto.tar.gz' | sha256sum -c - \
    && tar xzf mosquitto.tar.gz --strip-components=1 mosquitto-2.0.22/include mosquitto-2.0.22/deps
COPY member_ticket.c .
RUN cc -O2 -Wall -fPIC -shared -Iinclude -Ideps member_ticket.c -o member_ticket.so -lcrypto -lcjson

FROM eclipse-mosquitto:2.0.22
RUN apk add --no-cache cjson libcrypto3
COPY --from=build /build/member_ticket.so /usr/lib/member_ticket.so
