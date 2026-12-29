FROM golang:1.26-alpine AS build
RUN --mount=type=bind,target=/src \
    --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=secret,id=proxy_ca,required=false \
    if [ -f /run/secrets/proxy_ca ]; then export SSL_CERT_FILE=/run/secrets/proxy_ca; fi && \
    cd /src && CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --chmod=0555 --from=build /out/ /
COPY --chmod=0555 locales/ /locales/
ENV BROKA_LANG_DIR=/locales
USER 65532:65532
EXPOSE 3000 3001 3002
ENTRYPOINT ["/broka"]
CMD ["serve"]
