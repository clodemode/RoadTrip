# Build a static binary, ship it on scratch. No runtime, no package manager,
# nothing to patch — which is the point: nobody is patching anything from a car.
# The builder is pinned by digest (the multi-arch index of golang:1.26.11-alpine,
# resolved 2026-12-02), so a rebuild of the same commit uses the same toolchain.
# Move the tag and the digest together, with go.mod.
FROM golang:1.26.11-alpine@sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# CGO off: modernc.org/sqlite is pure Go, so the binary is fully static.
# tzdata is embedded via `import _ "time/tzdata"` — scratch has no zoneinfo.
# GIT_SHA is the commit being built (the deploy workflow passes it); it is
# linked in as main.buildCommit and /healthz reports it, so a probe can tell
# WHICH build answers. Declared here, after the module download, so a new
# commit does not throw away the cached dependency layer.
ARG GIT_SHA=""
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.buildCommit=${GIT_SHA}" -o /roadtrip .
# Fly's hallpass (the `fly ssh` / `fly ssh sftp` server) verifies the cert and
# then resolves the login user through /etc/passwd. scratch has none, so every
# session dies with "unable to authenticate" even though the log says
# verified=true. A one-line root entry is enough for sftp — which is how the
# private overlay (/data/private.json) reaches the volume. Its shell is a static
# busybox (Kris 2026-11-07: an interactive `fly ssh console` is wanted), so the
# operator gets sh, ls, cat and friends on the VM; the app itself never uses it.
RUN apk add --no-cache busybox-static && mkdir /tmp/bin && cp /bin/busybox.static /tmp/bin/busybox \
 && for a in $(/tmp/bin/busybox --list); do [ "$a" = busybox ] || ln -s busybox "/tmp/bin/$a"; done
RUN printf 'root:x:0:0:root:/:/bin/sh\n' > /tmp/passwd && printf 'root:x:0:\n' > /tmp/group

FROM scratch
# Platform path standard: code under /app, persistent data under /data. The
# binary is the whole of the code, so /app holds exactly one file. The data
# dir is the volume: the database, the photos, the private overlay and the
# trip files (/data/trips) — none of which is ever in this image.
WORKDIR /app
COPY --from=build /roadtrip /app/roadtrip
# TLS roots, for outbound HTTPS: Chester's calls to the Claude API need them.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /tmp/passwd /etc/passwd
COPY --from=build /tmp/group /etc/group
# busybox picks its applet from argv[0]: /bin holds it plus one relative symlink
# per applet (sh, ls, cat, ...), all made in the build stage since scratch has no ln.
COPY --from=build /tmp/bin/ /bin/
ENV PATH=/bin:/app
ENV DATA_DIR=/data PORT=8080
EXPOSE 8080
ENTRYPOINT ["/app/roadtrip"]
