FROM --platform=$BUILDPLATFORM golang:1.27@sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
# Cross-compile on the build host for each target platform (no emulation needed).
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/tamx ./cmd/tamx \
 && mkdir /out/data /out/backup
RUN scripts/third-party-licenses.sh /out/THIRD_PARTY_LICENSES

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/tamx /tamx
COPY LICENSE /licenses/LICENSE
COPY --from=build /out/THIRD_PARTY_LICENSES /licenses/THIRD_PARTY_LICENSES
COPY --from=build --chown=65532:65532 /out/data /data
# Owned by the nonroot user so a fresh named volume mounted here is writable for `tamx backup`.
COPY --from=build --chown=65532:65532 /out/backup /backup
VOLUME /data
# No HEALTHCHECK: distroless has no shell. Compose and Kubernetes probe via `tamx healthcheck` or HTTP.
EXPOSE 8443
ENTRYPOINT ["/tamx","serve","--config","/data/server.toml"]
