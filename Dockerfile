FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/tamx ./cmd/tamx \
 && mkdir /out/data /out/backup

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/tamx /tamx
COPY --from=build --chown=65532:65532 /out/data /data
# Owned by the nonroot user so a fresh named volume mounted here is writable for `tamx backup`.
COPY --from=build --chown=65532:65532 /out/backup /backup
VOLUME /data
# No HEALTHCHECK: distroless has no shell. Compose and Kubernetes probe via `tamx healthcheck` or HTTP.
EXPOSE 8443
ENTRYPOINT ["/tamx","serve","--config","/data/server.toml"]
