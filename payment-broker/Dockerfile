FROM golang:1.27-alpine AS build
WORKDIR /src
COPY payment-broker/go.mod ./go.mod
COPY payment-broker/*.go ./
RUN CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -ldflags="-s -w" -o /out/openlink-payment-broker .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && \
    addgroup -S -g 65532 openlink && \
    adduser -S -D -H -u 65532 -G openlink openlink && \
    mkdir -p /var/lib/openlink-payment-broker /run/secrets && \
    chown -R 65532:65532 /var/lib/openlink-payment-broker && \
    chmod 0700 /var/lib/openlink-payment-broker
COPY --from=build /out/openlink-payment-broker /usr/local/bin/openlink-payment-broker
USER 65532:65532
VOLUME ["/var/lib/openlink-payment-broker"]
ENV PAYMENT_BROKER_CREDENTIAL_KEY_FILE=/run/secrets/provider-config.key
EXPOSE 8443
ENTRYPOINT ["/usr/local/bin/openlink-payment-broker"]
